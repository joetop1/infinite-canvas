import { create } from "zustand";

import { nanoid } from "nanoid";
import { localForageStorage } from "@/lib/localforage-storage";
import { deleteImagePreviews } from "@/services/image-storage";
import { listCanvasProjects, saveCanvasProject, syncCanvasProjects } from "@/services/api/canvas-tasks";
import { fetchUserConfig } from "@/services/api/user-config";
import { useUserStore } from "@/stores/use-user-store";
import type { CanvasBackgroundMode } from "@/lib/canvas-theme";
import type { CanvasAgentConfig, CanvasAssistantSession, CanvasConnection, CanvasNodeData, CanvasPendingAgentRequest, ViewportTransform } from "../types";

export type CanvasSidePanelState = {
    open: boolean;
    width: number;
};

export const DEFAULT_CANVAS_SIDE_PANEL: CanvasSidePanelState = { open: true, width: 280 };
export const DEFAULT_CANVAS_AGENT_PANEL: CanvasSidePanelState = { open: false, width: 390 };

export type CanvasProject = {
    id: string;
    title: string;
    createdAt: string;
    updatedAt: string;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
    chatSessions: CanvasAssistantSession[];
    activeChatId: string | null;
    agentConfig: CanvasAgentConfig | null;
    autoTitlePending: boolean;
    pendingAgentRequest?: CanvasPendingAgentRequest;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    viewport: ViewportTransform;
    sidePanel: CanvasSidePanelState;
    agentPanel: CanvasSidePanelState;
};

type CanvasStore = {
    hydrated: boolean;
    accountScope: string | null;
    projects: CanvasProject[];
    createProject: (title?: string, options?: { agentConfig?: CanvasAgentConfig; pendingAgentRequest?: CanvasPendingAgentRequest }) => string;
    importProject: (project: Partial<CanvasProject>) => string;
    openProject: (id: string) => CanvasProject | null;
    renameProject: (id: string, title: string) => void;
    deleteProjects: (ids: string[]) => void;
    updateProject: (
        id: string,
        patch: Partial<Pick<CanvasProject, "nodes" | "connections" | "chatSessions" | "activeChatId" | "agentConfig" | "autoTitlePending" | "backgroundMode" | "showImageInfo" | "viewport" | "sidePanel" | "agentPanel" | "pendingAgentRequest">>,
    ) => void;
};

const initialViewport: ViewportTransform = { x: 0, y: 0, k: 1 };
const CANVAS_STORE_KEY = "infinite-canvas:canvas_store";
let saveTimer: ReturnType<typeof setTimeout> | null = null;
let flushLocalSave: (() => void) | null = null;
let accountCanvasSyncEnabled = false;
let accountRevision = 0;
const projectSaveTimers = new Map<string, ReturnType<typeof setTimeout>>();
const pendingProjectSaves = new Map<string, { token: string; project: CanvasProject }>();
const savingProjects = new Set<string>();

function currentAccountScope() {
    const { isReady, user, token } = useUserStore.getState();
    if (!isReady || (token && !user)) return null;
    return user && token ? `user:${encodeURIComponent(user.id)}` : "guest";
}

function canEditProjects(): boolean {
    const state = useCanvasStore.getState();
    return state.hydrated && state.accountScope === currentAccountScope();
}

async function flushProjectSave(id: string) {
    if (savingProjects.has(id) || projectSaveTimers.has(id)) return;
    const pending = pendingProjectSaves.get(id);
    pendingProjectSaves.delete(id);
    if (!pending || !accountCanvasSyncEnabled || useUserStore.getState().token !== pending.token) return;

    savingProjects.add(id);
    await saveCanvasProject(pending.token, pending.project).catch(() => undefined);
    savingProjects.delete(id);
    void flushProjectSave(id);
}

function queueProjectSave(project: CanvasProject) {
    if (useCanvasStore.getState().accountScope !== currentAccountScope()) return;
    const token = useUserStore.getState().token;
    const previous = projectSaveTimers.get(project.id);
    if (previous) clearTimeout(previous);
    projectSaveTimers.delete(project.id);
    if (!token || !accountCanvasSyncEnabled) {
        pendingProjectSaves.delete(project.id);
        return;
    }
    pendingProjectSaves.set(project.id, { token, project });
    projectSaveTimers.set(
        project.id,
        setTimeout(() => {
            projectSaveTimers.delete(project.id);
            void flushProjectSave(project.id);
        }, 400),
    );
}

function cancelProjectSaves(ids: string[]) {
    ids.forEach((id) => {
        pendingProjectSaves.delete(id);
        const timer = projectSaveTimers.get(id);
        if (!timer) return;
        clearTimeout(timer);
        projectSaveTimers.delete(id);
    });
}

async function reconcileCanvasProjects(token: string, remoteProjects: CanvasProject[], localProjects: CanvasProject[], isCurrent: () => boolean) {
    if (!isCurrent()) return [];
    const remoteById = new Map(remoteProjects.map((project) => [project.id, project]));
    const missingProjects = localProjects.filter((project) => !remoteById.has(project.id));
    const existingLocalProjects = localProjects.filter((project) => remoteById.has(project.id));
    const projects = missingProjects.length
        ? await syncCanvasProjects(token, missingProjects)
              .then((syncedProjects) => mergeCanvasProjects(syncedProjects, existingLocalProjects))
              .catch(() => mergeCanvasProjects(remoteProjects, localProjects))
        : mergeCanvasProjects(remoteProjects, existingLocalProjects);

    if (!isCurrent()) return [];
    localProjects.forEach((project) => {
        const remote = remoteById.get(project.id);
        if (remote && Date.parse(project.updatedAt || "") > Date.parse(remote.updatedAt || "")) {
            queueProjectSave(project);
        }
    });

    return projects;
}

export const useCanvasStore = create<CanvasStore>()((set, get) => ({
    hydrated: false,
    accountScope: null,
    projects: [],
    createProject: (title = "未命名画布", options) => {
        if (!canEditProjects()) throw new Error("画板账号数据尚未就绪，请稍后重试");
        const now = new Date().toISOString();
        const id = nanoid();
        const project: CanvasProject = {
            id,
            title,
            createdAt: now,
            updatedAt: now,
            nodes: [],
            connections: [],
            chatSessions: [],
            activeChatId: null,
            agentConfig: options?.agentConfig || null,
            autoTitlePending: true,
            pendingAgentRequest: options?.pendingAgentRequest,
            backgroundMode: "lines",
            showImageInfo: false,
            viewport: initialViewport,
            sidePanel: DEFAULT_CANVAS_SIDE_PANEL,
            agentPanel: options?.pendingAgentRequest ? { ...DEFAULT_CANVAS_AGENT_PANEL, open: true } : DEFAULT_CANVAS_AGENT_PANEL,
        };
        set((state) => ({
            projects: [project, ...state.projects],
        }));
        queueProjectSave(project);
        return id;
    },
    importProject: (source) => {
        if (!canEditProjects()) throw new Error("画板账号数据尚未就绪，请稍后重试");
        const now = new Date().toISOString();
        const project: CanvasProject = {
            id: nanoid(),
            title: source.title || "导入画布",
            createdAt: source.createdAt || now,
            updatedAt: now,
            nodes: source.nodes || [],
            connections: source.connections || [],
            chatSessions: (source.chatSessions || []).map((session) => ({ ...session, codexThreadId: undefined, codexServiceId: undefined })),
            activeChatId: source.activeChatId || null,
            agentConfig: source.agentConfig || null,
            autoTitlePending: false,
            backgroundMode: source.backgroundMode || "lines",
            showImageInfo: source.showImageInfo || false,
            viewport: source.viewport || initialViewport,
            sidePanel: source.sidePanel || DEFAULT_CANVAS_SIDE_PANEL,
            agentPanel: source.agentPanel || DEFAULT_CANVAS_AGENT_PANEL,
        };
        set((state) => ({
            projects: [project, ...state.projects],
        }));
        queueProjectSave(project);
        return project.id;
    },
    openProject: (id) => (canEditProjects() ? get().projects.find((item) => item.id === id) || null : null),
    renameProject: (id, title) => {
        if (!canEditProjects()) return;
        const project = get().projects.find((item) => item.id === id);
        if (!project) return;
        const nextProject = {
            ...project,
            title: title.trim() || project.title,
            autoTitlePending: false,
            updatedAt: new Date().toISOString(),
        };
        set((state) => ({
            projects: state.projects.map((item) => (item.id === id ? nextProject : item)),
        }));
        queueProjectSave(nextProject);
    },
    deleteProjects: (ids) => {
        if (!canEditProjects()) return;
        cancelProjectSaves(ids);
        void deleteImagePreviews(
            get()
                .projects.filter((project) => ids.includes(project.id))
                .flatMap((project) => project.nodes.map((node) => `canvas-node:${project.id}:${node.id}`)),
        );
        set((state) => ({
            projects: state.projects.filter((project) => !ids.includes(project.id)),
        }));
    },
    updateProject: (id, patch) => {
        if (!canEditProjects()) return;
        const project = get().projects.find((item) => item.id === id);
        if (!project) return;
        const nextProject = {
            ...project,
            ...patch,
            updatedAt: new Date().toISOString(),
        };
        set((state) => ({
            projects: state.projects.map((item) => (item.id === id ? nextProject : item)),
        }));
        queueProjectSave(nextProject);
    },
}));

// Persist only data whose owner is known. The old shared key is deliberately
// retained untouched: its owner cannot safely be inferred from the next login.
useCanvasStore.subscribe((state, previous) => {
    if (!state.hydrated || !state.accountScope || state.projects === previous.projects) return;
    const key = `${CANVAS_STORE_KEY}:${state.accountScope}`;
    const value = JSON.stringify({ state: { projects: state.projects }, version: 0 });
    if (saveTimer) clearTimeout(saveTimer);
    flushLocalSave = () => {
        void localForageStorage.setItem(key, value);
    };
    saveTimer = setTimeout(() => {
        saveTimer = null;
        const flush = flushLocalSave;
        flushLocalSave = null;
        flush?.();
    }, 400);
});

const projectActions = useCanvasStore.getState();

async function loadAccountProjects() {
    const revision = ++accountRevision;
    if (saveTimer) clearTimeout(saveTimer);
    saveTimer = null;
    flushLocalSave?.();
    flushLocalSave = null;
    cancelProjectSaves([...pendingProjectSaves.keys()]);
    accountCanvasSyncEnabled = false;
    const scope = currentAccountScope();
    const token = useUserStore.getState().token;
    // Synchronously hide the previous account, even while requests are pending.
    useCanvasStore.setState({
        projects: [],
        hydrated: false,
        accountScope: scope,
        createProject: (...args) => {
            if (accountRevision !== revision) throw new Error("登录账号已切换，请重新打开画板");
            return projectActions.createProject(...args);
        },
        importProject: (...args) => {
            if (accountRevision !== revision) throw new Error("登录账号已切换，请重新打开画板");
            return projectActions.importProject(...args);
        },
        openProject: (id) => (accountRevision === revision ? projectActions.openProject(id) : null),
        renameProject: (...args) => {
            if (accountRevision === revision) projectActions.renameProject(...args);
        },
        deleteProjects: (...args) => {
            if (accountRevision === revision) projectActions.deleteProjects(...args);
        },
        updateProject: (...args) => {
            if (accountRevision === revision) projectActions.updateProject(...args);
        },
    });
    if (!scope) return;
    const isCurrent = () => accountRevision === revision && currentAccountScope() === scope && useUserStore.getState().token === token;
    let projects: CanvasProject[] = [];
    try {
        const value = await localForageStorage.getItem(`${CANVAS_STORE_KEY}:${scope}`);
        if (!isCurrent()) return;
        const parsed = value ? JSON.parse(value) : null;
        if (Array.isArray(parsed?.state?.projects)) projects = parsed.state.projects;
    } catch {
        /* A broken cache must never fall back to another account. */
    }
    if (!isCurrent()) return;
    if (token) {
        try {
            const [config, remote] = await Promise.all([fetchUserConfig(token), listCanvasProjects(token)]);
            if (!isCurrent()) return;
            accountCanvasSyncEnabled = config.syncCapabilities?.userData === true;
            if (accountCanvasSyncEnabled) {
                // Only this account's namespaced offline changes may be uploaded.
                projects = await reconcileCanvasProjects(token, remote, projects, isCurrent);
            } else if (!projects.length) {
                projects = remote;
            }
        } catch {
            /* Keep only this account's local data when offline. */
        }
    }
    if (!isCurrent()) return;
    useCanvasStore.setState({ projects, hydrated: true });
}

useUserStore.subscribe((state, previous) => {
    if (state.isReady !== previous.isReady || state.user?.id !== previous.user?.id || state.token !== previous.token) {
        void loadAccountProjects();
    }
});
void loadAccountProjects();

export function mergeCanvasProjects(remoteProjects: CanvasProject[], localProjects: CanvasProject[]): CanvasProject[] {
    const projects = new Map<string, CanvasProject>();
    [...localProjects, ...remoteProjects].forEach((project) => {
        const previous = projects.get(project.id);
        if (!previous || Date.parse(project.updatedAt || "") >= Date.parse(previous.updatedAt || "")) {
            projects.set(project.id, project);
        }
    });
    return Array.from(projects.values()).sort((a, b) => Date.parse(b.updatedAt || "") - Date.parse(a.updatedAt || ""));
}
