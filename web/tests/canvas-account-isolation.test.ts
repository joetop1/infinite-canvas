import { expect, mock, test } from "bun:test";
import { create } from "zustand";
const auth = create<{ isReady: boolean; token: string; user: { id: string } | null }>(() => ({ isReady: false, token: "", user: null }));
const disk = new Map<string, string>();
const cloud = new Map<string, any[]>();
const uploads: { token: string; ids: string[] }[] = [];
const saves: { token: string; id: string }[] = [];
let listOverride: ((token: string) => Promise<any[]>) | null = null;
mock.module("@/stores/use-user-store", () => ({ useUserStore: auth }));
mock.module("@/lib/localforage-storage", () => ({
    localForageStorage: {
        getItem: async (key: string) => disk.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            disk.set(key, value);
        },
    },
}));
mock.module("@/services/image-storage", () => ({ deleteImagePreviews: async () => {} }));
mock.module("@/services/api/user-config", () => ({ fetchUserConfig: async () => ({ syncCapabilities: { userData: true } }) }));
mock.module("@/services/api/canvas-tasks", () => ({
    listCanvasProjects: async (token: string) => (listOverride ? listOverride(token) : (cloud.get(token) ?? [])),
    syncCanvasProjects: async (token: string, projects: any[]) => {
        uploads.push({ token, ids: projects.map((p) => p.id) });
        const result = [...(cloud.get(token) ?? []), ...projects];
        cloud.set(token, result);
        return result;
    },
    saveCanvasProject: async (token: string, project: any) => {
        saves.push({ token, id: project.id });
    },
}));
const key = "infinite-canvas:canvas_store";
const project = (id: string) => ({ id, title: id, nodes: [], updatedAt: "2026-01-01T00:00:00Z" });
const cached = (id: string) => JSON.stringify({ state: { projects: [project(id)] }, version: 0 });
disk.set(key, cached("legacy-private"));
const { useCanvasStore: store } = await import("../src/app/(user)/canvas/stores/use-canvas-store");
const settle = async () => {
    for (let i = 0; i < 30; i++) await Promise.resolve();
};
const login = (id: string) => auth.setState({ isReady: true, token: id, user: { id } });

test("switching accounts isolates shared/guest/account caches and pending callbacks/saves", async () => {
    auth.setState({ isReady: true });
    await settle();
    expect(store.getState().projects).toEqual([]);
    const guest = store.getState().createProject("guest-only");
    login("A");
    expect(store.getState().hydrated).toBe(false);
    expect(store.getState().projects).toEqual([]);
    await settle();
    expect(store.getState().projects).toEqual([]);
    expect(uploads).toEqual([]);
    const a = store.getState().createProject("A-private");
    const staleUpdate = store.getState().updateProject;
    login("B");
    await settle();
    expect(store.getState().projects).toEqual([]);
    const b = store.getState().importProject({ title: "B-private" });
    staleUpdate(b, { autoTitlePending: true });
    expect(store.getState().projects[0].autoTitlePending).toBe(false);
    await new Promise((resolve) => setTimeout(resolve, 450));
    expect(saves.some((s) => s.token === "B" && s.id === a)).toBe(false);
    expect(saves.some((s) => s.token === "B" && s.id === b)).toBe(true);
    expect(JSON.parse(disk.get(`${key}:user:A`)!).state.projects[0].id).toBe(a);
    expect(JSON.parse(disk.get(`${key}:guest`)!).state.projects[0].id).toBe(guest);
    login("A");
    await settle();
    expect(store.getState().projects.map((p) => p.id)).toEqual([a]);
    expect(uploads).toEqual([{ token: "A", ids: [a] }]);
    expect(disk.get(key)).toBe(cached("legacy-private"));
});

test("stale cloud responses cannot expose or upload previous-account data", async () => {
    let resolveA!: (projects: any[]) => void;
    disk.set(`${key}:user:slow`, cached("slow-local-private"));
    listOverride = (token) =>
        token === "slow"
            ? new Promise((resolve) => {
                  resolveA = resolve;
              })
            : Promise.resolve([]);
    login("slow");
    await settle();
    login("fast");
    await settle();
    resolveA([project("slow-cloud-private")]);
    await settle();
    expect(store.getState().accountScope).toBe("user:fast");
    expect(store.getState().projects).toEqual([]);
    expect(uploads.some((u) => u.ids.includes("slow-local-private"))).toBe(false);
    listOverride = null;
});

test("reconciliation uploads only the current account's offline data; logout hides cloud data", async () => {
    disk.set(`${key}:user:offline`, cached("owned-offline"));
    cloud.set("offline", [project("owned-cloud")]);
    login("offline");
    await settle();
    expect(
        store
            .getState()
            .projects.map((p) => p.id)
            .sort(),
    ).toEqual(["owned-cloud", "owned-offline"]);
    expect(uploads.at(-1)).toEqual({ token: "offline", ids: ["owned-offline"] });
    auth.setState({ token: "", user: null });
    expect(store.getState().projects).toEqual([]);
    await settle();
    expect(store.getState().projects.some((p) => p.id === "owned-cloud")).toBe(false);
});
