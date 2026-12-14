"use client";

import type { ModelMetadata } from "@/lib/openrouter-catalog";

import { CheckCircleOutlined, DeleteOutlined, FormatPainterOutlined, LoadingOutlined, PlusOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import { json } from "@codemirror/lang-json";
import { App, Button, Card, Col, Flex, Form, Input, InputNumber, Modal, Popconfirm, Row, Segmented, Select, Space, Switch, Table, Tag, Typography } from "antd";
import { Code2, Database, ExternalLink, FileText, Plus, RefreshCw, ScrollText, ShieldCheck, SlidersHorizontal, Sparkles, Trash2, Wallet } from "lucide-react";
import { nanoid } from "nanoid";
import dynamic from "next/dynamic";
import { useEffect, useMemo, useState } from "react";
import { EditorView } from "@uiw/react-codemirror";

import { activePriceRow, modelPricingError, normalizeModelCosts, splitVideoPricingError } from "./pricing-rules";
import { ModelSettingsDrawer } from "./components/model-settings-drawer";
import { buildModelSettingsRows, ModelSettingsList, type ModelSettingsRow } from "./components/model-settings-list";
import { appliesInputPolicy, replaceSavedModelPrices, withModelInputPolicies, withPublishedModel, withSavedModelChannel, type ModelSettingsEdit } from "./model-settings-values";
import { OfficialPriceSync } from "./components/official-price-sync";
import { VideoPolicySettings } from "./components/video-policy-settings";
import { priceResolutionKey, reviewedVideoPriceOptions } from "./official-price-sync";
import { resolveAnnouncements } from "@/lib/announcements";
import { AnnouncementSettingsFields } from "./components/announcement-settings-fields";
import { resolveHomepage } from "@/lib/homepage";
import { RechargeSettingsFields } from "./components/recharge-settings-fields";
import { normalizeRechargeSettings } from "@/services/api/recharge";
import { HomepageSettingsFields } from "./components/homepage-settings-fields";
import { ChannelModelSelectorModal } from "@/components/channel-model-selector-modal";
import { ChannelPresetPicker } from "@/components/channel-preset-picker";
import { videoResolutionOptions } from "@/components/video-settings-panel";
import type { WorkflowChannelSettings } from "@/components/workflow/workflow-channel-pane";
import { geminiVideoOperation, geminiVideoResolutions } from "@/lib/gemini-omni-video";
import { useAutoDLWorkflowNames } from "@/hooks/use-autodl-workflow";
import { setAdminSettingsScope, useAdminSettingsScope, type AdminSettingsScope } from "@/hooks/use-admin-settings-scope";
import { isWorkflowProtocol, modelChannelApiKeyUrls, modelChannelDefaultBaseUrls, modelChannelProtocolOptions, presetChannelCards } from "@/lib/model-channel";
import { startTokenDanceOAuth } from "@/lib/tokendance-oauth";
import { fetchAdminSettings, fetchChannelModels, measureAdminStorageProvider, saveAdminSettings, syncChannelContracts, testChannelModel, translateAdminModelDescription, type AdminBillingRule, type AdminModelChannel, type AdminModelCost, type AdminSettings, type AdminStorageProvider } from "@/services/api/admin";
import { clearStorageConfigCache as clearMediaStorageConfigCache } from "@/services/file-storage";
import { clearStorageConfigCache as clearImageStorageConfigCache } from "@/services/image-storage";
import { useUserStore } from "@/stores/use-user-store";
import { useConfigStore, type ModelCapabilities } from "@/stores/use-config-store";

const CodeMirror = dynamic(() => import("@uiw/react-codemirror"), { ssr: false });
const WorkflowChannelPane = dynamic(() => import("@/components/workflow/workflow-channel-pane").then((module) => module.WorkflowChannelPane), { ssr: false });
const jsonEditorTheme = EditorView.theme({
    "&": { backgroundColor: "var(--ant-color-bg-container)", color: "var(--ant-color-text)" },
    ".cm-content": { caretColor: "var(--ant-color-text)", padding: "12px 0" },
    ".cm-line": { padding: "0 18px" },
    ".cm-gutters": { backgroundColor: "var(--ant-color-fill-quaternary)", borderRight: "1px solid var(--ant-color-border)", color: "var(--ant-color-text-tertiary)" },
    ".cm-activeLine": { backgroundColor: "var(--ant-color-fill-quaternary)" },
    ".cm-activeLineGutter": { backgroundColor: "var(--ant-color-fill-quaternary)", color: "var(--ant-color-text)" },
    ".cm-cursor": { borderLeftColor: "var(--ant-color-text)" },
    ".cm-selectionBackground, &.cm-focused .cm-selectionBackground": { backgroundColor: "var(--ant-control-item-bg-active)" },
    ".cm-foldPlaceholder": { backgroundColor: "var(--ant-color-fill-quaternary)", border: "1px solid var(--ant-color-border)", color: "var(--ant-color-text-tertiary)" },
    "&.cm-focused": { outline: "none" },
});

const emptySettings: AdminSettings = {
    public: {
        homepage: resolveHomepage(),
        announcements: resolveAnnouncements(),
        modelChannel: {
            availableModels: [],
            availableWorkflows: [],
            modelCosts: [],
            channels: [],
            defaultModel: "",
            defaultImageModel: "",
            defaultVideoModel: "",
            defaultTextModel: "",
            systemPrompt: "",
            systemPrompts: { image: "", video: "", text: "", workflow: "", workflowAgent: "" },
            allowCustomChannel: true,
            allowUserRemoteChannel: false,
        },
        auth: { allowRegister: true, linuxDo: { enabled: false }, casdoor: { enabled: false } },
        storage: { mode: "local_indexeddb", allowUserProvider: false },
    },
    private: { recharge: normalizeRechargeSettings(), channels: [], promptSync: { enabled: true, cron: "0 0 * * *" }, aiLog: { localDirectReportEnabled: false, cleanup: { enabled: false, retentionDays: 14, cron: "0 3 * * *" } }, auth: { linuxDo: { clientId: "", clientSecret: "" }, casdoor: { issuer: "", clientId: "", clientSecret: "", redirectUri: "" } }, storage: { mode: "local_indexeddb", allowUserProvider: false, allowUserGlobalProvider: true, autoSyncAllAssets: false, providers: [], roundRobinCursor: 0, capacityCheck: { enabled: false, cron: "0 */6 * * *" }, capacityLimitBytes: 9 * 1024 * 1024 * 1024 } },
};
const emptyChannel: AdminModelChannel = { id: "", protocol: "openai", name: "", baseUrl: modelChannelDefaultBaseUrls.openai, apiKey: "", models: [], weight: 1, timeout: 600, enabled: true, remark: "" };
const emptyS3StorageProvider: AdminStorageProvider = { id: "", name: "", type: "s3", endpoint: "", region: "auto", bucket: "", bucketInHost: false, accessKeyId: "", secretAccessKey: "", publicBaseUrl: "", pathPrefix: "canvas", username: "", password: "", weight: 1, enabled: true, ownerUserId: "", capacityBytes: 0, capacityCheckedAt: "", capacityExceeded: false };
const emptyWebDAVStorageProvider: AdminStorageProvider = { ...emptyS3StorageProvider, name: "", type: "webdav", region: "", allowPrivateNetwork: false };

type SettingsTabKey = "public" | "private";
type SettingsSectionKey = "channels" | "models" | "pricing" | "management" | "prompts" | "site" | "auth" | "recharge" | "storage" | "system" | "json";

const defaultSection: Record<AdminSettingsScope, SettingsSectionKey> = {
    public: "models",
    private: "channels",
    models: "management",
};

function scopeForSection(section: Exclude<SettingsSectionKey, "json">): AdminSettingsScope {
    if (section === "management") return "models";
    if (section === "channels" || section === "auth" || section === "recharge" || section === "storage" || section === "system") return "private";
    return "public";
}

const supportsContracts = (protocol: AdminModelChannel["protocol"]) => ["fal", "replicate", "ark", "openai"].includes(protocol);

export default function AdminSettingsPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [form] = Form.useForm<AdminSettings>();
    const scope = useAdminSettingsScope();
    const [activeSection, setActiveSection] = useState<SettingsSectionKey>(() => defaultSection[scope]);
    const [jsonTab, setJsonTab] = useState<SettingsTabKey>("public");
    const [jsonText, setJsonText] = useState<Record<SettingsTabKey, string>>({ public: "", private: "" });
    const [channels, setChannels] = useState<AdminModelChannel[]>([]);
    const [savedChannels, setSavedChannels] = useState<AdminModelChannel[]>([]);
    const [savedSnapshot, setSavedSnapshot] = useState<AdminSettings | null>(null);
    const [activeChannelIndex, setActiveChannelIndex] = useState(0);
    const [isWorkflowModalOpen, setIsWorkflowModalOpen] = useState(false);
    const [testChannelIndex, setTestChannelIndex] = useState<number | null>(null);
    const [testKeyword, setTestKeyword] = useState("");
    const [selectedTestModels, setSelectedTestModels] = useState<string[]>([]);
    const [testingModels, setTestingModels] = useState<string[]>([]);
    const [testResults, setTestResults] = useState<Record<string, { status: "success" | "error"; duration?: string; message: string }>>({});
    const [isModelSelectorOpen, setIsModelSelectorOpen] = useState(false);
    const [isLoading, setIsLoading] = useState(false);
    const [hasLoaded, setHasLoaded] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const [measuringProviderIndex, setMeasuringProviderIndex] = useState<number | null>(null);
    const [modelEditor, setModelEditor] = useState<{ row: ModelSettingsRow; tab?: string }>();
    const modelCosts: AdminModelCost[] = Form.useWatch(["public", "modelChannel", "modelCosts"], { form, preserve: true }) || [];

    const publicModels = Form.useWatch(["public", "modelChannel", "availableModels"], { form, preserve: true }) || [];
    const publishedChannels = useConfigStore((state) => state.publicSettings?.modelChannel.channels);
    const reviewedPriceOptions = useMemo(() => reviewedVideoPriceOptions(channels, publishedChannels), [channels, publishedChannels]);
    const reviewedImagePriceOptions = useMemo(() => reviewedVideoPriceOptions(channels, publishedChannels, "image"), [channels, publishedChannels]);
    const priceOptionsForModel = (model: string, rule?: AdminBillingRule) => {
        if (rule === "fal_actual_image") {
            const names = new Set(channels.flatMap((channel) => channel.modelMetadata?.[model]?.generation_contract?.bindings?.resolution?.values ?? []));
            return [...names].filter((value): value is string => typeof value === "string").map((value) => ({ value: priceResolutionKey(value), label: value }));
        }
        const reviewed = (rule === "per_image" ? reviewedImagePriceOptions : reviewedPriceOptions).get(model);
        return reviewed?.length ? reviewed : rule === "per_image" ? ["1k", "2k", "4k"].map((value) => ({ value, label: value.toUpperCase() })) : fallbackPriceResolutionOptions(model);
    };
    const supportsImagePricing = (model: string) => {
        const routes = channels.filter((channel) => channel.enabled && channel.models.includes(model));
        return routes.length > 0 && routes.every((channel) => {
            if (channel.protocol !== "fal" || !channel.strictContracts || channel.parameterTranslation?.trim()) return false;
            const published = publishedChannels?.find((item) => item.id === channel.id && item.protocol === channel.protocol && item.baseUrl === channel.baseUrl);
            const live = published?.modelMetadata?.[model]?.generation_contract;
            const saved = channel.modelMetadata?.[model]?.generation_contract;
            const contract = live?.status === "ready" ? live : saved;
            return contract?.status === "ready" && contract.capability === "image";
        });
    };
    const publicWorkflows = Form.useWatch(["public", "modelChannel", "availableWorkflows"], { form, preserve: true }) || [];
    const modelRows = useMemo(() => buildModelSettingsRows(channels, publicModels, publicWorkflows, modelCosts), [channels, publicModels, publicWorkflows, modelCosts]);
    const openModel = (row: ModelSettingsRow, tab?: string) => setModelEditor({ row, tab });
    const storageProviders = Form.useWatch(["private", "storage", "providers"], { form, preserve: true }) || [];
    const activeChannel = channels[activeChannelIndex];
    const findMatchedSavedChannel = (channel: AdminModelChannel) => {
        const index = savedChannels.findIndex(
            (item) => Boolean(channel.id && item.id === channel.id && item.protocol === channel.protocol && normalizeBaseUrl(item.baseUrl) === normalizeBaseUrl(channel.baseUrl)),
        );
        return index >= 0 ? { channel: savedChannels[index], index } : null;
    };
    const activeMatchedSaved = activeChannel ? findMatchedSavedChannel(activeChannel) : null;
    const activeBaseUrl = normalizeBaseUrl(activeChannel?.baseUrl);
    const activeApiKeyUrl = presetChannelCards.find((preset) => preset.protocol === activeChannel?.protocol && preset.baseUrl && preset.baseUrl === activeBaseUrl)?.apiKeyUrl
        || (activeChannel ? modelChannelApiKeyUrls[activeChannel.protocol] : undefined);
    const modelLabel = useAutoDLWorkflowNames(channels);
    const publicModelLabel = (model: string) => modelLabel(model, channels.find((channel) => channel.protocol === "autodl" && channel.models.includes(model)));
    const channelModels = useMemo(() => collectChannelModels(channels), [channels]);
    const channelWorkflows = useMemo(() => collectChannelWorkflows(channels), [channels]);
    const activeJsonText = jsonText[jsonTab];
    const jsonError = activeSection === "json" ? getJsonError(activeJsonText) : "";
    const navSections = [
        { key: "channels" as const, label: "模型渠道", icon: SlidersHorizontal, activeDot: channels.some((item) => item.enabled) },
        { key: "models" as const, label: "模型与算力", icon: Sparkles, activeDot: false },
        { key: "pricing" as const, label: "算力点定价", icon: Sparkles, activeDot: false },
        { key: "management" as const, label: "模型管理", icon: SlidersHorizontal, activeDot: false },
        { key: "site" as const, label: "首页与公告", icon: FileText, activeDot: false },
        { key: "prompts" as const, label: "系统提示词", icon: FileText, activeDot: false },
        { key: "auth" as const, label: "权限与登录", icon: ShieldCheck, activeDot: false },
        { key: "recharge" as const, label: "充值支付", icon: Wallet, activeDot: false },
        { key: "storage" as const, label: "数据存储", icon: Database, activeDot: storageProviders.some((item) => item?.enabled) },
        { key: "system" as const, label: "日志与同步", icon: ScrollText, activeDot: false },
    ];

    const updateChannels = (next: AdminModelChannel[]) => {
        setChannels(next);
        form.setFieldValue(["private", "channels"], next);
    };

    const addChannel = (initial: Partial<AdminModelChannel> = {}) => {
        const next = [...channels, normalizeChannel({ ...emptyChannel, id: `channel-${nanoid(16)}`, ...initial })];
        updateChannels(next);
        setActiveChannelIndex(next.length - 1);
    };

    const patchActiveChannel = (patch: Partial<AdminModelChannel>) => {
        if (!activeChannel) return;
        const nextProtocol = patch.protocol ?? activeChannel.protocol;
        const nextBaseUrl = patch.baseUrl ?? activeChannel.baseUrl;
        const endpointChanged = nextProtocol !== activeChannel.protocol || normalizeBaseUrl(nextBaseUrl) !== normalizeBaseUrl(activeChannel.baseUrl);
        const nextChannel = endpointChanged
            ? { ...activeChannel, apiKey: "", uploadApiKey: "", ...patch }
            : { ...activeChannel, ...patch };
        updateChannels(channels.map((item, index) => (index === activeChannelIndex ? nextChannel : item)));
    };

    const removeActiveChannel = () => {
        setIsWorkflowModalOpen(false);
        const next = channels.filter((_, index) => index !== activeChannelIndex);
        updateChannels(next);
        setActiveChannelIndex(Math.max(0, Math.min(activeChannelIndex, Math.max(next.length - 1, 0))));
    };

    const loadSettings = async () => {
        if (!token) return;
        void useConfigStore.getState().loadPublicSettings().catch(() => undefined);
        setIsLoading(true);
        try {
            const data = normalizeSettings(await fetchAdminSettings(token));
            let loadedChannels = data.private.channels;
            let oauthTargetIndex: number | null = null;
            const url = new URL(window.location.href);
            const flow = url.searchParams.get("tokendance_oauth");
            const storageKey = flow ? `tokendance:oauth-result:${flow}` : "";
            const raw = storageKey ? sessionStorage.getItem(storageKey) : null;
            if (raw) {
                try {
                    const result = JSON.parse(raw) as { key?: string; draft?: Partial<AdminModelChannel>; editingChannelIndex?: number | null };
                    if (!result.key || !result.draft) throw new Error("TokenDance 授权结果不完整");
                    const channel = normalizeChannel({ ...result.draft, apiKey: result.key });
                    const isExistingChannel = typeof result.editingChannelIndex === "number";
                    const byIdIndex = channel.id ? loadedChannels.findIndex((item) => item.id === channel.id) : -1;
                    if (isExistingChannel) {
                        if (byIdIndex < 0) {
                            message.warning("原渠道已不存在，未写入 TokenDance API Key");
                        } else {
                            loadedChannels = loadedChannels.map((item, idx) => (idx === byIdIndex ? channel : item));
                            oauthTargetIndex = byIdIndex;
                            setActiveSection("channels");
                            setAdminSettingsScope("private");
                            message.success("TokenDance 登录成功，API Key 已填入，请点击保存设置");
                        }
                    } else {
                        const targetIndex = byIdIndex >= 0 ? byIdIndex : loadedChannels.length;
                        loadedChannels = byIdIndex >= 0
                            ? loadedChannels.map((item, idx) => (idx === byIdIndex ? channel : item))
                            : [...loadedChannels, channel];
                        oauthTargetIndex = targetIndex;
                        setActiveSection("channels");
                        setAdminSettingsScope("private");
                        message.success("TokenDance 登录成功，API Key 已填入，请点击保存设置");
                    }
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "TokenDance 授权结果读取失败");
                } finally {
                    sessionStorage.removeItem(storageKey);
                    url.searchParams.delete("tokendance_oauth");
                    window.history.replaceState(null, "", `${url.pathname}${url.search}${url.hash}`);
                }
            }
            const nextData = { ...data, private: { ...data.private, channels: loadedChannels } };
            form.setFieldsValue(nextData);
            setChannels(loadedChannels);
            setSavedChannels(data.private.channels);
            setSavedSnapshot(data);
            setActiveChannelIndex((current) => oauthTargetIndex ?? Math.max(0, Math.min(current, Math.max(loadedChannels.length - 1, 0))));
            setJsonText({
                public: JSON.stringify(nextData.public, null, 2),
                private: JSON.stringify(nextData.private, null, 2),
            });
            setHasLoaded(true);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取设置失败");
        } finally {
            setIsLoading(false);
        }
    };

    useEffect(() => {
        void loadSettings();
    }, [token]);

    const selectSection = (next: SettingsSectionKey) => {
        if (next === activeSection) return;
        if (next === "json") {
            const raw = form.getFieldsValue(true) as AdminSettings;
            const current = normalizeSettings({ ...raw, private: { ...raw.private, channels } });
            const privateForJson = {
                ...current.private,
                channels: current.private.channels.map((ch) => {
                    const snap = savedSnapshot?.private.channels.find((item) => item.id && item.id === ch.id && item.protocol === ch.protocol && normalizeBaseUrl(item.baseUrl) === normalizeBaseUrl(ch.baseUrl));
                    return snap ? { ...ch, apiKey: ch.apiKey === snap.apiKey ? "" : ch.apiKey, uploadApiKey: ch.uploadApiKey === snap.uploadApiKey ? "" : ch.uploadApiKey } : ch;
                }),
            };
            setJsonText({
                public: JSON.stringify(current.public, null, 2),
                private: JSON.stringify(privateForJson, null, 2),
            });
            setJsonTab(scope === "private" ? "private" : "public");
            setActiveSection("json");
            return;
        }
        if (activeSection === "json") {
            const publicSetting = parseTabJson("public", jsonText.public);
            if (!publicSetting) return void message.error("公开配置 JSON 格式不正确");
            const privateSetting = parseTabJson("private", jsonText.private);
            if (!privateSetting) return void message.error("私有配置 JSON 格式不正确");
            const nextSettings = mergeChannelApiKeys(savedSnapshot?.private.channels || [], normalizeSettings({ public: publicSetting, private: privateSetting }));
            form.setFieldsValue(nextSettings);
            setChannels(nextSettings.private.channels);
            setActiveChannelIndex((current) => Math.max(0, Math.min(current, Math.max(nextSettings.private.channels.length - 1, 0))));
        }
        setActiveSection(next);
        setAdminSettingsScope(scopeForSection(next));
    };

    // Honor links from the admin sidebar and browser history without dropping JSON edits.
    useEffect(() => {
        if (activeSection === "json" || scopeForSection(activeSection) !== scope) {
            selectSection(defaultSection[scope]);
        }
    }, [scope]);

    const validateChannels = (list: AdminModelChannel[]) => {
        for (let i = 0; i < list.length; i += 1) {
            const ch = normalizeChannel(list[i]);
            const matched = findMatchedSavedChannel(ch);
            if (!ch.name.trim()) return { index: i, error: "请输入渠道名称" };
            if (ch.protocol === "comfyui") continue;
            if (ch.protocol === "runninghub") {
                if (!ch.baseUrl.trim() || (!ch.apiKey.trim() && !matched)) {
                    return { index: i, error: "请填写 RunningHub Base URL 和积分 API Key" };
                }
                continue;
            }
            if (!ch.baseUrl.trim()) return { index: i, error: `请填写渠道「${ch.name}」的接口地址` };
            if (!matched && !ch.apiKey.trim()) return { index: i, error: `请填写渠道「${ch.name}」的 API Key` };
        }
        return null;
    };

    const saveModelEdit = async (edit: ModelSettingsEdit) => {
        if (!token) throw new Error("请先登录");
        if (!edit.rates && edit.published === undefined && !edit.channel) return;
        setIsSaving(true);
        try {
            const editChannel = edit.channel;
            const editedRoute = (settings: AdminSettings) => settings.private.channels?.findIndex((channel) => channel.id === editChannel?.id && channel.models.includes(edit.model)) ?? -1;
            let values = await fetchAdminSettings(token);
            let syncedMetadata: ModelMetadata[string] | undefined;
            if (editChannel && appliesInputPolicy(editChannel)) {
                const index = editedRoute(values);
                if (index < 0) throw new Error("该模型的渠道已变更，请刷新后再配置");
                const channel = values.private.channels[index];
                const draftChannel = withModelInputPolicies(channel, edit.model, editChannel);
                const catalog = await syncChannelContracts(token, { index, channel: { ...draftChannel, models: [edit.model] } });
                syncedMetadata = catalog.modelMetadata[edit.model];
                if ((editChannel.upscale || editChannel.imageInput) && syncedMetadata?.generation_contract?.status !== "ready") {
                    throw new Error(syncedMetadata?.generation_contract?.reason || "官方图片规范尚未就绪");
                }
                values = await fetchAdminSettings(token);
                const latest = values.private.channels?.[editedRoute(values)];
                if (!latest || latest.protocol !== channel.protocol || latest.baseUrl !== channel.baseUrl) {
                    throw new Error("该模型的渠道已变更，请刷新后再配置");
                }
            }
            const availableKey = edit.workflow ? "availableWorkflows" : "availableModels";
            const allowedFor = (routes: AdminModelChannel[]) => edit.workflow ? collectChannelWorkflows(routes).map((item) => item.value) : collectChannelModels(routes);
            const current = values.public.modelChannel;
            if (edit.rates) current.modelCosts = replaceSavedModelPrices(current.modelCosts ?? [], edit.model, edit.rates);
            if (edit.published !== undefined) {
                const eligible = allowedFor(values.private.channels ?? []);
                if (edit.published && !eligible.includes(edit.model)) throw new Error("请先保存并启用该模型的渠道");
                const next = withPublishedModel(current[availableKey] ?? [], eligible, edit.model, edit.published);
                if (!next) throw new Error("请至少保留一项开放。清空列表会开放所有可用项。");
                current[availableKey] = next;
            }
            if (editChannel) {
                const index = editedRoute(values);
                if (index < 0) throw new Error("该模型的渠道已变更，请刷新后再配置");
                const previous = values.private.channels[index];
                const channel = withModelInputPolicies(previous, edit.model, editChannel);
                if (editChannel.capability) channel.modelCapabilities = { ...channel.modelCapabilities, [edit.model]: editChannel.capability };
                if (appliesInputPolicy(editChannel)) {
                    const { generation_contract } = syncedMetadata ?? {};
                    channel.modelMetadata = { ...channel.modelMetadata, [edit.model]: { ...channel.modelMetadata?.[edit.model], generation_contract } };
                }
                if (editChannel.description) {
                    channel.modelMetadata = { ...channel.modelMetadata, [edit.model]: {
                        ...channel.modelMetadata?.[edit.model],
                        description_original: editChannel.description.original.trim(),
                        description: editChannel.description.translated.trim(),
                    } };
                }
                values.private.channels[index] = channel;
            }
            const saved = normalizeSettings(await saveAdminSettings(token, values));
            setSavedChannels(saved.private.channels);
            setSavedSnapshot((current) => mergeChannelApiKeys(current?.private.channels || [], saved));
            const savedRoute = saved.private.channels.find((channel) => channel.id === editChannel?.id);
            const carryRoute = (draftChannels: AdminModelChannel[]) => {
                if (!savedRoute || !editChannel) return draftChannels;
                return draftChannels.map((channel) => channel.id === savedRoute.id && channel.protocol === savedRoute.protocol && normalizeBaseUrl(channel.baseUrl) === normalizeBaseUrl(savedRoute.baseUrl) ? withSavedModelChannel(channel, savedRoute, edit.model, editChannel) : channel);
            };
            const carryPublication = (draft: string[]) => edit.published === undefined ? draft :
                withPublishedModel(draft, allowedFor(channels), edit.model, edit.published) ?? saved.public.modelChannel[availableKey];
            const oldRates = form.getFieldValue(["public", "modelChannel", "modelCosts"]) as AdminModelCost[] | undefined;
            if (edit.rates) {
                const nextRates = replaceSavedModelPrices(oldRates ?? modelCosts, edit.model, saved.public.modelChannel.modelCosts.filter((item) => item.model === edit.model));
                form.setFieldValue(["public", "modelChannel", "modelCosts"], nextRates);
            }
            if (edit.published !== undefined) {
                const draft = form.getFieldValue(["public", "modelChannel", availableKey]) as string[] | undefined;
                form.setFieldValue(["public", "modelChannel", availableKey], carryPublication(draft ?? []));
            }
            if (savedRoute) {
                const draftChannels = carryRoute(channels);
                updateChannels(draftChannels);
            }
            setJsonText((old) => {
                const next = { ...old };
                try {
                    const draft = normalizePublicSetting(JSON.parse(old.public));
                    if (edit.rates) draft.modelChannel.modelCosts = replaceSavedModelPrices(draft.modelChannel.modelCosts, edit.model, saved.public.modelChannel.modelCosts.filter((item) => item.model === edit.model));
                    if (edit.published !== undefined) draft.modelChannel[availableKey] = carryPublication(draft.modelChannel[availableKey]);
                    next.public = JSON.stringify(draft, null, 2);
                } catch { /* Keep an invalid draft available for correction. */ }
                if (savedRoute) {
                    try {
                        const draft = normalizePrivateSetting(JSON.parse(old.private));
                        next.private = JSON.stringify({ ...draft, channels: carryRoute(draft.channels) }, null, 2);
                    } catch { /* Keep an invalid draft available for correction. */ }
                }
                return next;
            });
            await useConfigStore.getState().loadPublicSettings().catch(() => undefined);
            message.success("模型设置已保存");
        } finally {
            setIsSaving(false);
        }
    };

    const saveSettings = async () => {
        if (!token || !hasLoaded || isLoading || isSaving || measuringProviderIndex !== null) return;
        const values = collectSettings(form, activeSection === "json", jsonText, channels, message);
        if (!values) return;
        const invalid = validateChannels(values.private.channels);
        if (invalid) {
            if (activeSection !== "json") {
                setActiveSection("channels");
                setAdminSettingsScope("private");
                if (invalid.index !== activeChannelIndex) setIsWorkflowModalOpen(false);
                setActiveChannelIndex(invalid.index);
            }
            message.error(invalid.error);
            return;
        }
        setIsSaving(true);
        try {
            const saved = normalizeSettings(await saveAdminSettings(token, values));
            clearImageStorageConfigCache();
            clearMediaStorageConfigCache();
            const merged = mergeChannelApiKeys(values.private.channels, saved);
            form.setFieldsValue(merged);
            setChannels(merged.private.channels);
            setSavedChannels(saved.private.channels);
            setSavedSnapshot(merged);
            setActiveChannelIndex((current) => Math.max(0, Math.min(current, Math.max(merged.private.channels.length - 1, 0))));
            setJsonText({
                public: JSON.stringify(saved.public, null, 2),
                private: JSON.stringify(saved.private, null, 2),
            });
            await useConfigStore.getState().loadPublicSettings().catch(() => undefined);
            message.success("已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setIsSaving(false);
        }
    };

    const formatJson = (tab: SettingsTabKey) => {
        const parsed = parseTabJson(tab, jsonText[tab]);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        setJsonText((current) => ({ ...current, [tab]: JSON.stringify(parsed, null, 2) }));
    };

    const loginTokenDance = () => {
        if (!activeChannel) return;
        const savedIdIndex = activeChannel.id ? savedChannels.findIndex((item) => item.id === activeChannel.id) : -1;
        void startTokenDanceOAuth({
            target: "admin",
            draft: activeChannel as unknown as Record<string, unknown>,
            editingChannelIndex: savedIdIndex >= 0 ? savedIdIndex : null,
        }).catch((error) => message.error(error instanceof Error ? error.message : "TokenDance 登录失败"));
    };

    const fetchChannelModelList = async (query: string) => {
        if (!token || !activeChannel) return;
        const channel = normalizeChannel(activeChannel);
        if (!channel.baseUrl.trim()) {
            message.warning("请先填写接口地址");
            return;
        }
        const matched = findMatchedSavedChannel(channel);
        if (!matched && !channel.apiKey.trim()) {
            message.warning("请先填写 API Key");
            return;
        }
        return fetchChannelModels(token, { index: matched?.index, channel, query });
    };

    const confirmChannelModelSelector = (models: string[], modelCapabilities: ModelCapabilities, parameterTranslation: string, modelMetadata: ModelMetadata) => {
        patchActiveChannel({ models, modelCapabilities, parameterTranslation, modelMetadata });
        setIsModelSelectorOpen(false);
    };

    const openTestDialog = (index: number) => {
        const channel = normalizeChannel(channels[index]);
        if (!channel.baseUrl || channel.models.length === 0) {
            message.warning("请先填写接口地址和至少一个模型");
            return;
        }
        if (!findMatchedSavedChannel(channel) && !channel.apiKey.trim()) {
            message.warning("请先填写 API Key");
            return;
        }
        setTestChannelIndex(index);
        setTestKeyword("");
        setSelectedTestModels([]);
        setTestingModels([]);
        setTestResults({});
    };

    const closeTestDialog = () => {
        setTestChannelIndex(null);
        setTestKeyword("");
        setSelectedTestModels([]);
        setTestingModels([]);
        setTestResults({});
    };

    const testModelOnline = async (model: string) => {
        if (testChannelIndex === null || !token) return;
        const channel = normalizeChannel(channels[testChannelIndex]);
        const matched = findMatchedSavedChannel(channel);
        setTestingModels((current) => [...current, model]);
        try {
            const startedAt = performance.now();
            const result = await testChannelModel(token, { index: matched?.index, channel, model });
            setTestResults((current) => ({ ...current, [model]: { status: "success", duration: `${((performance.now() - startedAt) / 1000).toFixed(2)}s`, message: result } }));
        } catch (error) {
            setTestResults((current) => ({ ...current, [model]: { status: "error", message: error instanceof Error ? error.message : "测试失败" } }));
        } finally {
            setTestingModels((current) => current.filter((item) => item !== model));
        }
    };

    const batchTestModels = async () => {
        for (const model of selectedTestModels) {
            await testModelOnline(model);
        }
    };

    const testChannel = testChannelIndex === null ? null : normalizeChannel(channels[testChannelIndex]);
    const testModels = (testChannel?.models || []).filter((model) => `${model} ${modelLabel(model, testChannel)}`.toLowerCase().includes(testKeyword.trim().toLowerCase()));

    async function measureStorageProviderAt(index: number) {
        if (!token) return;
        const provider = normalizeStorageProvider(form.getFieldValue(["private", "storage", "providers", index]));
        const savedProviderIndex = provider.id ? (savedSnapshot?.private.storage.providers || []).findIndex((item) => item.id === provider.id) : -1;
        if (savedProviderIndex < 0) {
            message.warning("请先保存该存储配置后再统计容量");
            return;
        }
        setMeasuringProviderIndex(index);
        try {
            const result = await measureAdminStorageProvider(token, { index: savedProviderIndex, provider });
            const currentProviders = (form.getFieldValue(["private", "storage", "providers"]) || []) as AdminStorageProvider[];
            const targetIndex = currentProviders.findIndex((item) => item?.id === provider.id);
            if (targetIndex < 0) return;
            const path = ["private", "storage", "providers", targetIndex] as const;
            form.setFieldValue([...path, "capacityBytes"], result.bytes);
            form.setFieldValue([...path, "capacityCheckedAt"], result.checkedAt);
            form.setFieldValue([...path, "capacityExceeded"], result.overLimit);
            if (result.overLimit) form.setFieldValue([...path, "enabled"], false);
            setSavedSnapshot((prev) => prev ? {
                ...prev,
                private: {
                    ...prev.private,
                    storage: {
                        ...prev.private.storage,
                        providers: prev.private.storage.providers.map((item) => item.id === provider.id ? { ...item, capacityBytes: result.bytes, capacityCheckedAt: result.checkedAt, capacityExceeded: result.overLimit, enabled: result.overLimit ? false : item.enabled } : item),
                    },
                },
            } : prev);
            message.success(`容量统计完成：${formatStorageBytes(result.bytes)}${result.overLimit ? "，已达到上限并禁用" : ""}`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "容量统计失败");
        } finally {
            setMeasuringProviderIndex(null);
        }
    }

    return (
        <main className="h-full p-3 md:p-5">
            <div className="flex h-full min-h-[540px] flex-col overflow-hidden rounded-xl border border-stone-200 bg-[var(--ant-color-bg-container)] dark:border-stone-800">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-stone-200 px-5 py-3 dark:border-stone-800">
                    <span className="text-xs text-stone-500 dark:text-stone-400">
                        共 {channels.length} 个渠道 · {publicModels.length} 个开放模型{publicWorkflows.length ? ` · ${publicWorkflows.length} 条开放工作流` : ""}
                    </span>
                    <Space>
                        <Button icon={<ReloadOutlined />} loading={isLoading} onClick={() => void loadSettings()}>
                            刷新
                        </Button>
                        <Button type="primary" icon={<SaveOutlined />} loading={isSaving} disabled={!hasLoaded || isLoading || measuringProviderIndex !== null} onClick={() => void saveSettings()}>
                            保存设置
                        </Button>
                    </Space>
                </div>

                <div className="flex min-h-0 flex-1 flex-col md:flex-row">
                    <aside className="flex shrink-0 gap-1 overflow-x-auto border-b border-stone-200 px-3 py-2.5 md:w-44 md:flex-col md:overflow-x-visible md:overflow-y-auto md:border-r md:border-b-0 md:p-3 dark:border-stone-800">
                        {navSections.map(({ key, label, icon: Icon, activeDot }) => (
                            <button
                                key={key}
                                type="button"
                                onClick={() => selectSection(key)}
                                className={`flex shrink-0 cursor-pointer items-center gap-2.5 rounded-lg px-3 py-2 text-left text-sm transition-colors ${
                                    activeSection === key
                                        ? "bg-stone-200/80 text-stone-950 dark:bg-white/[0.08] dark:text-white"
                                        : "text-stone-600 hover:bg-stone-100 hover:text-stone-950 dark:text-stone-400 dark:hover:bg-white/[0.04] dark:hover:text-white"
                                }`}
                            >
                                <Icon className="size-4 shrink-0" />
                                <span className="whitespace-nowrap">{label}</span>
                                {activeDot ? <span className="ml-auto size-1.5 shrink-0 rounded-full bg-emerald-500" /> : null}
                            </button>
                        ))}
                        <div className="my-1 hidden border-t border-stone-200 md:block dark:border-stone-800" />
                        <button
                            type="button"
                            onClick={() => selectSection("json")}
                            className={`flex shrink-0 cursor-pointer items-center gap-2.5 rounded-lg px-3 py-2 text-left text-sm transition-colors ${
                                activeSection === "json"
                                    ? "bg-stone-200/80 text-stone-950 dark:bg-white/[0.08] dark:text-white"
                                    : "text-stone-600 hover:bg-stone-100 hover:text-stone-950 dark:text-stone-400 dark:hover:bg-white/[0.04] dark:hover:text-white"
                            }`}
                        >
                            <Code2 className="size-4 shrink-0" />
                            <span className="whitespace-nowrap">JSON 配置</span>
                        </button>
                    </aside>

                    {activeSection === "channels" ? (
                        <aside className="flex min-h-0 shrink-0 flex-col border-b border-stone-200 md:w-48 md:border-r md:border-b-0 dark:border-stone-800">
                            <div className="flex shrink-0 items-center justify-between px-3 pt-3 pb-2">
                                <span className="text-xs font-medium text-stone-500 dark:text-stone-400">渠道</span>
                                <Button type="text" size="small" icon={<Plus className="size-3.5" />} title="新增渠道" aria-label="新增渠道" onClick={() => addChannel()} />
                            </div>
                            <div className="thin-scrollbar flex max-h-44 min-h-0 flex-1 flex-col gap-1 overflow-y-auto px-2.5 pb-3 md:max-h-none">
                                {channels.map((channel, index) => {
                                    const selected = index === activeChannelIndex;
                                    const workflow = isWorkflowProtocol(channel.protocol);
                                    const matched = Boolean(findMatchedSavedChannel(channel));
                                    const ready = workflow ? Boolean((channel.workflows || []).some((entry) => entry.enabled)) : Boolean(channel.enabled && channel.baseUrl.trim() && (channel.apiKey.trim() || matched));
                                    const countLabel = workflow ? `${(channel.workflows || []).filter((entry) => entry.enabled).length}/${(channel.workflows || []).length} 工作流` : `${channel.models.length} 模型`;
                                    return (
                                        <button
                                            key={channel.id || index}
                                            type="button"
                                            title={channel.name || "未命名渠道"}
                                            onClick={() => {
                                                setActiveChannelIndex(index);
                                                setIsWorkflowModalOpen(false);
                                                setIsModelSelectorOpen(false);
                                            }}
                                            className={`flex w-full shrink-0 cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-left text-sm transition-colors ${
                                                selected
                                                    ? "bg-stone-200/80 text-stone-950 dark:bg-white/[0.08] dark:text-white"
                                                    : "text-stone-600 hover:bg-stone-100 hover:text-stone-950 dark:text-stone-400 dark:hover:bg-white/[0.04] dark:hover:text-white"
                                            } ${!workflow && !channel.enabled ? "opacity-60" : ""}`}
                                        >
                                            <span className={`size-1.5 shrink-0 rounded-full ${ready ? "bg-emerald-500" : "bg-stone-400/70"}`} />
                                            <span className="min-w-0 flex-1 truncate font-medium">{channel.name || "未命名渠道"}</span>
                                            <span className="shrink-0 text-xs text-stone-500 dark:text-stone-400">{countLabel}</span>
                                        </button>
                                    );
                                })}
                                {!channels.length ? <div className="px-2 py-1 text-xs text-stone-400 dark:text-stone-500">暂无渠道</div> : null}
                            </div>
                        </aside>
                    ) : null}

                    <div className="thin-scrollbar min-h-0 min-w-0 flex-1 overflow-y-auto p-5 md:p-6">
                        <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false} className={activeSection === "json" ? "hidden" : undefined}>
                            <div className={activeSection === "channels" ? "space-y-5" : "hidden"}>
                                {activeChannel ? (
                                    <div className="flex flex-col gap-4 rounded-xl border border-stone-200 bg-stone-50/60 p-4 dark:border-stone-800 dark:bg-stone-900/40">
                                        <div className={`grid gap-3 ${isWorkflowProtocol(activeChannel.protocol) ? "md:grid-cols-2" : "md:grid-cols-[minmax(0,1fr)_170px_minmax(0,1.4fr)]"}`}>
                                            <Form.Item label="渠道名称" style={{ marginBottom: 0 }}>
                                                <Input value={activeChannel.name} placeholder="例如：88API、Gemini" onChange={(event) => patchActiveChannel({ name: event.target.value })} />
                                            </Form.Item>
                                            <Form.Item label="协议类型" style={{ marginBottom: 0 }}>
                                                <Select
                                                    value={activeChannel.protocol}
                                                    options={modelChannelProtocolOptions}
                                                    onChange={(protocol: AdminModelChannel["protocol"]) => patchActiveChannel({ protocol, baseUrl: modelChannelDefaultBaseUrls[protocol] })}
                                                />
                                            </Form.Item>
                                            {!isWorkflowProtocol(activeChannel.protocol) ? (
                                                <Form.Item label="服务地址 (Base URL)" style={{ marginBottom: 0 }}>
                                                    <Input value={activeChannel.baseUrl} placeholder="https://api.example.com" onChange={(event) => patchActiveChannel({ baseUrl: event.target.value })} />
                                                </Form.Item>
                                            ) : null}
                                        </div>

                                        {isWorkflowProtocol(activeChannel.protocol) ? (
                                            <>
                                                <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-dashed border-stone-300 px-4 py-3 dark:border-stone-700">
                                                    <div className="text-xs text-stone-500 dark:text-stone-400">
                                                        已启用 {(activeChannel.workflows || []).filter((entry) => entry.enabled).length} / {(activeChannel.workflows || []).length} 条工作流，连接信息与工作流节点在配置面板中管理。
                                                    </div>
                                                    <div className="flex items-center gap-2">
                                                        <Button type="primary" size="small" onClick={() => setIsWorkflowModalOpen(true)}>
                                                            配置工作流
                                                        </Button>
                                                        <Popconfirm title="确认删除该渠道？" onConfirm={removeActiveChannel}>
                                                            <Button size="small" danger icon={<Trash2 className="size-3.5" />}>
                                                                删除
                                                            </Button>
                                                        </Popconfirm>
                                                    </div>
                                                </div>
                                                <Form.Item label="备注" style={{ marginBottom: 0 }}>
                                                    <Input value={activeChannel.remark} placeholder="可选备注" onChange={(event) => patchActiveChannel({ remark: event.target.value })} />
                                                </Form.Item>
                                            </>
                                        ) : (
                                            <>
                                                <Form.Item label="API Key" style={{ marginBottom: 0 }}>
                                                    <div className="flex flex-wrap items-center gap-2 xl:flex-nowrap">
                                                        <Input.Password
                                                            className="min-w-0 flex-1"
                                                            value={activeChannel.apiKey}
                                                            placeholder={activeMatchedSaved ? "留空则沿用已保存的 API Key" : "填写该渠道的 API Key"}
                                                            onChange={(event) => patchActiveChannel({ apiKey: event.target.value })}
                                                        />
                                                        <Button type="primary" icon={<RefreshCw className="size-3.5" />} onClick={() => setIsModelSelectorOpen(true)}>
                                                            拉取与选择模型
                                                        </Button>
                                                        <Button onClick={() => openTestDialog(activeChannelIndex)}>测试</Button>
                                                        {activeChannel.protocol === "tokendance" ? (
                                                            <Button onClick={loginTokenDance}>TokenDance 登录</Button>
                                                        ) : activeApiKeyUrl ? (
                                                            <Button icon={<ExternalLink className="size-3.5" />} href={activeApiKeyUrl} target="_blank">
                                                                获取 Key
                                                            </Button>
                                                        ) : null}
                                                        <Popconfirm title="确认删除该渠道？" onConfirm={removeActiveChannel}>
                                                            <Button danger aria-label="删除渠道" icon={<Trash2 className="size-3.5" />} />
                                                        </Popconfirm>
                                                    </div>
                                                </Form.Item>
                                                <div className="grid gap-3 md:grid-cols-[110px_130px_76px_minmax(0,1fr)]">
                                                    <Form.Item label="权重" style={{ marginBottom: 0 }}>
                                                        <InputNumber min={1} step={1} className="!w-full" value={activeChannel.weight} onChange={(value) => patchActiveChannel({ weight: Math.max(1, Number(value) || 1) })} />
                                                    </Form.Item>
                                                    <Form.Item label="超时 (秒)" style={{ marginBottom: 0 }}>
                                                        <InputNumber min={1} step={30} className="!w-full" value={activeChannel.timeout} onChange={(value) => patchActiveChannel({ timeout: Math.max(1, Number(value) || 600) })} />
                                                    </Form.Item>
                                                    <Form.Item label="启用" style={{ marginBottom: 0 }}>
                                                        <div className="flex h-8 items-center">
                                                            <Switch checked={activeChannel.enabled} onChange={(checked) => patchActiveChannel({ enabled: checked })} />
                                                        </div>
                                                    </Form.Item>
                                                    <Form.Item label="备注" style={{ marginBottom: 0 }}>
                                                        <Input value={activeChannel.remark} placeholder="可选备注" onChange={(event) => patchActiveChannel({ remark: event.target.value })} />
                                                    </Form.Item>
                                                </div>
                                                {supportsContracts(activeChannel.protocol) ? (
                                                    <Form.Item label="统一模型适配" extra="启用后，待适配的模型会在生成前拦截。请先在模型选择中同步规范。" style={{ marginBottom: 0 }}>
                                                        <Switch checked={activeChannel.strictContracts} onChange={(checked) => patchActiveChannel({ strictContracts: checked })} />
                                                    </Form.Item>
                                                ) : null}
                                                <div className="flex flex-wrap items-center gap-1.5 border-t border-stone-200/80 pt-3 text-xs text-stone-500 dark:border-stone-800 dark:text-stone-400">
                                                    <span>已选 {activeChannel.models.length} 个模型</span>
                                                    {activeChannel.models.length ? (
                                                        <>
                                                            <span className="mx-1 opacity-40">·</span>
                                                            {activeChannel.models.slice(0, 6).map((model) => (
                                                                <span key={model} className="rounded bg-stone-200/70 px-1.5 py-0.5 text-[11px] text-stone-700 dark:bg-stone-800 dark:text-stone-300" title={model}>
                                                                    {modelLabel(model, activeChannel)}
                                                                </span>
                                                            ))}
                                                            {activeChannel.models.length > 6 ? <span className="text-[11px]">+{activeChannel.models.length - 6}</span> : null}
                                                        </>
                                                    ) : (
                                                        <span className="opacity-75">· 填写 API Key 后点击「拉取与选择模型」即可勾选、分类和配置参数转译</span>
                                                    )}
                                                </div>
                                            </>
                                        )}
                                    </div>
                                ) : (
                                    <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-stone-300 px-6 py-8 text-center dark:border-stone-700">
                                        <div className="text-sm text-stone-500 dark:text-stone-400">暂无渠道配置，点击左侧「+」新增渠道或直接选择下方预设渠道创建</div>
                                    </div>
                                )}

                                <ChannelPresetPicker
                                    protocol={activeChannel?.protocol}
                                    baseUrl={activeChannel?.baseUrl}
                                    onSelect={(preset) => activeChannel
                                        ? patchActiveChannel({ name: preset.name, protocol: preset.protocol, baseUrl: preset.baseUrl })
                                        : addChannel({ name: preset.name, protocol: preset.protocol, baseUrl: preset.baseUrl })}
                                />
                            </div>

                            <div className={activeSection === "models" ? "space-y-5" : "hidden"}>
                                <div>
                                    <h3 className="m-0 text-base font-semibold">模型与算力</h3>
                                    <p className="m-0 mt-1 text-xs text-stone-500 dark:text-stone-400">公开配置，决定对前端开放的模型、工作流、默认模型及算力点计费。</p>
                                </div>
                                <Form.Item name={["public", "modelChannel", "availableModels"]} label="系统可用模型（请先在模型渠道中配置）" extra="可选项来自已启用渠道中选择的模型，最终开放哪些模型由这里勾选决定">
                                    <Select mode="multiple" showSearch={{ optionFilterProp: ["label", "value"] }} placeholder="请选择系统可用模型" options={channelModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                </Form.Item>
                                <Form.Item name={["public", "modelChannel", "availableWorkflows"]} label="系统可用工作流" extra="先在工作流渠道启用工作流，再在这里勾选对用户开放的工作流">
                                    <Select mode="multiple" showSearch={{ optionFilterProp: ["label", "value"] }} placeholder="请选择系统可用工作流" options={channelWorkflows} />
                                </Form.Item>
                                <div className="grid gap-4 md:grid-cols-2">
                                    <Form.Item name={["public", "modelChannel", "defaultModel"]} label="默认模型" style={{ marginBottom: 0 }}>
                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                    </Form.Item>
                                    <Form.Item name={["public", "modelChannel", "defaultImageModel"]} label="默认图片模型" style={{ marginBottom: 0 }}>
                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                    </Form.Item>
                                    <Form.Item name={["public", "modelChannel", "defaultVideoModel"]} label="默认视频模型" style={{ marginBottom: 0 }}>
                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                    </Form.Item>
                                    <Form.Item name={["public", "modelChannel", "defaultTextModel"]} label="默认文本模型" style={{ marginBottom: 0 }}>
                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                    </Form.Item>
                                </div>
                            </div>

                            {activeSection === "pricing" && (
                                <div className="space-y-3">
                                    <h3 className="m-0 text-base font-semibold">算力点定价</h3>
                                    <ModelSettingsList
                                        rows={modelRows}
                                        pricingOnly
                                        onConfigure={openModel}
                                        disabled={!hasLoaded || isLoading || isSaving}
                                        tools={<>
                                            <VideoPolicySettings onApply={(next, costs) => {
                                                updateChannels(next);
                                                if (costs) form.setFieldValue(["public", "modelChannel", "modelCosts"], costs);
                                            }} />
                                            <OfficialPriceSync />
                                        </>}
                                    />
                                </div>
                            )}

                            {activeSection === "management" && (
                                <div className="space-y-3">
                                    <h3 className="m-0 text-base font-semibold">模型管理</h3>
                                    <ModelSettingsList rows={modelRows} onConfigure={openModel} disabled={!hasLoaded || isLoading || isSaving} />
                                </div>
                            )}

                            <div className={activeSection === "site" ? "space-y-4" : "hidden"}>
                                <AnnouncementSettingsFields />
                                <HomepageSettingsFields />
                            </div>

                            <div className={activeSection === "recharge" ? "space-y-4" : "hidden"}>
                                <RechargeSettingsFields />
                            </div>

                            <div className={activeSection === "prompts" ? "space-y-5" : "hidden"}>
                                <div>
                                    <h3 className="m-0 text-base font-semibold">内置 / 系统提示词</h3>
                                    <p className="m-0 mt-1 text-xs text-stone-500 dark:text-stone-400">公开配置，会自动附加到对应类型的模型请求前，不在用户输入中展示。</p>
                                </div>
                                <div className="grid gap-4 md:grid-cols-2">
                                    <Form.Item name={["public", "modelChannel", "systemPrompts", "image"]} label="生图系统提示词" style={{ marginBottom: 0 }}>
                                        <Input.TextArea rows={4} placeholder="会自动追加在生图提示词前，不在输入框中展示" />
                                    </Form.Item>
                                    <Form.Item name={["public", "modelChannel", "systemPrompts", "video"]} label="视频系统提示词" style={{ marginBottom: 0 }}>
                                        <Input.TextArea rows={4} placeholder="会自动追加在视频提示词前" />
                                    </Form.Item>
                                    <Form.Item name={["public", "modelChannel", "systemPrompts", "text"]} label="文本/问答系统提示词" style={{ marginBottom: 0 }}>
                                        <Input.TextArea rows={4} placeholder="用于画布问答、AI 文本等文本模型调用" />
                                    </Form.Item>
                                    <Form.Item name={["public", "modelChannel", "systemPrompts", "workflow"]} label="工作流运行系统提示词" style={{ marginBottom: 0 }}>
                                        <Input.TextArea rows={4} placeholder="用于工作流运行时补充统一创作要求" />
                                    </Form.Item>
                                </div>
                                <Form.Item name={["public", "modelChannel", "systemPrompts", "workflowAgent"]} label="工作流创建 Agent 系统提示词" style={{ marginBottom: 0 }}>
                                    <Input.TextArea rows={6} placeholder="控制 AI 创建工作流的输出规范和默认参数" />
                                </Form.Item>
                                <Form.Item name={["public", "modelChannel", "systemPrompt"]} hidden>
                                    <Input />
                                </Form.Item>
                            </div>

                            <div className={activeSection === "auth" ? "space-y-5" : "hidden"}>
                                <div>
                                    <h3 className="m-0 text-base font-semibold">权限与登录</h3>
                                    <p className="m-0 mt-1 text-xs text-stone-500 dark:text-stone-400">控制前端渠道使用权限、新用户注册及 Linux.do、Casdoor 登录。</p>
                                </div>
                                <div className="grid gap-3 md:grid-cols-2">
                                    <Form.Item name={["public", "modelChannel", "allowCustomChannel"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                        <SettingSwitchCard title="允许用户自定义渠道（云端/本地切换）" description="关闭后，有云端权限的用户将强制使用云端渠道。" />
                                    </Form.Item>
                                    <Form.Item name={["public", "modelChannel", "allowUserRemoteChannel"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                        <SettingSwitchCard title="允许普通用户使用云端渠道" description="关闭后，普通用户只能使用本地直连；管理员仍可使用云端渠道。" />
                                    </Form.Item>
                                    <Form.Item name={["public", "auth", "allowRegister"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                        <SettingSwitchCard title="允许用户注册" description="关闭后隐藏注册入口，注册接口也会拒绝新用户创建。" />
                                    </Form.Item>
                                </div>
                                <div className="space-y-4 rounded-xl border border-stone-200 bg-stone-50/60 p-4 dark:border-stone-800 dark:bg-stone-900/40">
                                    <div className="flex flex-wrap items-start justify-between gap-3">
                                        <div>
                                            <div className="flex items-center gap-2 text-sm font-medium">
                                                <img src="/icons/linuxdo.svg" alt="" width={18} height={18} />
                                                <span>Linux.do 登录</span>
                                            </div>
                                            <p className="m-0 mt-1 text-xs text-stone-500 dark:text-stone-400">
                                                回调地址为 /api/auth/linux-do/callback，请在 Linux.do 应用后台拼接站点前缀。{" "}
                                                <Typography.Link href="https://connect.linux.do" target="_blank" rel="noreferrer">
                                                    管理 LinuxDO OAuth App
                                                </Typography.Link>
                                            </p>
                                        </div>
                                        <Form.Item name={["public", "auth", "linuxDo", "enabled"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                            <Switch />
                                        </Form.Item>
                                    </div>
                                    <div className="grid gap-4 md:grid-cols-2">
                                        <Form.Item name={["private", "auth", "linuxDo", "clientId"]} label="Linux.do Client ID" style={{ marginBottom: 0 }}>
                                            <Input placeholder="输入 Linux.do OAuth App 的 ID" />
                                        </Form.Item>
                                        <Form.Item name={["private", "auth", "linuxDo", "clientSecret"]} label="Linux.do Client Secret" style={{ marginBottom: 0 }}>
                                            <Input.Password placeholder="留空则沿用已保存的密钥" />
                                        </Form.Item>
                                    </div>
                                </div>
                                <Card size="small" title="Casdoor 统一登录">
                                    <Typography.Paragraph type="secondary">在 Casdoor 应用中启用授权码流程，并将下方完整回调地址加入 Redirect URLs。首次登录创建普通用户，遵循本站注册开关；不自动合并已有账号。</Typography.Paragraph>
                                    <Row gutter={16}>
                                        <Col xs={24} md={6}><Form.Item name={["public", "auth", "casdoor", "enabled"]} label="开启 Casdoor 登录" valuePropName="checked"><Switch /></Form.Item></Col>
                                        <Col xs={24} md={18}><Form.Item name={["private", "auth", "casdoor", "issuer"]} label="Casdoor 服务地址（Issuer）"><Input placeholder="https://sso.example.com" /></Form.Item></Col>
                                        <Col xs={24} md={12}><Form.Item name={["private", "auth", "casdoor", "clientId"]} label="Client ID"><Input /></Form.Item></Col>
                                        <Col xs={24} md={12}><Form.Item name={["private", "auth", "casdoor", "clientSecret"]} label="Client Secret"><Input.Password placeholder="留空则沿用已保存的密钥" /></Form.Item></Col>
                                        <Col span={24}><Form.Item name={["private", "auth", "casdoor", "redirectUri"]} label="完整回调地址"><Input placeholder="https://你的画布域名/api/auth/casdoor/callback" /></Form.Item></Col>
                                    </Row>
                                </Card>
                            </div>

                            <div className={activeSection === "storage" ? "space-y-5" : "hidden"}>
                                <div>
                                    <h3 className="m-0 text-base font-semibold">数据存储</h3>
                                    <p className="m-0 mt-1 text-xs text-stone-500 dark:text-stone-400">私有配置，根据对象存储配置和启用状态自动识别并切换存储模式。</p>
                                </div>
                                <div className="grid gap-3 md:grid-cols-2">
                                    <Form.Item name={["private", "storage", "allowUserProvider"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                        <SettingSwitchCard title="允许用户配置 S3/WebDAV" description="开启后，用户在前端「模型与设置」中可配置个人对象存储。" />
                                    </Form.Item>
                                    <Form.Item name={["private", "storage", "allowUserGlobalProvider"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                        <SettingSwitchCard title="允许用户使用全局配置渠道" description="允许登录用户使用后台配置的全局对象存储渠道。" />
                                    </Form.Item>
                                    <Form.Item name={["private", "storage", "autoSyncAllAssets"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                        <SettingSwitchCard title="全部素材云端同步" description="上传、导入及生成的图片、视频、音频自动同步到可用云存储。" />
                                    </Form.Item>
                                    <Form.Item name={["private", "storage", "capacityCheck", "enabled"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                        <SettingSwitchCard title="定时统计容量" description="按 Cron 定时统计存储桶已用空间，达到上限自动禁用。" />
                                    </Form.Item>
                                </div>
                                <div className="grid gap-4 md:grid-cols-3">
                                    <Form.Item label="存储模式" style={{ marginBottom: 0 }}>
                                        <Input disabled value="自动识别 (动态切换)" />
                                    </Form.Item>
                                    <Form.Item name={["private", "storage", "capacityCheck", "cron"]} label="容量统计 Cron" style={{ marginBottom: 0 }}>
                                        <Input placeholder="0 */6 * * *" />
                                    </Form.Item>
                                    <Form.Item name={["private", "storage", "capacityLimitBytes"]} label="容量上限 (字节)" extra="默认 9GB，达到上限后自动禁用该配置" style={{ marginBottom: 0 }}>
                                        <InputNumber min={1} className="!w-full" />
                                    </Form.Item>
                                </div>
                                <Form.List name={["private", "storage", "providers"]}>
                                    {(fields, { add, remove }) => (
                                        <div className="space-y-3 border-t border-stone-200 pt-5 dark:border-stone-800">
                                            <div className="flex flex-wrap items-center justify-between gap-2">
                                                <div className="text-sm font-medium">存储渠道列表</div>
                                                <Space>
                                                    <Button size="small" icon={<PlusOutlined />} disabled={measuringProviderIndex !== null} onClick={() => add(newAdminStorageProvider("s3", storageProviders))}>
                                                        新增 S3/R2
                                                    </Button>
                                                    <Button size="small" icon={<PlusOutlined />} disabled={measuringProviderIndex !== null} onClick={() => add(newAdminStorageProvider("webdav", storageProviders))}>
                                                        新增 WebDAV
                                                    </Button>
                                                </Space>
                                            </div>
                                            {fields.map((field) => {
                                                const provider = storageProviders[field.name] || emptyS3StorageProvider;
                                                const isWebDAV = provider.type === "webdav";
                                                const weightField = (
                                                    <Col xs={24} md={3}>
                                                        <Form.Item name={[field.name, "weight"]} label="权重">
                                                            <InputNumber min={1} className="!w-full" />
                                                        </Form.Item>
                                                    </Col>
                                                );
                                                return (
                                                    <div key={field.key} className="space-y-3 rounded-xl border border-stone-200 bg-stone-50/60 p-4 dark:border-stone-800 dark:bg-stone-900/40">
                                                        <div className="flex items-center justify-between gap-2">
                                                            <Space size={8}>
                                                                <Tag className="!m-0">{isWebDAV ? "WebDAV" : "S3 / R2"}</Tag>
                                                                <span className="text-sm font-medium">{provider.name || (isWebDAV ? "未命名 WebDAV" : "未命名 S3/R2")}</span>
                                                            </Space>
                                                            <Space size={8}>
                                                                <Button size="small" loading={measuringProviderIndex === field.name} disabled={measuringProviderIndex !== null && measuringProviderIndex !== field.name} onClick={() => void measureStorageProviderAt(field.name)}>
                                                                    统计容量
                                                                </Button>
                                                                <Button danger size="small" icon={<DeleteOutlined />} disabled={measuringProviderIndex !== null} onClick={() => remove(field.name)} />
                                                            </Space>
                                                        </div>
                                                        <Form.Item name={[field.name, "id"]} hidden>
                                                            <Input />
                                                        </Form.Item>
                                                        <Form.Item name={[field.name, "type"]} hidden>
                                                            <Input />
                                                        </Form.Item>
                                                        <Row gutter={12}>
                                                            <Col xs={24} md={6}>
                                                                <Form.Item name={[field.name, "name"]} label="名称">
                                                                    <Input placeholder={isWebDAV ? "WebDAV" : "Cloudflare R2"} />
                                                                </Form.Item>
                                                            </Col>
                                                            <Col xs={24} md={isWebDAV ? 8 : 6}>
                                                                <Form.Item name={[field.name, "endpoint"]} label={isWebDAV ? "WebDAV 地址" : "Endpoint"}>
                                                                    <Input placeholder={isWebDAV ? "https://dav.example.com/webdav" : "https://<account>.r2.cloudflarestorage.com"} />
                                                                </Form.Item>
                                                            </Col>
                                                            {isWebDAV && (
                                                                <Col xs={24} md={3}>
                                                                    <Form.Item name={[field.name, "allowPrivateNetwork"]} label="允许内网" valuePropName="checked">
                                                                        <Switch />
                                                                    </Form.Item>
                                                                </Col>
                                                            )}
                                                            {!isWebDAV && (
                                                                <>
                                                                    <Col xs={24} md={3}>
                                                                        <Form.Item name={[field.name, "region"]} label="Region">
                                                                            <Input placeholder="auto" />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={24} md={3}>
                                                                        <Form.Item name={[field.name, "bucket"]} label="Bucket">
                                                                            <Input />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={24} md={3}>
                                                                        <Form.Item name={[field.name, "bucketInHost"]} label="路径 / 子域名" valuePropName="checked">
                                                                            <Switch />
                                                                        </Form.Item>
                                                                    </Col>
                                                                </>
                                                            )}
                                                            <Col xs={24} md={isWebDAV ? 4 : 3}>
                                                                <Form.Item name={[field.name, "enabled"]} label="启用" valuePropName="checked">
                                                                    <Switch
                                                                        onChange={(checked) => {
                                                                            if (!checked) return;
                                                                            const providers = form.getFieldValue(["private", "storage", "providers"]) || [];
                                                                            const type = form.getFieldValue(["private", "storage", "providers", field.name, "type"]);
                                                                            providers.forEach((item: AdminStorageProvider, i: number) => {
                                                                                if (i !== field.name && item.type !== type) {
                                                                                    form.setFieldValue(["private", "storage", "providers", i, "enabled"], false);
                                                                                }
                                                                            });
                                                                        }}
                                                                    />
                                                                </Form.Item>
                                                            </Col>
                                                            {isWebDAV && weightField}
                                                            {isWebDAV ? (
                                                                <>
                                                                    <Col xs={24} md={6}>
                                                                        <Form.Item name={[field.name, "pathPrefix"]} label="远程目录">
                                                                            <Input placeholder="请输入远程目录" />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={24} md={6}>
                                                                        <Form.Item name={[field.name, "username"]} label="用户名">
                                                                            <Input />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={24} md={6}>
                                                                        <Form.Item name={[field.name, "password"]} label="密码 / 应用密码">
                                                                            <Input.Password placeholder="留空沿用已保存密码" />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={0} md={6} />
                                                                </>
                                                            ) : (
                                                                <>
                                                                    <Col xs={24} md={6}>
                                                                        <Form.Item name={[field.name, "accessKeyId"]} label="Access Key ID">
                                                                            <Input />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={24} md={6}>
                                                                        <Form.Item name={[field.name, "secretAccessKey"]} label="Secret Access Key">
                                                                            <Input.Password placeholder="留空沿用已保存密钥" />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={24} md={6}>
                                                                        <Form.Item name={[field.name, "publicBaseUrl"]} label="公开访问域名">
                                                                            <Input placeholder="可选，不填则走后端代理读取" />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    <Col xs={24} md={3}>
                                                                        <Form.Item name={[field.name, "pathPrefix"]} label="路径前缀">
                                                                            <Input placeholder="canvas" />
                                                                        </Form.Item>
                                                                    </Col>
                                                                    {weightField}
                                                                </>
                                                            )}
                                                            <Col xs={24} md={4}>
                                                                <Form.Item label="已用容量" style={{ marginBottom: 0 }}>
                                                                    <Typography.Text>{formatStorageBytes(provider.capacityBytes || 0)}</Typography.Text>
                                                                </Form.Item>
                                                            </Col>
                                                            <Col xs={24} md={5}>
                                                                <Form.Item name={[field.name, "capacityCheckedAt"]} label="统计时间" style={{ marginBottom: 0 }}>
                                                                    <Input disabled />
                                                                </Form.Item>
                                                            </Col>
                                                            <Col xs={24} md={3}>
                                                                <Form.Item name={[field.name, "capacityExceeded"]} label="超限" valuePropName="checked" style={{ marginBottom: 0 }}>
                                                                    <Switch disabled />
                                                                </Form.Item>
                                                            </Col>
                                                        </Row>
                                                    </div>
                                                );
                                            })}
                                        </div>
                                    )}
                                </Form.List>
                            </div>

                            <div className={activeSection === "system" ? "space-y-5" : "hidden"}>
                                <div>
                                    <h3 className="m-0 text-base font-semibold">日志与同步</h3>
                                    <p className="m-0 mt-1 text-xs text-stone-500 dark:text-stone-400">私有配置，管理 AI 调用日志留存策略和内置提示词定时同步任务。</p>
                                </div>
                                <div className="space-y-4 rounded-xl border border-stone-200 bg-stone-50/60 p-4 dark:border-stone-800 dark:bg-stone-900/40">
                                    <div className="text-sm font-medium">AI 调用日志</div>
                                    <div className="grid gap-3 md:grid-cols-2">
                                        <Form.Item name={["private", "aiLog", "localDirectReportEnabled"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                            <SettingSwitchCard title="本地直连日志上报" description="关闭后本地直连不上报；云端渠道仍默认记录。" />
                                        </Form.Item>
                                        <Form.Item name={["private", "aiLog", "cleanup", "enabled"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                            <SettingSwitchCard title="开启自动清理" description="日志按天写入本地文件，不保存到 SQLite。" />
                                        </Form.Item>
                                    </div>
                                    <div className="grid gap-4 md:grid-cols-2">
                                        <Form.Item name={["private", "aiLog", "cleanup", "retentionDays"]} label="保留天数" extra="默认保留 14 天，超过后定时删除对应日期日志文件" style={{ marginBottom: 0 }}>
                                            <InputNumber min={1} precision={0} className="!w-full" />
                                        </Form.Item>
                                        <Form.Item name={["private", "aiLog", "cleanup", "cron"]} label="清理 Cron" style={{ marginBottom: 0 }}>
                                            <Input placeholder="0 3 * * *" />
                                        </Form.Item>
                                    </div>
                                </div>
                                <div className="space-y-4 rounded-xl border border-stone-200 bg-stone-50/60 p-4 dark:border-stone-800 dark:bg-stone-900/40">
                                    <div className="flex items-center justify-between gap-3">
                                        <div>
                                            <div className="text-sm font-medium">提示词定时同步</div>
                                            <div className="mt-0.5 text-xs text-stone-500 dark:text-stone-400">默认每天 0 点同步内置 GitHub 远程提示词源。</div>
                                        </div>
                                        <Form.Item name={["private", "promptSync", "enabled"]} valuePropName="checked" style={{ marginBottom: 0 }}>
                                            <Switch />
                                        </Form.Item>
                                    </div>
                                    <Form.Item name={["private", "promptSync", "cron"]} label="Cron 表达式" style={{ marginBottom: 0 }}>
                                        <Input placeholder="0 0 * * *" />
                                    </Form.Item>
                                </div>
                            </div>
                        </Form>

                        {activeSection === "json" ? (
                            <div className="space-y-4">
                                <div className="flex flex-wrap items-center justify-between gap-3">
                                    <Segmented
                                        value={jsonTab}
                                        onChange={(value) => setJsonTab(value as SettingsTabKey)}
                                        options={[
                                            { label: "公开配置（对外暴露）", value: "public" },
                                            { label: "私有配置（仅后台保存）", value: "private" },
                                        ]}
                                    />
                                    <Space>
                                        {jsonError ? (
                                            <Tag color="error">{jsonError}</Tag>
                                        ) : (
                                            <Tag color="success" icon={<CheckCircleOutlined />}>
                                                JSON 格式正确
                                            </Tag>
                                        )}
                                        <Button icon={<FormatPainterOutlined />} onClick={() => formatJson(jsonTab)}>
                                            格式化
                                        </Button>
                                    </Space>
                                </div>
                                <div style={{ overflow: "hidden", border: "1px solid var(--ant-color-border)", borderRadius: 8 }}>
                                    <CodeMirror
                                        value={activeJsonText}
                                        height="520px"
                                        extensions={[json(), jsonEditorTheme]}
                                        basicSetup={{ foldGutter: true, lineNumbers: true, highlightActiveLine: true, highlightActiveLineGutter: true }}
                                        theme="none"
                                        onChange={(value) => setJsonText((current) => ({ ...current, [jsonTab]: value }))}
                                        style={{ fontSize: 13 }}
                                    />
                                </div>
                            </div>
                        ) : null}
                    </div>
                </div>
            </div>

            {modelEditor && (
                <ModelSettingsDrawer
                    key={modelEditor.row.model}
                    row={modelEditor.row}
                    pricingOnly={modelEditor.tab === "pricing"}
                    channels={channels}
                    token={token || undefined}
                    imagePricing={supportsImagePricing(modelEditor.row.model)}
                    pricesForRule={(rule) => priceOptionsForModel(modelEditor.row.model, rule)}
                    onSave={async (edit) => {
                        if (modelEditor.tab !== "pricing") {
                            await saveModelEdit(edit);
                        } else if (edit.rates) {
                            const current = form.getFieldValue(["public", "modelChannel", "modelCosts"]) as AdminModelCost[] | undefined;
                            const next = replaceSavedModelPrices(current ?? modelCosts, edit.model, edit.rates);
                            form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
                            message.info("已应用到表单，保存设置后生效");
                        }
                    }}
                    onClose={() => setModelEditor(undefined)}
                />
            )}

            {isWorkflowModalOpen && activeChannel && isWorkflowProtocol(activeChannel.protocol) ? (
                <Modal
                    title={`${activeChannel.name || "工作流渠道"} · ${activeChannel.protocol === "runninghub" ? "RunningHub" : "ComfyUI"} 工作流`}
                    open
                    width="75vw"
                    centered
                    onCancel={() => setIsWorkflowModalOpen(false)}
                    footer={
                        <Space>
                            <Button onClick={() => setIsWorkflowModalOpen(false)}>关闭</Button>
                            <Button type="primary" loading={isSaving} disabled={!hasLoaded || isLoading || measuringProviderIndex !== null} onClick={() => void saveSettings()}>
                                保存设置
                            </Button>
                        </Space>
                    }
                    styles={{ body: { maxHeight: "76vh", overflowY: "auto" } }}
                >
                    <WorkflowChannelPane
                        key={`${activeChannel.id}:${activeChannel.protocol}`}
                        channel={activeChannel as WorkflowChannelSettings}
                        workflows={activeChannel.workflows || []}
                        token={token || ""}
                        admin={{ index: activeMatchedSaved?.index, channel: activeChannel }}
                        onChannelChange={(patch) => patchActiveChannel(patch)}
                        onBridgeDeleted={(bridgeId) => updateChannels(channels.map((channel) => channel.protocol === "comfyui" && channel.bridgeId === bridgeId ? { ...channel, bridgeId: "" } : channel))}
                        onWorkflowsChange={(workflows) => patchActiveChannel({ workflows })}
                        onBeforeTest={async () => {
                            const saved = savedSnapshot?.private.channels.find((item) => item.id === activeChannel.id);
                            if (!saved?.id) throw new Error("请先保存设置后再测试");
                            if (JSON.stringify(normalizeChannel(activeChannel)) !== JSON.stringify(normalizeChannel(saved))) throw new Error("当前配置有未保存修改，请先保存设置后再测试");
                            return saved.id;
                        }}
                    />
                </Modal>
            ) : null}

            {isModelSelectorOpen && activeChannel ? (
                <ChannelModelSelectorModal
                    channel={activeChannel}
                    parameterTranslation={activeChannel.parameterTranslation || ""}
                    models={activeChannel.models || []}
                    onCancel={() => setIsModelSelectorOpen(false)}
                    onConfirm={confirmChannelModelSelector}
                    onFetchModels={fetchChannelModelList}
                    supportsOnlineSearch
                    onTranslateDescription={token ? (model, original) => translateAdminModelDescription(token, { protocol: activeChannel.protocol, model, original }) : undefined}
                    onSyncContracts={supportsContracts(activeChannel.protocol) ? async (models) => {
                        if (!token) return;
                        return syncChannelContracts(token, { index: activeMatchedSaved?.index, channel: normalizeChannel({ ...activeChannel, models }) });
                    } : undefined}
                />
            ) : null}

            <Modal
                title={
                    <Space>
                        {testChannel?.name || "渠道"} 渠道的模型测试<Typography.Text type="secondary">共 {testChannel?.models.length || 0} 个模型</Typography.Text>
                    </Space>
                }
                open={testChannelIndex !== null}
                width={920}
                onCancel={closeTestDialog}
                footer={
                    <Space>
                        <Button onClick={closeTestDialog}>取消</Button>
                        <Button type="primary" disabled={!selectedTestModels.length || testingModels.length > 0} onClick={() => void batchTestModels()}>
                            批量测试 {selectedTestModels.length} 个模型
                        </Button>
                    </Space>
                }
                destroyOnHidden
            >
                <Flex vertical gap={12}>
                    <Typography.Text type="secondary">测试会向选中模型发送最小测试请求，用于确认渠道是否有响应。</Typography.Text>
                    <Input.Search placeholder="搜索模型..." allowClear value={testKeyword} onChange={(event) => setTestKeyword(event.target.value)} />
                    <Table
                        rowKey="model"
                        pagination={false}
                        scroll={{ y: 420 }}
                        dataSource={testModels.map((model) => ({ model }))}
                        rowSelection={{
                            selectedRowKeys: selectedTestModels,
                            onChange: (keys) => setSelectedTestModels(keys.map(String)),
                        }}
                        columns={[
                            { title: "模型名称", dataIndex: "model", render: (value) => <Typography.Text strong title={value}>{modelLabel(value, testChannel)}</Typography.Text> },
                            {
                                title: "状态",
                                dataIndex: "model",
                                width: 260,
                                render: (value) => {
                                    if (testingModels.includes(value)) return <Tag icon={<LoadingOutlined className="animate-spin" />}>测试中</Tag>;
                                    const result = testResults[value];
                                    if (!result) return <Tag>未开始</Tag>;
                                    return result.status === "success" ? (
                                        <Space size={6} wrap>
                                            <Tag color="success">成功</Tag>
                                            <Typography.Text type="secondary">请求时长: {result.duration}</Typography.Text>
                                            {result.message && result.message !== "ok" ? <Typography.Text type="secondary">{result.message}</Typography.Text> : null}
                                        </Space>
                                    ) : (
                                        <Typography.Text type="danger">{result.message}</Typography.Text>
                                    );
                                },
                            },
                            {
                                title: "操作",
                                key: "actions",
                                width: 120,
                                render: (_, item) => (
                                    <Button size="small" loading={testingModels.includes(item.model)} onClick={() => void testModelOnline(item.model)}>
                                        测试
                                    </Button>
                                ),
                            },
                        ]}
                    />
                </Flex>
            </Modal>
        </main>
    );
}

function normalizeSettings(settings: Partial<AdminSettings> = {}): AdminSettings {
    const privateSetting = normalizePrivateSetting(settings.private);
    return {
        public: {
            ...normalizePublicSetting(settings.public),
        },
        private: privateSetting,
    };
}

function normalizePublicSetting(setting: Partial<AdminSettings["public"]> = {}): AdminSettings["public"] {
    return {
        ...emptySettings.public,
        homepage: resolveHomepage(setting.homepage),
        announcements: resolveAnnouncements(setting.announcements),
        modelChannel: {
            ...emptySettings.public.modelChannel,
            ...(setting.modelChannel || {}),
            availableModels: setting.modelChannel?.availableModels || [],
            availableWorkflows: setting.modelChannel?.availableWorkflows || [],
            modelCosts: normalizeModelCosts(setting.modelChannel?.modelCosts || []),
            channels: setting.modelChannel?.channels || [],
            systemPrompts: {
                ...emptySettings.public.modelChannel.systemPrompts,
                image: setting.modelChannel?.systemPrompts?.image || "",
                video: setting.modelChannel?.systemPrompts?.video || "",
                text: setting.modelChannel?.systemPrompts?.text || "",
                workflow: setting.modelChannel?.systemPrompts?.workflow || "",
                workflowAgent: setting.modelChannel?.systemPrompts?.workflowAgent || "",
            },
        },
        auth: {
            allowRegister: setting.auth?.allowRegister !== false,
            casdoor: { enabled: setting.auth?.casdoor?.enabled === true },
            linuxDo: {
                enabled: setting.auth?.linuxDo?.enabled === true,
            },
        },
        storage: {
            mode: setting.storage?.mode || "local_indexeddb",
            allowUserProvider: setting.storage?.allowUserProvider === true,
        },
    };
}


function normalizePrivateSetting(setting: Partial<AdminSettings["private"]> = {}): AdminSettings["private"] {
    return {
        pricingMultiplier: setting.pricingMultiplier ?? 1.5,
        recharge: normalizeRechargeSettings(setting.recharge),
        channels: (setting.channels || []).map(normalizeChannel),
        promptSync: {
            enabled: setting.promptSync?.enabled !== false,
            cron: setting.promptSync?.cron || "0 0 * * *",
        },
        aiLog: {
            localDirectReportEnabled: setting.aiLog?.localDirectReportEnabled === true,
            cleanup: {
                enabled: setting.aiLog?.cleanup?.enabled === true,
                retentionDays: Number(setting.aiLog?.cleanup?.retentionDays) || 14,
                cron: setting.aiLog?.cleanup?.cron || "0 3 * * *",
            },
        },
        auth: {
            casdoor: { issuer: setting.auth?.casdoor?.issuer || "", clientId: setting.auth?.casdoor?.clientId || "", clientSecret: setting.auth?.casdoor?.clientSecret || "", redirectUri: setting.auth?.casdoor?.redirectUri || "" },
            linuxDo: {
                clientId: setting.auth?.linuxDo?.clientId || "",
                clientSecret: setting.auth?.linuxDo?.clientSecret || "",
            },
        },
        storage: {
            mode: setting.storage?.mode || "local_indexeddb",
            allowUserProvider: setting.storage?.allowUserProvider === true,
            allowUserGlobalProvider: setting.storage?.allowUserGlobalProvider === true,
            autoSyncAllAssets: setting.storage?.autoSyncAllAssets === true,
            providers: (setting.storage?.providers || []).map(normalizeStorageProvider),
            roundRobinCursor: Number(setting.storage?.roundRobinCursor) || 0,
            capacityCheck: {
                enabled: setting.storage?.capacityCheck?.enabled === true,
                cron: setting.storage?.capacityCheck?.cron || "0 */6 * * *",
            },
            capacityLimitBytes: Number(setting.storage?.capacityLimitBytes) || 9 * 1024 * 1024 * 1024,
        },
    };
}

function normalizeStorageProvider(item: Partial<AdminStorageProvider> = {}): AdminStorageProvider {
    const type = item.type === "webdav" ? "webdav" : "s3";
    return {
        ...(type === "webdav" ? emptyWebDAVStorageProvider : emptyS3StorageProvider),
        ...item,
        id: item.id || "",
        type,
        region: type === "s3" ? item.region || "auto" : "",
        weight: Math.max(1, Number(item.weight) || 1),
        enabled: item.enabled !== false,
        capacityBytes: Number(item.capacityBytes) || 0,
        capacityCheckedAt: item.capacityCheckedAt || "",
        capacityExceeded: item.capacityExceeded === true,
    };
}

function newAdminStorageProvider(type: AdminStorageProvider["type"], providers: AdminStorageProvider[]) {
    const template = type === "webdav" ? emptyWebDAVStorageProvider : emptyS3StorageProvider;
    return {
        ...template,
        id: `storage-${nanoid(16)}`,
        enabled: !providers.some((provider) => provider.enabled && provider.type !== type),
    };
}

function normalizeChannel(item: Partial<AdminModelChannel> = {}): AdminModelChannel {
    return {
        id: item.id || "",
        protocol: item.protocol || "openai",
        name: item.name || "",
        baseUrl: item.baseUrl || "",
        apiKey: item.apiKey || "",
        models: item.models || [],
        modelCapabilities: item.modelCapabilities || {},
        modelMetadata: item.modelMetadata || {},
        ...(item.protocol === "fal" && item.videoPolicies ? { videoPolicies: Object.fromEntries(Object.entries(item.videoPolicies).filter(([name]) => item.models?.includes(name))) } : {}),
        ...(item.protocol === "fal" && item.imageUpscalePolicies ? { imageUpscalePolicies: Object.fromEntries(Object.entries(item.imageUpscalePolicies).filter(([name]) => item.models?.includes(name))) } : {}),
        ...(item.protocol === "fal" && item.imageInputPolicies ? { imageInputPolicies: Object.fromEntries(Object.entries(item.imageInputPolicies).filter(([name]) => item.models?.includes(name))) } : {}),
        strictContracts: item.strictContracts === true,
        parameterTranslation: item.parameterTranslation || "",
        uploadApiKey: item.uploadApiKey || "",
        bridgeId: item.bridgeId || "",
        comfyUrl: item.comfyUrl || "",
        workflowDir: item.workflowDir || "",
        workflows: item.workflows || [],
        weight: Math.max(1, Number(item.weight) || 1),
        timeout: Math.max(1, Number(item.timeout) || 600),
        enabled: item.enabled !== false,
        remark: item.remark || "",
    };
}

function fallbackPriceResolutionOptions(model: string) {
    if (geminiVideoOperation(model) !== "upscale") return videoResolutionOptions;
    return geminiVideoResolutions("upscale").map((resolution) => ({
        value: resolution.replace(/p$/, ""),
        label: resolution === "4k" ? "4K" : resolution,
    }));
}

function mergeChannelApiKeys(currentChannels: AdminModelChannel[], saved: AdminSettings): AdminSettings {
    const channels = saved.private.channels.map((item) => {
        const source = currentChannels.find((channel) => Boolean(channel.id && channel.id === item.id && channel.protocol === item.protocol && normalizeBaseUrl(channel.baseUrl) === normalizeBaseUrl(item.baseUrl)));
        return { ...item, apiKey: item.apiKey || source?.apiKey || "", uploadApiKey: item.uploadApiKey || source?.uploadApiKey || "" };
    });
    return {
        public: saved.public,
        private: { ...saved.private, channels },
    };
}

function collectChannelModels(channels: AdminModelChannel[]) {
    return uniqueModels(channels.filter((channel) => channel.enabled && !isWorkflowProtocol(channel.protocol)).flatMap((channel) => channel.models || []));
}

function collectChannelWorkflows(channels: AdminModelChannel[]) {
    return channels.flatMap((channel) => isWorkflowProtocol(channel.protocol) ? (channel.workflows || []).filter((entry) => entry.enabled && entry.provider === channel.protocol).map((entry) => ({ label: `${channel.name} · ${entry.title || entry.workflowId}（工作流）`, value: `workflow:system:${channel.id}:${entry.kind}:${entry.workflowId}` })) : []);
}

function normalizeBaseUrl(url = "") {
    return url.trim().replace(/\/+$/, "");
}

function SettingSwitchCard({ title, description, checked, onChange }: { title: string; description: string; checked?: boolean; onChange?: (checked: boolean) => void }) {
    return (
        <div className="rounded-lg border border-stone-200 px-3.5 py-2.5 dark:border-stone-800">
            <div className="flex items-center justify-between gap-3">
                <div className="text-sm font-medium">{title}</div>
                <Switch checked={checked} onChange={onChange} />
            </div>
            <div className="mt-1 text-xs leading-5 text-stone-500 dark:text-stone-400">{description}</div>
        </div>
    );
}

function uniqueModels(models: string[]) {
    return Array.from(new Set(models.filter(Boolean)));
}

function filterModels(models: string[], options: string[]) {
    const optionSet = new Set(options);
    return uniqueModels(models).filter((model) => optionSet.has(model));
}

function formatStorageBytes(bytes: number) {
    if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let value = bytes;
    let index = 0;
    while (value >= 1024 && index < units.length - 1) {
        value /= 1024;
        index += 1;
    }
    return `${value.toFixed(index === 0 ? 0 : 2)} ${units[index]}`;
}

function parseTabJson(tab: "public", value: string): AdminSettings["public"] | null;
function parseTabJson(tab: "private", value: string): AdminSettings["private"] | null;
function parseTabJson(tab: SettingsTabKey, value: string): AdminSettings[SettingsTabKey] | null;
function parseTabJson(tab: SettingsTabKey, value: string): AdminSettings[SettingsTabKey] | null {
    try {
        const parsed = JSON.parse(value);
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
        return tab === "public" ? normalizePublicSetting(parsed as Partial<AdminSettings["public"]>) : normalizePrivateSetting(parsed as Partial<AdminSettings["private"]>);
    } catch {
        return null;
    }
}

function collectSettings(form: ReturnType<typeof Form.useForm<AdminSettings>>[0], isJsonMode: boolean, jsonText: Record<SettingsTabKey, string>, channels: AdminModelChannel[], message: { error: (value: string) => void }) {
    const raw = form.getFieldsValue(true) as AdminSettings;
    const values = normalizeSettings({ ...raw, private: { ...raw.private, channels } });
    if (isJsonMode) {
        const publicSetting = parseTabJson("public", jsonText.public);
        if (!publicSetting) {
            message.error("公开配置 JSON 格式不正确");
            return null;
        }
        const privateSetting = parseTabJson("private", jsonText.private);
        if (!privateSetting) {
            message.error("私有配置 JSON 格式不正确");
            return null;
        }
        values.public = publicSetting;
        values.private = privateSetting;
    }
    const motionTransfer = (model: string) => values.private.channels.some((channel) => channel.enabled && channel.videoPolicies?.[model]?.mode === "motion_transfer");
    const pricingError = modelPricingError(values.public.modelChannel.modelCosts, motionTransfer);
    if (pricingError) { message.error(pricingError); return null; }
    const splitPolicies = new Map(values.private.channels.flatMap((channel) => Object.entries(channel.videoPolicies ?? {}).filter(([, policy]) => policy.officialPricing.kind === "fal_split_seconds")));
    const splitModels = new Set([...splitPolicies.keys(), ...values.public.modelChannel.modelCosts.filter((rate) => rate.inputVideoCreditsPerSecond !== undefined).map((rate) => rate.model)]);
    for (const model of splitModels) {
        const error = splitVideoPricingError(values.public.modelChannel.modelCosts, model, splitPolicies.get(model));
        if (error) { message.error(error); return null; }
    }
    const invalidReserve = values.public.modelChannel.modelCosts.find((rate) => rate.billingMode === "fal_actual" && activePriceRow(values.public.modelChannel.modelCosts, rate.model, rate.resolution, motionTransfer(rate.model)) && (!Number.isFinite(rate.credits) || Math.round(rate.credits * 100) <= 0));
    if (invalidReserve) {
        message.error(`模型 ${invalidReserve.model}（${invalidReserve.resolution || "默认分辨率"}）的预扣秒价必须大于 0，请填写有效单价或删除此占位档`);
        return null;
    }
    values.public.modelChannel.availableModels = filterModels(values.public.modelChannel.availableModels, collectChannelModels(values.private.channels));
    values.public.modelChannel.availableWorkflows = filterModels(values.public.modelChannel.availableWorkflows, collectChannelWorkflows(values.private.channels).map((item) => item.value));
    return normalizeSettings(values);
}

function getJsonError(value: string) {
    try {
        const parsed = JSON.parse(value);
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return "根节点必须是 JSON 对象";
        return "";
    } catch (error) {
        return error instanceof Error ? error.message : "JSON 格式不正确";
    }
}
