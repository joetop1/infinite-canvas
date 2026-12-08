"use client";

import type { ModelMetadata } from "@/lib/openrouter-catalog";
import { syncChannelContracts, translateAdminModelDescription } from "@/services/api/admin";

import { CheckCircleOutlined, DeleteOutlined, FormatPainterOutlined, LoadingOutlined, PlusOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import { json } from "@codemirror/lang-json";
import { App, Button, Card, Col, Drawer, Flex, Form, Input, InputNumber, Modal, Row, Segmented, Select, Space, Switch, Table, Tabs, Tag, Typography } from "antd";
import dynamic from "next/dynamic";
import { useEffect, useMemo, useRef, useState } from "react";
import { EditorView } from "@uiw/react-codemirror";

import { activePriceRow, billingRuleOptionsForModel, changeModelBillingRule, modelBillingRule, modelPricingError, normalizeModelCosts, priceUnit, usesPriceTiers } from "./pricing-rules";
import { OfficialPriceSync } from "./components/official-price-sync";
import { VideoPolicySettings } from "./components/video-policy-settings";
import { hasModelPriceResolution, priceResolutionKey, priceResolutionLabel, reviewedVideoPriceOptions } from "./official-price-sync";
import { resolveAnnouncements } from "@/lib/announcements";
import { AnnouncementSettingsFields } from "./components/announcement-settings-fields";
import { resolveHomepage } from "@/lib/homepage";
import { RechargeSettingsFields } from "./components/recharge-settings-fields";
import { normalizeRechargeSettings } from "@/services/api/recharge";
import { HomepageSettingsFields } from "./components/homepage-settings-fields";
import { ChannelModelSelectorModal } from "@/components/channel-model-selector-modal";
import { videoResolutionOptions } from "@/components/video-settings-panel";
import { geminiVideoOperation, geminiVideoResolutions } from "@/lib/gemini-omni-video";
import type { WorkflowChannelSettings } from "@/components/workflow/workflow-channel-pane";
import { useAutoDLWorkflowNames } from "@/hooks/use-autodl-workflow";
import { setAdminSettingsScope, useAdminSettingsScope, type AdminSettingsScope } from "@/hooks/use-admin-settings-scope";
import { isWorkflowProtocol, modelChannelApiKeyUrls, modelChannelDefaultBaseUrls, modelChannelProtocolOptions } from "@/lib/model-channel";
import { startTokenDanceOAuth } from "@/lib/tokendance-oauth";
import { fetchAdminSettings, fetchChannelModels, measureAdminStorageProvider, saveAdminSettings, testChannelModel, type AdminBillingRule, type AdminModelChannel, type AdminModelCost, type AdminSettings, type AdminStorageProvider } from "@/services/api/admin";
import { clearStorageConfigCache as clearMediaStorageConfigCache } from "@/services/file-storage";
import { clearStorageConfigCache as clearImageStorageConfigCache } from "@/services/image-storage";
import { useUserStore } from "@/stores/use-user-store";
import { filterChannelModelsByCapability, useConfigStore, type ModelCapabilities } from "@/stores/use-config-store";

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

type EditorMode = "visual" | "json";

export default function AdminSettingsPage() {
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const [form] = Form.useForm<AdminSettings>();
    const activeTab = useAdminSettingsScope();
    const [activeSections, setActiveSections] = useState<Record<AdminSettingsScope, string>>({ public: "models", private: "channels" });
    const settingsPageRef = useRef<HTMLElement>(null);
    const [editorMode, setEditorMode] = useState<Record<AdminSettingsScope, EditorMode>>({ public: "visual", private: "visual" });
    const [jsonText, setJsonText] = useState<Record<AdminSettingsScope, string>>({ public: "", private: "" });
    const [channels, setChannels] = useState<AdminModelChannel[]>([]);
    const [channelForm] = Form.useForm<AdminModelChannel>();
    const [editingChannelIndex, setEditingChannelIndex] = useState<number | null>(null);
    const [isChannelDrawerOpen, setIsChannelDrawerOpen] = useState(false);
    const [workflowChannelDraft, setWorkflowChannelDraft] = useState<AdminModelChannel>(emptyChannel);
    const [testChannelIndex, setTestChannelIndex] = useState<number | null>(null);
    const [testKeyword, setTestKeyword] = useState("");
    const [selectedTestModels, setSelectedTestModels] = useState<string[]>([]);
    const [testingModels, setTestingModels] = useState<string[]>([]);
    const [testResults, setTestResults] = useState<Record<string, { status: "success" | "error"; duration?: string; message: string }>>({});
    const [isModelSelectorOpen, setIsModelSelectorOpen] = useState(false);
    const [isLoading, setIsLoading] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const [measuringProviderIndex, setMeasuringProviderIndex] = useState<number | null>(null);
    const [modelCosts, setModelCosts] = useState<AdminModelCost[]>([]);
    const [knownModels, setKnownModels] = useState<string[]>([]);
    const publicModels = Form.useWatch(["public", "modelChannel", "availableModels"], { form, preserve: true }) || [];
    const publishedChannels = useConfigStore((state) => state.publicSettings?.modelChannel.channels);
    const reviewedPriceOptions = useMemo(() => reviewedVideoPriceOptions(channels, publishedChannels), [channels, publishedChannels]);
    const reviewedImagePriceOptions = useMemo(() => reviewedVideoPriceOptions(channels, publishedChannels, "image"), [channels, publishedChannels]);
    const publicVideoModels = useMemo(() => new Set([
        ...filterChannelModelsByCapability(channels, "video", publicModels),
        ...publicModels.filter((model) => reviewedPriceOptions.has(model)),
    ]), [channels, publicModels, reviewedPriceOptions]);
    const priceOptionsForModel = (model: string) => {
        const reviewed = (modelBillingRule(modelCosts, model) === "per_image" ? reviewedImagePriceOptions : reviewedPriceOptions).get(model);
        return reviewed?.length ? reviewed : modelBillingRule(modelCosts, model) === "per_image" ? ["1k", "2k", "4k"].map((value) => ({ value, label: value.toUpperCase() })) : fallbackPriceResolutionOptions(model);
    };
    const hasVideoPolicy = (model: string) => channels.some((channel) => channel.enabled && channel.videoPolicies?.[model]);
    const motionTransferPolicy = (model: string) => channels.find((channel) => channel.enabled && channel.videoPolicies?.[model]?.mode === "motion_transfer")?.videoPolicies?.[model];
    const isActivePriceRow = (model: string, resolution?: string) => activePriceRow(modelCosts, model, resolution, Boolean(motionTransferPolicy(model)));
    const tiersForModel = (model: string) => !motionTransferPolicy(model) && usesPriceTiers(modelBillingRule(modelCosts, model), publicVideoModels.has(model));
    const updateBillingRule = (model: string, rule: AdminBillingRule | "") => {
        const next = changeModelBillingRule(form.getFieldValue(["public", "modelChannel", "modelCosts"]) || [], model, rule, Boolean(motionTransferPolicy(model)));
        form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
        setModelCosts(next);
    };
    const updateBillingMultiplier = (model: string, multiplier: number | null) => {
        const current = form.getFieldValue(["public", "modelChannel", "modelCosts"]) as AdminModelCost[];
        const next = current.map((rate) => rate.model === model ? { ...rate, billingMultiplier: multiplier ?? undefined } : rate);
        form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
        setModelCosts(next);
    };
    const orderedPublicModels = useMemo(() => uniqueModels([
        ...publicVideoModels,
        ...(["audio", "image", "text"] as const).flatMap((capability) => filterChannelModelsByCapability(channels, capability, publicModels)),
        ...publicModels,
    ]), [channels, publicModels, publicVideoModels]);
    const publicWorkflows = Form.useWatch(["public", "modelChannel", "availableWorkflows"], { form, preserve: true }) || [];
    const storageProviders = Form.useWatch(["private", "storage", "providers"], { form, preserve: true }) || [];
    const channelProtocol = Form.useWatch("protocol", channelForm);
    const channelBaseUrl = Form.useWatch("baseUrl", channelForm);
    const modelLabel = useAutoDLWorkflowNames([...channels, { protocol: channelProtocol, baseUrl: channelBaseUrl }]);
    const publicModelLabel = (model: string) => modelLabel(model, channels.find((channel) => channel.protocol === "autodl" && channel.models.includes(model)));
    const channelApiKeyUrl = channelProtocol ? modelChannelApiKeyUrls[channelProtocol] : undefined;
    const channelModels = useMemo(() => collectChannelModels(channels), [channels]);
    const channelWorkflows = useMemo(() => collectChannelWorkflows(channels), [channels]);
    const channelTableData = useMemo(() => channels.map((channel, index) => ({ ...channel, _index: index, _rowKey: `${index}-${channel.name}-${channel.baseUrl}` })), [channels]);
    const activeMode = editorMode[activeTab];
    const activeSection = activeSections[activeTab];
    const activeJsonText = jsonText[activeTab];
    const jsonError = activeMode === "json" ? getJsonError(activeJsonText) : "";

    const loadSettings = async () => {
        if (!token) return;
        void useConfigStore.getState().loadPublicSettings().catch(() => undefined);
        setIsLoading(true);
        try {
            const data = normalizeSettings(await fetchAdminSettings(token));
            form.setFieldsValue(data);
            setChannels(data.private.channels);
            setModelCosts(data.public.modelChannel.modelCosts);
            setKnownModels(collectKnownModels(data));
            setJsonText({
                public: JSON.stringify(data.public, null, 2),
                private: JSON.stringify(data.private, null, 2),
            });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取设置失败");
        } finally {
            setIsLoading(false);
        }
    };

    useEffect(() => {
        void loadSettings();
    }, [token]);

    useEffect(() => {
        if (!token) return;
        const url = new URL(window.location.href);
        const flow = url.searchParams.get("tokendance_oauth");
        const storageKey = flow ? `tokendance:oauth-result:${flow}` : "";
        const raw = storageKey ? sessionStorage.getItem(storageKey) : null;
        if (!raw) return;

        try {
            const result = JSON.parse(raw) as {
                key?: string;
                draft?: Partial<AdminModelChannel>;
                editingChannelIndex?: number | null;
            };
            if (!result.key || !result.draft) throw new Error("TokenDance 授权结果不完整");

            const channel = normalizeChannel({ ...result.draft, apiKey: result.key });
            setAdminSettingsScope("private");
            setActiveSections((current) => ({ ...current, private: "channels" }));
            setEditingChannelIndex(typeof result.editingChannelIndex === "number" ? result.editingChannelIndex : null);
            channelForm.setFieldsValue(channel);
            setWorkflowChannelDraft(channel);
            setIsChannelDrawerOpen(true);
            rememberModels(channel.models);
            message.success("TokenDance 登录成功，API Key 已填入");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "TokenDance 授权结果读取失败");
        } finally {
            sessionStorage.removeItem(storageKey);
            const currentUrl = new URL(window.location.href);
            currentUrl.searchParams.delete("tokendance_oauth");
            window.history.replaceState(window.history.state, "", currentUrl);
        }
    }, [channelForm, message, token]);

    useEffect(() => {
        settingsPageRef.current?.scrollIntoView({ block: "start" });
    }, [activeTab]);

    const changeSection = (section: string) => {
        setActiveSections((current) => ({ ...current, [activeTab]: section }));
        settingsPageRef.current?.scrollIntoView({ block: "start" });
    };

    const saveSettings = async () => {
        if (!token) return;
        const values = await collectSettings(form, editorMode, jsonText, message);
        if (!values) {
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
            setModelCosts(merged.public.modelChannel.modelCosts);
            rememberKnownModels(merged);
            setJsonText({
                public: JSON.stringify(merged.public, null, 2),
                private: JSON.stringify(merged.private, null, 2),
            });
            await useConfigStore.getState().loadPublicSettings().catch(() => undefined);
            message.success("已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setIsSaving(false);
        }
    };

    const toggleMode = (tab: AdminSettingsScope, nextMode: EditorMode) => {
        if (nextMode === "json") {
            setJsonText((current) => ({
                ...current,
                [tab]: JSON.stringify(tab === "public" ? normalizePublicSetting(form.getFieldValue(["public"]) as Partial<AdminSettings["public"]>) : normalizePrivateSetting(form.getFieldValue(["private"]) as Partial<AdminSettings["private"]>), null, 2),
            }));
            setEditorMode((current) => ({ ...current, [tab]: nextMode }));
            return;
        }
        const parsed = parseTabJson(tab, jsonText[tab]);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        form.setFieldsValue({ [tab]: parsed } as Partial<AdminSettings>);
        if (tab === "private") setChannels((parsed as AdminSettings["private"]).channels);
        if (tab === "public") setModelCosts((parsed as AdminSettings["public"]).modelChannel.modelCosts);
        rememberKnownModels({ ...normalizeSettings(form.getFieldsValue(true) as AdminSettings), [tab]: parsed });
        setEditorMode((current) => ({ ...current, [tab]: nextMode }));
    };

    const formatJson = (tab: AdminSettingsScope) => {
        const parsed = parseTabJson(tab, jsonText[tab]);
        if (!parsed) {
            message.error("JSON 格式不正确");
            return;
        }
        if (tab === "public") setModelCosts((parsed as AdminSettings["public"]).modelChannel.modelCosts);
        setJsonText((current) => ({
            ...current,
            [tab]: JSON.stringify(parsed, null, 2),
        }));
    };

    const openChannelDrawer = (index: number | null) => {
        setEditingChannelIndex(index);
        setIsChannelDrawerOpen(true);
        const channel = index === null ? emptyChannel : normalizeChannel(channels[index]);
        channelForm.setFieldsValue(channel);
        setWorkflowChannelDraft(channel);
        rememberModels(channel.models);
    };

    const closeChannelDrawer = () => {
        setIsChannelDrawerOpen(false);
        setEditingChannelIndex(null);
        channelForm.resetFields();
    };

    const loginTokenDance = () => {
        void startTokenDanceOAuth({
            target: "admin",
            draft: channelForm.getFieldsValue(true) as unknown as Record<string, unknown>,
            editingChannelIndex,
        }).catch((error) => message.error(error instanceof Error ? error.message : "TokenDance 登录失败"));
    };

    const saveChannel = async () => {
        const values = await channelForm.validateFields();
        const channel = normalizeChannel(isWorkflowProtocol(values.protocol) ? { ...workflowChannelDraft, ...channelForm.getFieldsValue(true), ...values } : { ...values, modelCapabilities: channelForm.getFieldValue("modelCapabilities"), parameterTranslation: channelForm.getFieldValue("parameterTranslation"), modelMetadata: channelForm.getFieldValue("modelMetadata"), videoPolicies: channelForm.getFieldValue("videoPolicies") });
        if (channel.protocol === "runninghub" && (!channel.baseUrl.trim() || (!channel.apiKey.trim() && editingChannelIndex === null))) {
            message.error("请填写 RunningHub Base URL 和积分 API Key");
            return;
        }
        rememberModels(channel.models);
        const nextChannels = [...channels];
        if (editingChannelIndex === null) nextChannels.push(channel);
        else nextChannels[editingChannelIndex] = channel;
        await persistChannels(nextChannels);
        closeChannelDrawer();
    };

    const fetchChannelModelList = async (query: string) => {
        if (!token) return;
        const channel = channelForm.getFieldsValue();
        if (!channel?.baseUrl) {
            message.warning("请先填写接口地址");
            return;
        }
        if (editingChannelIndex === null && !channel?.apiKey) {
            message.warning("请先填写 API Key");
            return;
        }
        return fetchChannelModels(token, { index: editingChannelIndex ?? undefined, channel: normalizeChannel(channel), query });
    };

    const openChannelModelSelector = () => setIsModelSelectorOpen(true);

    const closeChannelModelSelector = () => setIsModelSelectorOpen(false);

    const confirmChannelModelSelector = (models: string[], modelCapabilities: ModelCapabilities, parameterTranslation: string, modelMetadata: ModelMetadata) => {
        channelForm.setFieldsValue({ models, modelCapabilities, parameterTranslation, modelMetadata });
        rememberModels(models);
        closeChannelModelSelector();
    };

    function rememberModels(models: string[]) {
        setKnownModels((current) => uniqueModels([...current, ...models]));
    }

    function rememberKnownModels(settings: AdminSettings) {
        rememberModels(collectKnownModels(settings));
    }

    const openTestDialog = (index: number) => {
        const channel = normalizeChannel(channels[index]);
        if (!channel.baseUrl || channel.models.length === 0) {
            message.warning("请先填写接口地址和至少一个模型");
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
        if (testChannelIndex === null) return;
        if (!token) return;
        const channel = normalizeChannel(channels[testChannelIndex]);
        setTestingModels((current) => [...current, model]);
        try {
            const startedAt = performance.now();
            const result = await testChannelModel(token, { index: testChannelIndex, channel, model });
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

    async function persistChannels(nextChannels: AdminModelChannel[]) {
        if (!token) throw new Error("请先登录");
        const values = normalizeSettings(form.getFieldsValue(true) as AdminSettings);
        const nextChannelModels = collectChannelModels(nextChannels);
        const nextChannelWorkflows = collectChannelWorkflows(nextChannels);
        const nextSettings = normalizeSettings({
            ...values,
            public: { ...values.public, modelChannel: { ...values.public.modelChannel, availableModels: filterModels(values.public.modelChannel.availableModels, nextChannelModels), availableWorkflows: filterModels(values.public.modelChannel.availableWorkflows, nextChannelWorkflows.map((item) => item.value)) } },
            private: { ...values.private, channels: nextChannels },
        });
        const saved = normalizeSettings(await saveAdminSettings(token, nextSettings));
        clearImageStorageConfigCache();
        clearMediaStorageConfigCache();
        const merged = mergeChannelApiKeys(nextChannels, saved);
        setChannels(merged.private.channels);
        setModelCosts(merged.public.modelChannel.modelCosts);
        rememberKnownModels(merged);
        form.setFieldsValue(merged);
        setJsonText({
            public: JSON.stringify(merged.public, null, 2),
            private: JSON.stringify(merged.private, null, 2),
        });
        await useConfigStore.getState().loadPublicSettings().catch(() => undefined);
        message.success("已保存");
    }

    async function measureStorageProviderAt(index: number) {
        if (!token) return;
        const provider = normalizeStorageProvider(form.getFieldValue(["private", "storage", "providers", index]));
        setMeasuringProviderIndex(index);
        try {
            const result = await measureAdminStorageProvider(token, { index, provider });
            const next = normalizeSettings(await fetchAdminSettings(token));
            form.setFieldsValue(next);
            setJsonText({ public: JSON.stringify(next.public, null, 2), private: JSON.stringify(next.private, null, 2) });
            message.success(`容量统计完成：${formatStorageBytes(result.bytes)}${result.overLimit ? "，已达到上限并禁用" : ""}`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "容量统计失败");
        } finally {
            setMeasuringProviderIndex(null);
        }
    }

    return (
        <main ref={settingsPageRef} className="p-3 md:p-6">
            <Flex vertical gap={12}>
                <Card
                    size="small"
                    variant="borderless"
                    className="sticky top-0 z-10"
                    styles={{ body: { paddingBlock: 8 } }}
                >
                    <Flex vertical gap={8}>
                        <Flex justify="space-between" align="center" gap={8} wrap>
                            <Typography.Title level={5} style={{ margin: 0 }}>
                                {activeTab === "public" ? "公开配置" : "私有配置"}
                            </Typography.Title>
                            <Flex align="center" gap={8} wrap>
                                <Segmented<EditorMode>
                                    size="small"
                                    aria-label="编辑方式"
                                    value={activeMode}
                                    onChange={(value) => {
                                        toggleMode(activeTab, value);
                                        settingsPageRef.current?.scrollIntoView({ block: "start" });
                                    }}
                                    options={[
                                        { label: "可视化编辑", value: "visual" },
                                        { label: "手动编辑 JSON", value: "json" },
                                    ]}
                                />
                                <Button icon={<ReloadOutlined />} loading={isLoading} onClick={() => void loadSettings()}>
                                    刷新
                                </Button>
                                <Button type="primary" icon={<SaveOutlined />} loading={isSaving} onClick={() => void saveSettings()}>
                                    保存设置
                                </Button>
                            </Flex>
                        </Flex>
                        {activeMode === "json" && (
                            <Flex align="center" gap={8} wrap>
                                {jsonError ? (
                                    <Tag color="error">{jsonError}</Tag>
                                ) : (
                                    <Tag color="success" icon={<CheckCircleOutlined />}>JSON 格式正确</Tag>
                                )}
                                <Button size="small" icon={<FormatPainterOutlined />} onClick={() => formatJson(activeTab)}>
                                    格式化
                                </Button>
                            </Flex>
                        )}
                    </Flex>
                </Card>

                <Card variant="borderless">
                    {activeMode === "visual" ? (
                        <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                            <Tabs
                                key={activeTab}
                                activeKey={activeSection}
                                onChange={changeSection}
                                items={activeTab === "public" ? [
                                    {
                                        key: "models", label: "模型与工作流", forceRender: true,
                                        children: (
                                            <Row gutter={16}>
                                                <Col span={24}>
                                                    <Form.Item name={["public", "modelChannel", "availableModels"]} label="系统可用模型(请先在私有配置里配置渠道)" extra="可选项来自已启用渠道中选择的模型，最终开放哪些模型由这里勾选决定">
                                                        <Select mode="multiple" showSearch={{ optionFilterProp: ["label", "value"] }} placeholder="请选择系统可用模型" options={channelModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                                    </Form.Item>
                                                    <Form.Item name={["public", "modelChannel", "availableWorkflows"]} label="系统可用工作流" extra="先在私有渠道启用工作流，再在这里勾选对用户开放的工作流">
                                                        <Select mode="multiple" showSearch={{ optionFilterProp: ["label", "value"] }} placeholder="请选择系统可用工作流" options={channelWorkflows} />
                                                    </Form.Item>
                                                </Col>
                                                <Col xs={24} md={6}>
                                                    <Form.Item name={["public", "modelChannel", "defaultModel"]} label="默认模型">
                                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                                    </Form.Item>
                                                </Col>
                                                <Col xs={24} md={6}>
                                                    <Form.Item name={["public", "modelChannel", "defaultImageModel"]} label="默认图片模型">
                                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                                    </Form.Item>
                                                </Col>
                                                <Col xs={24} md={6}>
                                                    <Form.Item name={["public", "modelChannel", "defaultVideoModel"]} label="默认视频模型">
                                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                                    </Form.Item>
                                                </Col>
                                                <Col xs={24} md={6}>
                                                    <Form.Item name={["public", "modelChannel", "defaultTextModel"]} label="默认文本模型">
                                                        <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={publicModels.map((item) => ({ label: publicModelLabel(item), value: item }))} />
                                                    </Form.Item>
                                                </Col>
                                            </Row>
                                        ),
                                    },
                                    {
                                        key: "pricing", label: "算力点定价", forceRender: true,
                                        children: (
                                            <div>
                                                <Typography.Title level={5}>模型／工作流算力点</Typography.Title>
                                                <VideoPolicySettings privateJsonMode={editorMode.private === "json"} onApply={(next) => {
                                                    form.setFieldValue(["private", "channels"], next);
                                                    setChannels(next);
                                                }} />
                                                <OfficialPriceSync onApply={(next, multiplier) => {
                                                    setModelCosts(next);
                                                    setJsonText(previous => {
                                                        try { return { ...previous, private: JSON.stringify({ ...JSON.parse(previous.private), pricingMultiplier: multiplier }, null, 2) }; }
                                                        catch { return previous; }
                                                    });
                                                }} />
                                                <Table
                                                    rowKey="key"
                                                    scroll={{ x: 1100 }}
                                                    pagination={false}
                                                    size="small"
                                                    dataSource={[
                                                        ...orderedPublicModels.map((model) => {
                                                            const tiers = tiersForModel(model);
                                                            const retainedTiers = modelCosts.filter((cost) => cost.model === model && cost.resolution);
                                                            return {
                                                                key: model,
                                                                model,
                                                                resolution: "",
                                                                label: publicModelLabel(model),
                                                                credits: modelCostCredits(modelCosts, model),
                                                                inputImageCredits: modelCostSetting(modelCosts, model)?.inputImageCredits,
                                                                ...modelBillingSetting(modelCosts, model),
                                                                kind: "model",
                                                                children: tiers || retainedTiers.length ? [
                                                                    ...retainedTiers.map((cost, index) => ({ key: `${model}:${cost.resolution}:${index}`, model, label: "", resolution: cost.resolution || "", credits: cost.credits, inputImageCredits: cost.inputImageCredits, ...modelBillingSetting(modelCosts, model, cost.resolution), kind: "resolution" })),
                                                                    ...(tiers ? [{ key: `${model}:add`, model, label: "", resolution: "", credits: 0, inputImageCredits: undefined, ...modelBillingSetting(modelCosts, model), kind: "add" }] : []),
                                                                ] : undefined,
                                                            };
                                                        }),
                                                        ...channels.flatMap((channel) => isWorkflowProtocol(channel.protocol) ? (channel.workflows || []).filter((entry) => entry.enabled && publicWorkflows.includes(`workflow:system:${channel.id}:${entry.kind}:${entry.workflowId}`)).map((entry) => {
                                                            const model = `workflow:system:${channel.id}:${entry.kind}:${entry.workflowId}`;
                                                            return { key: model, model, resolution: "", label: `${channel.name} · ${entry.title || entry.workflowId}（工作流）`, credits: modelCostCredits(modelCosts, model), inputImageCredits: undefined, ...modelBillingSetting(modelCosts, model), kind: "workflow" };
                                                        }) : []),
                                                    ]}
                                                    columns={[
                                                        {
                                                            title: "模型 / 工作流",
                                                            dataIndex: "model",
                                                            render: (_, item) => item.kind === "resolution" ? (
                                                                <div className="flex items-center gap-2">
                                                                    <span>└─</span>
                                                                    <Select
                                                                        className="!w-32"
                                                                        placeholder="选择分辨率"
                                                                        disabled={!tiersForModel(item.model)}
                                                                        value={priceResolutionKey(item.resolution) || undefined}
                                                                        options={priceOptionsForModel(item.model).map((option) => ({ ...option, disabled: option.value !== priceResolutionKey(item.resolution) && hasModelPriceResolution(modelCosts, item.model, option.value) }))}
                                                                        labelRender={({ label, value }) => label ?? priceResolutionLabel(String(value))}
                                                                        onChange={(resolution) => setModelCost(form, setModelCosts, item.model, item.credits, resolution, item.resolution)}
                                                                    />
                                                                    {!tiersForModel(item.model) ? <span className="text-xs text-[var(--ant-color-text-secondary)]">此模板不使用，保留原值</span> : null}
                                                                    <Button danger type="text" icon={<DeleteOutlined />} onClick={() => removeModelCost(form, setModelCosts, item.model, item.resolution)} />
                                                                </div>
                                                            ) : item.kind === "add" ? (
                                                                <div className="flex items-center gap-2">
                                                                    <span>└─</span>
                                                                    <Button type="link" className="!px-0" icon={<PlusOutlined />} disabled={priceOptionsForModel(item.model).every((option) => hasModelPriceResolution(modelCosts, item.model, option.value))} onClick={() => addModelResolutionCost(form, setModelCosts, item.model, priceOptionsForModel(item.model))}>
                                                                        添加分辨率
                                                                    </Button>
                                                                </div>
                                                            ) : (
                                                                <span title={item.label}>{item.label}</span>
                                                            ),
                                                        },
                                                        {
                                                            title: (
                                                                <span className="grid leading-tight">
                                                                    <span>计费单价</span>
                                                                    <span className="text-xs font-normal text-[var(--ant-color-text-secondary)]">按所选模板计费；实际账单模式仅作预扣估算</span>
                                                                </span>
                                                            ),
                                                            dataIndex: "credits",
                                                            width: 220,
                                                            render: (_, item) => (
                                                                item.kind === "add" ? null : (
                                                                    <div><Space.Compact className="!w-full">
                                                                        <InputNumber disabled={!isActivePriceRow(item.model, item.resolution)} min={0} step={0.01} precision={2} className="!w-full" value={item.credits} onChange={(value) => setModelCost(form, setModelCosts, item.model, Number(value) || 0, item.resolution || "", item.resolution || "")} />
                                                                        <span className="flex h-8 items-center rounded-r-md border border-l-0 border-stone-200 bg-stone-50 px-3 text-sm text-stone-500 dark:border-stone-700 dark:bg-stone-900 dark:text-stone-300">
                                                                            {priceUnit(item.billingRule, publicVideoModels.has(item.model), item.billingMode === "fal_actual")}
                                                                        </span>
                                                                    </Space.Compact>{!isActivePriceRow(item.model, item.resolution) ? <div className="mt-1 text-xs text-[var(--ant-color-text-secondary)]">{item.kind === "model" ? "此模板按分辨率计费，默认价不参与计费，原值保留。" : "此模板不使用该价格行，原值保留。"}</div> : null}{item.billingMode === "fal_actual" ? <div className="mt-1 text-xs text-[var(--ant-color-text-secondary)]">{item.billingRule === "fal_actual_source_video" ? "按核验后的源视频时长预扣" : motionTransferPolicy(item.model) ? motionTransferPolicy(item.model)?.prechargeBasis === "estimated_output_duration" ? "按预计成片时长预扣" : "按核验后的驱动视频时长预扣" : hasVideoPolicy(item.model) ? "官方估算秒价，按视频规则计算预扣" : "预扣估算，可调整；不含精确输入 Token 用量"}</div> : null}</div>
                                                                )
                                                            ),
                                                        },
                                                        {
                                                            title: "计费方式",
                                                            width: 250,
                                                            render: (_, item) => item.kind === "add" ? null : <div className="space-y-2">
                                                                {item.kind === "model" ? <><Select<AdminBillingRule | ""> aria-label={`${item.model} 计费模板`} className="!w-full" value={item.billingRule || ""} options={billingRuleOptionsForModel(item.model, hasVideoPolicy(item.model))} onChange={(value) => updateBillingRule(item.model, value)} /><div className="text-xs text-[var(--ant-color-text-secondary)]">同模型所有档位共用模板。主动切换会清除不适用的附加费、倍率及 Token 设置，保留单价与原档位。</div></> : item.kind === "resolution" ? <span className="text-xs text-[var(--ant-color-text-secondary)]">沿用模型模板</span> : "沿用现有规则"}
                                                                {item.billingMode === "fal_actual" ? <><Tag color="processing">官方实际账单结算</Tag>{item.kind === "model" ? <label className="flex items-center gap-2 text-xs">独立倍率<InputNumber aria-label={`${item.model} 实际账单倍率`} min={0.0001} max={1000} precision={4} value={item.billingMultiplier} placeholder="必填" onChange={(value) => updateBillingMultiplier(item.model, value)} /></label> : <span className="text-xs"> × {item.billingMultiplier} 倍</span>}<div className="text-xs text-[var(--ant-color-text-secondary)]">{item.billingRule === "fal_actual_source_video" ? "以源视频时长计算预扣。最终按官方账单乘以独立倍率，多退少补。" : hasVideoPolicy(item.model) ? "按已配置的视频规则预扣，最终按完整官方账单乘以独立倍率结算。" : "仅用于有明确输出时长、分辨率的已审核 Fal 视频模型；秒价只作预扣估算，最终按完整官方账单多退少补，倍率单独保存。"}</div>{item.inputTokenCreditsPerMillion !== undefined ? <div className="text-xs text-[var(--ant-color-text-secondary)]">输入 Token 参考：{item.inputTokenCreditsPerMillion} 点 / 百万</div> : null}</> : null}
                                                            </div>,
                                                        },
                                                        {
                                                            title: "输入图片附加费（点 / 张）",
                                                            width: 200,
                                                            render: (_, item) => item.kind === "add" || !(item.billingRule === "per_second_plus_input_image" || (!item.billingRule && item.model === "xai/grok-imagine-video/v1.5/lite/image-to-video")) ? null : (
                                                                <InputNumber aria-label={`${item.model} ${item.resolution || "默认"} 输入图片单价`} min={0} step={0.01} precision={2} disabled={!isActivePriceRow(item.model, item.resolution)} placeholder={item.billingRule ? "必填，须大于0" : undefined} value={item.inputImageCredits} onChange={(value) => setModelCost(form, setModelCosts, item.model, item.credits, item.resolution || "", item.resolution || "", Number(value) || 0)} />
                                                            ),
                                                        },
                                                    ]}
                                                    expandable={{
                                                        showExpandColumn: false,
                                                        expandedRowKeys: publicModels.filter((model) => tiersForModel(model) || modelCosts.some((rate) => rate.model === model && rate.resolution)),
                                                        indentSize: 16,
                                                    }}
                                                />
                                            </div>
                                        ),
                                    },
                                    {
                                        key: "site", label: "首页与公告", forceRender: true,
                                        children: (
                                            <Flex vertical gap={12}>
                                                <AnnouncementSettingsFields />
                                                <HomepageSettingsFields />
                                            </Flex>
                                        ),
                                    },
                                    {
                                        key: "access", label: "访问权限", forceRender: true,
                                        children: (
                                            <Row gutter={16}>
                                                <Col span={24}>
                                                    <Form.Item name={["public", "modelChannel", "allowCustomChannel"]} label="是否允许用户自定义渠道" extra="开启后，前端可提供用户自定义 baseUrl 直连模式" valuePropName="checked">
                                                        <Switch />
                                                    </Form.Item>
                                                </Col>
                                                <Col span={24}>
                                                    <Form.Item name={["public", "modelChannel", "allowUserRemoteChannel"]} label="是否允许普通用户使用云端渠道" extra="关闭后，普通用户只能使用本地直连；管理员仍可使用云端渠道" valuePropName="checked">
                                                        <Switch />
                                                    </Form.Item>
                                                </Col>
                                                <Col span={24}>
                                                    <Form.Item name={["public", "auth", "allowRegister"]} label="是否允许用户注册" extra="关闭后隐藏注册入口，注册接口也会拒绝新用户创建" valuePropName="checked">
                                                        <Switch />
                                                    </Form.Item>
                                                </Col>
                                            </Row>
                                        ),
                                    },
                                    {
                                        key: "prompts", label: "系统提示词", forceRender: true,
                                        children: (
                                            <div>
                                                <Typography.Title level={5}>内置/系统提示词</Typography.Title>
                                                <Row gutter={16}>
                                                    <Col xs={24} md={12}>
                                                        <Form.Item name={["public", "modelChannel", "systemPrompts", "image"]} label="生图系统提示词">
                                                            <Input.TextArea rows={4} placeholder="会自动追加在生图提示词前，不在输入框中展示" />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={12}>
                                                        <Form.Item name={["public", "modelChannel", "systemPrompts", "video"]} label="视频系统提示词">
                                                            <Input.TextArea rows={4} placeholder="会自动追加在视频提示词前" />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={12}>
                                                        <Form.Item name={["public", "modelChannel", "systemPrompts", "text"]} label="文本/问答系统提示词">
                                                            <Input.TextArea rows={4} placeholder="用于画布问答、AI 文本等文本模型调用" />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={12}>
                                                        <Form.Item name={["public", "modelChannel", "systemPrompts", "workflow"]} label="工作流运行系统提示词">
                                                            <Input.TextArea rows={4} placeholder="用于工作流运行时补充统一创作要求" />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24}>
                                                        <Form.Item name={["public", "modelChannel", "systemPrompts", "workflowAgent"]} label="工作流创建 Agent 系统提示词">
                                                            <Input.TextArea rows={6} placeholder="控制 AI 创建工作流的输出规范和默认参数" />
                                                        </Form.Item>
                                                    </Col>
                                                </Row>
                                                <Form.Item name={["public", "modelChannel", "systemPrompt"]} hidden>
                                                    <Input />
                                                </Form.Item>
                                            </div>
                                        ),
                                    },
                                ] : [
                                    {
                                        key: "channels", label: "模型渠道", forceRender: true,
                                        children: (
                                            <Flex vertical gap={12}>
                                                <Button type="primary" className="self-start" icon={<PlusOutlined />} onClick={() => openChannelDrawer(null)}>
                                                    新增渠道
                                                </Button>
                                                <Table
                                                    rowKey="_rowKey"
                                                    pagination={false}
                                                    scroll={{ x: 900 }}
                                                    dataSource={channelTableData}
                                                    columns={[
                                                        { title: "名称", dataIndex: "name", render: (value) => value || "未命名渠道" },
                                                        { title: "协议", dataIndex: "protocol", width: 96, render: (value) => <Tag>{value || "openai"}</Tag> },
                                                        { title: "状态", dataIndex: "enabled", width: 120, render: (value, item) => isWorkflowProtocol(item.protocol) ? <Tag>{`启用 ${(item.workflows || []).filter((entry) => entry.enabled).length} / ${(item.workflows || []).length} 条`}</Tag> : <Tag color={value ? "success" : "default"}>{value ? "已启用" : "已停用"}</Tag> },
                                                        {
                                                            title: "模型",
                                                            dataIndex: "models",
                                                            render: (value: string[], item) => (
                                                                <Typography.Text ellipsis style={{ maxWidth: 360 }}>
                                                                    {isWorkflowProtocol(item.protocol) ? (item.workflows || []).map((entry) => entry.title || entry.workflowId).join("、") || "未配置工作流" : modelSummary(value || [])}
                                                                </Typography.Text>
                                                            ),
                                                        },
                                                        { title: "权重", dataIndex: "weight", width: 88 },
                                                        { title: "超时", dataIndex: "timeout", width: 96, render: (value) => `${value || 600}s` },
                                                        {
                                                            title: "操作",
                                                            key: "actions",
                                                            width: 220,
                                                            render: (_, item) => (
                                                                <Space size={4}>
                                                                    {!isWorkflowProtocol(item.protocol) ? <Button size="small" onClick={() => openTestDialog(item._index)}>测试</Button> : null}
                                                                    <Button size="small" onClick={() => openChannelDrawer(item._index)}>
                                                                        编辑
                                                                    </Button>
                                                                    <Button
                                                                        danger
                                                                        size="small"
                                                                        icon={<DeleteOutlined />}
                                                                        onClick={() => {
                                                                            const nextChannels = [...channels];
                                                                            nextChannels.splice(item._index, 1);
                                                                            void persistChannels(nextChannels);
                                                                        }}
                                                                    />
                                                                </Space>
                                                            ),
                                                        },
                                                    ]}
                                                />
                                            </Flex>
                                        ),
                                    },
                                    {
                                        key: "account", label: "登录集成", forceRender: true,
                                        children: (
                                            <Flex vertical gap={12}>
                                                <Card
                                                    size="small"
                                                    title={
                                                        <Space>
                                                            <img src="/icons/linuxdo.svg" alt="" width={18} height={18} />
                                                            Linux.do 登录
                                                        </Space>
                                                    }
                                                >
                                                    <Flex vertical gap={14}>
                                                        <Typography.Text type="secondary">
                                                            本项目接口回调地址是 /api/auth/linux-do/callback，请在 Linux.do 应用后台自行拼接站点前缀。
                                                            <Typography.Link href="https://connect.linux.do" target="_blank" rel="noreferrer">
                                                                点击此处管理你的 LinuxDO OAuth App
                                                            </Typography.Link>
                                                        </Typography.Text>
                                                        <Row gutter={16}>
                                                            <Col xs={24} md={6}>
                                                                <Form.Item name={["public", "auth", "linuxDo", "enabled"]} label="开启 Linux.do 登录" valuePropName="checked">
                                                                    <Switch />
                                                                </Form.Item>
                                                            </Col>
                                                            <Col xs={24} md={9}>
                                                                <Form.Item name={["private", "auth", "linuxDo", "clientId"]} label="Linux.do Client ID">
                                                                    <Input placeholder="输入 Linux.do OAuth App 的 ID" />
                                                                </Form.Item>
                                                            </Col>
                                                            <Col xs={24} md={9}>
                                                                <Form.Item name={["private", "auth", "linuxDo", "clientSecret"]} label="Linux.do Client Secret">
                                                                    <Input.Password placeholder="留空则沿用已保存的密钥" />
                                                                </Form.Item>
                                                            </Col>
                                                        </Row>
                                                    </Flex>
                                                </Card>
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
                                            </Flex>
                                        ),
                                    },
                                    {
                                        key: "recharge", label: "充值支付", forceRender: true,
                                        children: (
                                            <RechargeSettingsFields />
                                        ),
                                    },
                                    {
                                        key: "storage", label: "数据存储", forceRender: true,
                                        children: (
                                            <Card size="small" title="数据存储">
                                                <Row gutter={16}>
                                                    <Col xs={24} md={6}>
                                                        <Form.Item label="存储模式" extra="根据对象存储配置和启用状态自动识别。">
                                                            <Input disabled value="自动识别 (动态切换)" />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={6}>
                                                        <Form.Item name={["private", "storage", "allowUserProvider"]} label="允许用户配置 S3/WebDAV" valuePropName="checked">
                                                            <Switch />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={6}>
                                                        <Form.Item name={["private", "storage", "allowUserGlobalProvider"]} label="允许用户使用全局配置渠道" valuePropName="checked">
                                                            <Switch />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={6}>
                                                        <Form.Item name={["private", "storage", "autoSyncAllAssets"]} label="全部素材云端同步" extra="上传、导入及生成的图片、视频、音频自动同步到可用云存储；关闭保持原有行为" valuePropName="checked">
                                                            <Switch />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={8}>
                                                        <Form.Item name={["private", "storage", "capacityCheck", "enabled"]} label="定时统计容量" valuePropName="checked">
                                                            <Switch />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={8}>
                                                        <Form.Item name={["private", "storage", "capacityCheck", "cron"]} label="容量统计 Cron">
                                                            <Input placeholder="0 */6 * * *" />
                                                        </Form.Item>
                                                    </Col>
                                                    <Col xs={24} md={8}>
                                                        <Form.Item name={["private", "storage", "capacityLimitBytes"]} label="容量上限(字节)" extra="默认 9GB，达到上限后会自动禁用该配置。">
                                                            <InputNumber min={1} className="!w-full" />
                                                        </Form.Item>
                                                    </Col>
                                                </Row>
                                                <Form.List name={["private", "storage", "providers"]}>
                                                    {(fields, { add, remove }) => (
                                                        <Flex vertical gap={12}>
                                                            <Button icon={<PlusOutlined />} onClick={() => add(newAdminStorageProvider("s3", storageProviders))}>
                                                                新增 S3/R2 配置
                                                            </Button>
                                                            <Button icon={<PlusOutlined />} onClick={() => add(newAdminStorageProvider("webdav", storageProviders))}>
                                                                新增 WebDAV 配置
                                                            </Button>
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
                                                                    <Card
                                                                        key={field.key}
                                                                        size="small"
                                                                        title={isWebDAV ? "WebDAV" : "S3/R2"}
                                                                        extra={
                                                                            <Flex gap={8}>
                                                                                <Button size="small" loading={measuringProviderIndex === field.name} onClick={() => void measureStorageProviderAt(field.name)}>
                                                                                    统计容量
                                                                                </Button>
                                                                                <Button danger size="small" icon={<DeleteOutlined />} onClick={() => remove(field.name)} />
                                                                            </Flex>
                                                                        }
                                                                    >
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
                                                                                <Form.Item label="已用容量">
                                                                                    <Typography.Text>{formatStorageBytes(form.getFieldValue(["private", "storage", "providers", field.name, "capacityBytes"]) || 0)}</Typography.Text>
                                                                                </Form.Item>
                                                                            </Col>
                                                                            <Col xs={24} md={5}>
                                                                                <Form.Item name={[field.name, "capacityCheckedAt"]} label="统计时间">
                                                                                    <Input disabled />
                                                                                </Form.Item>
                                                                            </Col>
                                                                            <Col xs={24} md={3}>
                                                                                <Form.Item name={[field.name, "capacityExceeded"]} label="超限" valuePropName="checked">
                                                                                    <Switch disabled />
                                                                                </Form.Item>
                                                                            </Col>
                                                                        </Row>
                                                                    </Card>
                                                                );
                                                            })}
                                                        </Flex>
                                                    )}
                                                </Form.List>
                                            </Card>
                                        ),
                                    },
                                    {
                                        key: "operations", label: "任务与日志", forceRender: true,
                                        children: (
                                            <Flex vertical gap={12}>
                                                <Card size="small" title="提示词定时同步">
                                                    <Row gutter={16} align="middle">
                                                        <Col xs={24} md={8}>
                                                            <Form.Item name={["private", "promptSync", "enabled"]} label="开启定时同步" valuePropName="checked">
                                                                <Switch />
                                                            </Form.Item>
                                                        </Col>
                                                        <Col xs={24} md={16}>
                                                            <Form.Item name={["private", "promptSync", "cron"]} label="Cron 表达式" extra="默认每天 0 点同步内置 GitHub 远程提示词源">
                                                                <Input placeholder="0 0 * * *" />
                                                            </Form.Item>
                                                        </Col>
                                                    </Row>
                                                </Card>
                                                <Card size="small" title="AI 调用日志">
                                                    <Row gutter={16}>
                                                        <Col xs={24} md={6}>
                                                            <Form.Item name={["private", "aiLog", "localDirectReportEnabled"]} label="本地直连日志上报" valuePropName="checked" extra="关闭后本地直连不上报；云端渠道仍默认记录。">
                                                                <Switch />
                                                            </Form.Item>
                                                        </Col>
                                                        <Col xs={24} md={6}>
                                                            <Form.Item name={["private", "aiLog", "cleanup", "enabled"]} label="开启自动清理" valuePropName="checked" extra="日志按天写入本地文件，不保存到 SQLite。">
                                                                <Switch />
                                                            </Form.Item>
                                                        </Col>
                                                        <Col xs={24} md={6}>
                                                            <Form.Item name={["private", "aiLog", "cleanup", "retentionDays"]} label="保留天数" extra="默认保留 14 天，超过后定时删除对应日期日志文件。">
                                                                <InputNumber min={1} precision={0} className="!w-full" />
                                                            </Form.Item>
                                                        </Col>
                                                        <Col xs={24} md={6}>
                                                            <Form.Item name={["private", "aiLog", "cleanup", "cron"]} label="清理 Cron">
                                                                <Input placeholder="0 3 * * *" />
                                                            </Form.Item>
                                                        </Col>
                                                    </Row>
                                                </Card>
                                            </Flex>
                                        ),
                                    },
                                ]}
                            />
                        </Form>
                    ) : (
                        <div style={{ overflow: "hidden", border: "1px solid var(--ant-color-border)", borderRadius: 6 }}>
                            <CodeMirror
                                key={activeTab}
                                value={activeJsonText}
                                height="520px"
                                extensions={[json(), jsonEditorTheme]}
                                basicSetup={{ foldGutter: true, lineNumbers: true, highlightActiveLine: true, highlightActiveLineGutter: true }}
                                theme="none"
                                onChange={(value) => setJsonText((current) => ({ ...current, [activeTab]: value }))}
                                style={{ fontSize: 13 }}
                            />
                        </div>
                    )}
                </Card>
                <Drawer
                    title={editingChannelIndex === null ? "新增渠道" : "编辑渠道"}
                    open={isChannelDrawerOpen}
                    size={isWorkflowProtocol(channelProtocol) ? "75vw" : 560}
                    onClose={closeChannelDrawer}
                    extra={
                        <Space>
                            <Button onClick={closeChannelDrawer}>取消</Button>
                            <Button type="primary" disabled={isLoading} onClick={() => void saveChannel()}>
                                保存
                            </Button>
                        </Space>
                    }
                    destroyOnHidden
                >
                    <Form form={channelForm} layout="vertical" requiredMark={false} initialValues={emptyChannel}>
                        <Row gutter={16}>
                            <Col span={12}>
                                <Form.Item name="name" label="渠道名称" rules={[{ required: true, message: "请输入渠道名称" }]}>
                                    <Input />
                                </Form.Item>
                            </Col>
                            <Col span={12}>
                                <Form.Item name="protocol" label="协议">
                                    <Select
                                        options={modelChannelProtocolOptions}
                                        onChange={(protocol: AdminModelChannel["protocol"]) => {
                                            channelForm.setFieldValue("baseUrl", modelChannelDefaultBaseUrls[protocol]);
                                            setWorkflowChannelDraft((current) => ({ ...current, protocol, baseUrl: modelChannelDefaultBaseUrls[protocol] }));
                                        }}
                                    />
                                </Form.Item>
                            </Col>
                            {!isWorkflowProtocol(channelProtocol) ? <>
                            <Col span={12}>
                                <Form.Item name="weight" label="权重">
                                    <InputNumber min={1} step={1} className="!w-full" />
                                </Form.Item>
                            </Col>
                            <Col span={12}>
                                <Form.Item name="timeout" label="请求超时（秒）" extra="用于后台代理请求、模型列表读取和渠道测试">
                                    <InputNumber min={1} step={30} className="!w-full" />
                                </Form.Item>
                            </Col>
                            <Col span={12}>
                                <Form.Item name="enabled" label="启用" valuePropName="checked">
                                    <Switch />
                                </Form.Item>
                                {["fal", "replicate", "ark", "openai"].includes(channelProtocol) ? <Form.Item name="strictContracts" label="统一模型适配" valuePropName="checked" extra="先同步模型规范；适用于 Fal、Replicate 和原生 Seedance。启用后，待适配模型会在生成前拦截。"><Switch /></Form.Item> : null}
                            </Col>
                            <Col span={24}>
                                <Form.Item
                                    name="baseUrl"
                                    label={
                                        <span className="relative inline-flex items-center">
                                            接口地址
                                            {channelProtocol === "tokendance" || channelApiKeyUrl ? (
                                                <span className="absolute left-full top-1/2 ml-2 -translate-y-1/2 whitespace-nowrap">
                                                    <Button
                                                        type="primary"
                                                        size="small"
                                                        href={channelProtocol === "tokendance" ? undefined : channelApiKeyUrl}
                                                        target={channelProtocol === "tokendance" ? undefined : "_blank"}
                                                        onClick={channelProtocol === "tokendance" ? () => void loginTokenDance() : undefined}
                                                    >
                                                        {channelProtocol === "tokendance" ? "登录" : "获取 API Key"}
                                                    </Button>
                                                </span>
                                            ) : null}
                                        </span>
                                    }
                                    rules={[{ required: true, message: "请输入接口地址" }]}
                                >
                                    <Input />
                                </Form.Item>
                            </Col>
                            <Col span={24}>
                                <Form.Item name="apiKey" label="API Key" rules={editingChannelIndex === null ? [{ required: true, message: "请输入 API Key" }] : []}>
                                    <Input.Password placeholder={editingChannelIndex === null ? "" : "留空则沿用已保存的 API Key"} />
                                </Form.Item>
                            </Col>
                            <Col span={24}>
                                <Form.Item label="渠道可用模型">
                                    <Space.Compact style={{ width: "100%" }}>
                                        <Form.Item name="models" noStyle>
                                            <Select mode="tags" showSearch={{ optionFilterProp: ["label", "value"] }} maxTagCount="responsive" tokenSeparators={[",", "\n"]} options={knownModels.filter((model) => channels.some((channel) => channel.protocol === channelProtocol && channel.models.includes(model))).map((model) => ({ label: modelLabel(model, { protocol: channelProtocol, baseUrl: channelBaseUrl }), value: model }))} />
                                        </Form.Item>
                                        <Button onClick={() => openChannelModelSelector()}>选择模型</Button>
                                    </Space.Compact>
                                </Form.Item>
                            </Col>
                            </> : <Col span={24} className="mb-3">
                                <WorkflowChannelPane
                                    key={`${editingChannelIndex ?? "new"}:${workflowChannelDraft.id}:${workflowChannelDraft.protocol}`}
                                    channel={workflowChannelDraft as WorkflowChannelSettings}
                                    workflows={workflowChannelDraft.workflows || []}
                                    token={token || ""}
                                    admin={{ index: editingChannelIndex ?? undefined, channel: workflowChannelDraft }}
                                    onChannelChange={(patch) => { channelForm.setFieldsValue(patch); setWorkflowChannelDraft((current) => ({ ...current, ...patch })); }}
                                    onBridgeDeleted={(bridgeId) => {
                                        const nextChannels = channels.map((channel) => channel.protocol === "comfyui" && channel.bridgeId === bridgeId ? { ...channel, bridgeId: "" } : channel);
                                        setChannels(nextChannels);
                                        form.setFieldValue(["private", "channels"], nextChannels);
                                        channelForm.setFieldValue("bridgeId", "");
                                        setWorkflowChannelDraft((current) => current.bridgeId === bridgeId ? { ...current, bridgeId: "" } : current);
                                    }}
                                    onWorkflowsChange={(workflows) => { channelForm.setFieldValue("workflows", workflows); setWorkflowChannelDraft((current) => ({ ...current, workflows })); }}
                                    onBeforeTest={async () => {
                                        const saved = editingChannelIndex === null ? undefined : channels[editingChannelIndex];
                                        if (!saved?.id) throw new Error("请先保存渠道后再测试");
                                        const draft = normalizeChannel({ ...workflowChannelDraft, ...channelForm.getFieldsValue(true) });
                                        if (JSON.stringify(draft) !== JSON.stringify(normalizeChannel(saved))) throw new Error("当前配置有未保存修改，请先保存后再测试");
                                        return saved.id;
                                    }}
                                />
                            </Col>}
                            <Col span={24}>
                                <Form.Item name="remark" label="备注">
                                    <Input.TextArea rows={3} />
                                </Form.Item>
                            </Col>
                        </Row>
                    </Form>
                </Drawer>
                {isModelSelectorOpen ? (
                    <ChannelModelSelectorModal
                        channel={channelForm.getFieldsValue(true)}
                        parameterTranslation={channelForm.getFieldValue("parameterTranslation") || ""}
                        supportsOnlineSearch
                        models={channelForm.getFieldValue("models") || []}
                        onCancel={closeChannelModelSelector}
                        onConfirm={confirmChannelModelSelector}
                        onFetchModels={fetchChannelModelList}
                        onTranslateDescription={token ? (model, original) => translateAdminModelDescription(token, { protocol: channelProtocol, model, original }) : undefined}
                        onSyncContracts={["fal", "replicate", "ark", "openai"].includes(channelProtocol) ? async (models) => {
                            if (!token) return;
                            return syncChannelContracts(token, { index: editingChannelIndex ?? undefined, channel: normalizeChannel({ ...channelForm.getFieldsValue(true), models }) });
                        } : undefined}
                        onModelsFetched={rememberModels}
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
            </Flex>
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

function modelCostCredits(items: AdminSettings["public"]["modelChannel"]["modelCosts"], model: string, resolution = "") {
    return modelCostSetting(items, model, resolution)?.credits || 0;
}

function modelCostSetting(items: AdminModelCost[], model: string, resolution = "") {
    const matches = items.filter((item) => item.model === model && (item.resolution || "") === resolution);
    return resolution ? matches[0] : matches.at(-1);
}

function modelBillingSetting(items: AdminModelCost[], model: string, resolution = ""): Pick<AdminModelCost, "billingRule" | "billingMode" | "billingMultiplier" | "inputTokenCreditsPerMillion"> {
    const rate = modelCostSetting(items, model, resolution) || items.find((item) => item.model === model && item.billingMode === "fal_actual");
    const rule = modelBillingRule(items, model);
    return { ...(rule ? { billingRule: rule } : {}), ...(rate?.billingMode === "fal_actual" ? { billingMode: rate.billingMode, billingMultiplier: rate.billingMultiplier, inputTokenCreditsPerMillion: rate.inputTokenCreditsPerMillion } : {}) };
}

function setModelCost(form: any, setModelCosts: (items: AdminModelCost[]) => void, model: string, credits: number, resolution = "", previousResolution = resolution, inputImageCredits?: number) {
    const current = (form.getFieldValue(["public", "modelChannel", "modelCosts"]) || []) as AdminSettings["public"]["modelChannel"]["modelCosts"];
    const next = current.filter((item) => item.model !== model || (item.resolution || "") !== previousResolution);
    next.push({ ...modelBillingSetting(current, model, previousResolution), ...modelCostSetting(current, model, previousResolution), model, resolution, credits: Math.max(0, credits), ...(inputImageCredits !== undefined ? { inputImageCredits: Math.max(0, inputImageCredits) } : {}) });
    form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
    setModelCosts(next);
}

function fallbackPriceResolutionOptions(model: string) {
    if (geminiVideoOperation(model) !== "upscale") return videoResolutionOptions;
    return geminiVideoResolutions("upscale").map((resolution) => ({
        value: resolution.replace(/p$/, ""),
        label: resolution === "4k" ? "4K" : resolution,
    }));
}

function addModelResolutionCost(form: any, setModelCosts: (items: AdminModelCost[]) => void, model: string, options: { value: string }[]) {
    const current = (form.getFieldValue(["public", "modelChannel", "modelCosts"]) || []) as AdminModelCost[];
    const resolution = options.find((option) => !hasModelPriceResolution(current, model, option.value))?.value;
    if (resolution) setModelCost(form, setModelCosts, model, 0, resolution);
}

function removeModelCost(form: any, setModelCosts: (items: AdminModelCost[]) => void, model: string, resolution: string) {
    const current = (form.getFieldValue(["public", "modelChannel", "modelCosts"]) || []) as AdminModelCost[];
    const next = current.filter((item) => item.model !== model || item.resolution !== resolution);
    form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
    setModelCosts(next);
}

function mergeChannelApiKeys(currentChannels: AdminModelChannel[], saved: AdminSettings): AdminSettings {
    const channels = saved.private.channels.map((item, index) => {
        const source = isWorkflowProtocol(item.protocol) ? currentChannels.find((channel) => channel.id === item.id && channel.protocol === item.protocol) : currentChannels[index];
        return { ...item, apiKey: source?.apiKey || item.apiKey, uploadApiKey: source?.uploadApiKey || item.uploadApiKey };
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

function collectKnownModels(settings: AdminSettings) {
    return uniqueModels([...(settings.public.modelChannel.availableModels || []), ...(settings.public.modelChannel.modelCosts || []).map((item) => item.model), ...settings.private.channels.flatMap((channel) => channel.models || [])]);
}

function uniqueModels(models: string[]) {
    return Array.from(new Set(models.filter(Boolean)));
}

function filterModels(models: string[], options: string[]) {
    const optionSet = new Set(options);
    return uniqueModels(models).filter((model) => optionSet.has(model));
}

function modelSummary(models: string[]) {
    if (!models.length) return "未配置模型";
    const preview = models.slice(0, 3).join(", ");
    return models.length > 3 ? `${models.length} 个模型：${preview}...` : preview;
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
function parseTabJson(tab: AdminSettingsScope, value: string): AdminSettings[AdminSettingsScope] | null;
function parseTabJson(tab: AdminSettingsScope, value: string): AdminSettings[AdminSettingsScope] | null {
    try {
        return tab === "public" ? normalizePublicSetting(JSON.parse(value) as Partial<AdminSettings["public"]>) : normalizePrivateSetting(JSON.parse(value) as Partial<AdminSettings["private"]>);
    } catch {
        return null;
    }
}

async function collectSettings(form: any, editorMode: Record<AdminSettingsScope, EditorMode>, jsonText: Record<AdminSettingsScope, string>, message: { error: (value: string) => void }) {
    const values = normalizeSettings(form.getFieldsValue(true) as AdminSettings);
    if (editorMode.public === "json") {
        const publicSetting = parseTabJson("public", jsonText.public);
        if (!publicSetting) {
            message.error("公开配置 JSON 格式不正确");
            return null;
        }
        values.public = publicSetting;
    }
    if (editorMode.private === "json") {
        const privateSetting = parseTabJson("private", jsonText.private);
        if (!privateSetting) {
            message.error("私有配置 JSON 格式不正确");
            return null;
        }
        values.private = privateSetting;
    }
    const motionTransfer = (model: string) => values.private.channels.some((channel) => channel.enabled && channel.videoPolicies?.[model]?.mode === "motion_transfer");
    const pricingError = modelPricingError(values.public.modelChannel.modelCosts, motionTransfer);
    if (pricingError) { message.error(pricingError); return null; }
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
        JSON.parse(value);
        return "";
    } catch (error) {
        return error instanceof Error ? error.message : "JSON 格式不正确";
    }
}
