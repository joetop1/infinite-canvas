"use client";

import { channelModelIdError } from "@/lib/model-channel";
import type { ModelMetadata, ChannelModelCatalog } from "@/lib/openrouter-catalog";

import { DownOutlined, ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { App, Button, Checkbox, Dropdown, Flex, Input, Modal, Segmented, Select, Space, Tabs, Typography } from "antd";
import dynamic from "next/dynamic";
import { useMemo, useState } from "react";
import { useAutoDLWorkflowNames } from "@/hooks/use-autodl-workflow";
import { modelMatchesCapability, type ModelCapabilities, type ModelCapability } from "@/stores/use-config-store";

type ModelSelectTabKey = "new" | "current";
const ChannelParameterTranslationEditor = dynamic(() => import("@/components/channel-parameter-translation-editor").then((module) => module.ChannelParameterTranslationEditor), { ssr: false });
const capabilityOptions: Array<{ label: string; value: ModelCapability }> = [
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "文本", value: "text" },
    { label: "音频", value: "audio" },
];

type ChannelModelSelectorModalProps = {
    channel?: { name?: string; protocol?: string; baseUrl?: string; modelCapabilities?: ModelCapabilities; modelMetadata?: ModelMetadata };
    parameterTranslation?: string;
    supportsOnlineSearch?: boolean;
    models: string[];
    sourceModels?: string[];
    onCancel: () => void;
    onConfirm: (models: string[], modelCapabilities: ModelCapabilities, parameterTranslation: string, modelMetadata: ModelMetadata) => void | Promise<void>;
    onFetchModels: (query: string) => Promise<string[] | ChannelModelCatalog | undefined>;
    onSyncContracts?: (models: string[]) => Promise<ChannelModelCatalog | undefined>;
    onModelsFetched?: (models: string[]) => void;
    onTranslateDescription?: (model: string, original: string) => Promise<{ original: string; description: string }>;
};

export function ChannelModelSelectorModal({ channel, supportsOnlineSearch = false, parameterTranslation, models, sourceModels = [], onCancel, onConfirm, onFetchModels, onModelsFetched, onSyncContracts, onTranslateDescription }: ChannelModelSelectorModalProps) {
    const { message } = App.useApp();
    const modelLabel = useAutoDLWorkflowNames(channel ? [channel] : []);
    const [source, setSource] = useState(() => uniqueModels(sourceModels));
    const [existing, setExisting] = useState(() => uniqueModels(models));
    const [selected, setSelected] = useState(() => uniqueModels(models));
    const [keyword, setKeyword] = useState("");
    const [capabilityFilter, setCapabilityFilter] = useState<ModelCapability>();
    const [newModel, setNewModel] = useState("");
    const [activeTab, setActiveTab] = useState<ModelSelectTabKey>("current");
    const [isClassifying, setIsClassifying] = useState(false);
    const [fetching, setFetching] = useState(false);
    const [saving, setSaving] = useState(false);
    const [syncing, setSyncing] = useState(false);
    const [translation, setTranslation] = useState<string>();
    const [isTranslationOpen, setIsTranslationOpen] = useState(false);
    const [modelCapabilities, setModelCapabilities] = useState<ModelCapabilities>(() => ({ ...channel?.modelCapabilities }));
    const [modelMetadata, setModelMetadata] = useState<ModelMetadata>(() => ({ ...channel?.modelMetadata }));
    const [descriptionDraft, setDescriptionDraft] = useState<{ model: string; original: string; description: string }>();
    const [translatingDescription, setTranslatingDescription] = useState(false);
    const remoteSearch = supportsOnlineSearch && (channel?.protocol === "fal" || channel?.protocol === "replicate");
    const groups = useMemo(() => buildModelGroups(source, existing), [source, existing]);
    const activeModels = useMemo(() => {
        const normalizedKeyword = keyword.trim().toLowerCase();
        return (isClassifying ? selected : groups[activeTab]).filter((model) =>
            `${model} ${modelLabel(model, channel)}`.toLowerCase().includes(normalizedKeyword) &&
            (isClassifying || !capabilityFilter || modelMatchesCapability(model, capabilityFilter, channel?.protocol, modelCapabilities)),
        );
    }, [activeTab, capabilityFilter, channel, groups, isClassifying, keyword, modelCapabilities, modelLabel, selected]);
    const activeSelectedCount = activeModels.filter((model) => selected.includes(model)).length;

    const fetchModels = async () => {
        if (remoteSearch && !keyword.trim()) {
            message.info("请输入模型名称或关键词，再搜索服务商的公开模型目录");
            return;
        }
        setIsClassifying(false);
        setActiveTab("new");
        setFetching(true);
        try {
            const fetched = await onFetchModels(keyword.trim());
            if (fetched === undefined) return;
            const fetchedModels = Array.isArray(fetched) ? fetched : fetched.models;
            if (!Array.isArray(fetched)) {
                setModelCapabilities((current) => ({ ...fetched.modelCapabilities, ...current }));
                setModelMetadata((current) => mergeCatalogMetadata(current, fetched.modelMetadata));
            }
            onModelsFetched?.(fetchedModels);
            if (!fetchedModels.length) {
                message.warning("上游未返回模型列表，请手动输入模型名称");
                return;
            }
            const current = uniqueModels(selected);
            setExisting(current);
            setSource(uniqueModels(fetchedModels));
            setSelected(current);
            setKeyword("");
            setCapabilityFilter(undefined);
            setNewModel("");
            setActiveTab("new");
            message.success(`搜索到 ${fetchedModels.length} 个模型，请勾选后确认`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取模型失败");
        } finally {
            setFetching(false);
        }
    };

    const addModel = () => {
        const model = newModel.trim();
        if (!model) return;
        setExisting((current) => uniqueModels([...current, model]));
        setSelected((current) => uniqueModels([...current, model]));
        setNewModel("");
        setKeyword("");
        setCapabilityFilter(undefined);
        setIsClassifying(false);
        setActiveTab("current");
    };

    const toggleModel = (model: string, checked: boolean) => {
        setSelected((current) => (checked ? uniqueModels([...current, model]) : current.filter((item) => item !== model)));
    };

    const selectActiveModels = () => setSelected((current) => uniqueModels([...current, ...activeModels]));
    const clearActiveModels = () => {
        const active = new Set(activeModels);
        setSelected((current) => current.filter((model) => !active.has(model)));
    };
    const syncContracts = async () => {
        if (!onSyncContracts || !selected.length) return;
        setSyncing(true);
        try {
            const catalog = await onSyncContracts(selected);
            if (!catalog) return;
            setModelMetadata((current) => mergeCatalogMetadata(current, catalog.modelMetadata));
            setModelCapabilities((current) => ({ ...current, ...catalog.modelCapabilities }));
            const ready = Object.values(catalog.modelMetadata).filter((item) => item.generation_contract?.status === "ready").length;
            message.info(`规范同步完成：${ready} 个已适配，${selected.length - ready} 个待适配`);
        } catch (error) { message.error(error instanceof Error ? error.message : "同步模型规范失败"); }
        finally { setSyncing(false); }
    };
    const confirm = async () => {
        setSaving(true);
        try {
            if (!(translation ?? parameterTranslation ?? "").trim()) {
                const invalid = selected.find((id) => channelModelIdError(channel?.protocol || "", id));
                if (invalid) throw new Error(`${invalid}：${channelModelIdError(channel?.protocol || "", invalid)}`);
            }
            await onConfirm(uniqueModels(selected), modelCapabilities, translation ?? parameterTranslation ?? "", Object.fromEntries(selected.filter((id) => modelMetadata[id]).map((id) => [id, modelMetadata[id]])));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存渠道配置失败");
        } finally {
            setSaving(false);
        }
    };
    const editDescription = (model: string) => {
        const item = modelMetadata[model];
        setDescriptionDraft({
            model,
            original: item?.description_original ?? item?.description ?? "",
            description: item?.description_original !== undefined ? item.description ?? "" : "",
        });
    };
    const translateDescription = async () => {
        if (!onTranslateDescription || !descriptionDraft) return;
        const { model, original } = descriptionDraft;
        setTranslatingDescription(true);
        try {
            const result = await onTranslateDescription(model, original);
            setDescriptionDraft({ model, ...result });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "翻译模型简介失败");
        } finally {
            setTranslatingDescription(false);
        }
    };
    const applyDescription = () => {
        if (!descriptionDraft?.description.trim()) return;
        const { model, original, description } = descriptionDraft;
        setModelMetadata((current) => ({
            ...current,
            [model]: { ...current[model], description_original: original.trim(), description: description.trim() },
        }));
        setDescriptionDraft(undefined);
        message.success("已应用到渠道表单，请保存渠道设置");
    };
    const descriptionButton = (model: string) => onTranslateDescription && selected.includes(model) ? (
        <Button size="small" type="link" onClick={() => editDescription(model)}>模型简介</Button>
    ) : null;

    return (
        <>
        <Modal
            title={
                <Flex align="baseline" gap={8} wrap>
                    选择渠道模型
                    <Typography.Text type="secondary">
                        已选择 {selected.length} / {uniqueModels([...source, ...existing]).length}
                    </Typography.Text>
                </Flex>
            }
            open
            width={960}
            onCancel={onCancel}
            footer={
                <Space>
                    <Button onClick={onCancel}>取消</Button>
                    <Button type="primary" loading={saving} disabled={syncing} onClick={() => void confirm()}>
                        确定
                    </Button>
                </Space>
            }
            destroyOnHidden
        >
            <Flex vertical gap={12}>
                <Flex gap={8} wrap>
                    <Space.Compact style={{ flex: "2 1 280px" }}>
                        <Input
                            aria-label="搜索模型"
                            placeholder="搜索模型名称或编号"
                            prefix={<SearchOutlined />}
                            allowClear
                            value={keyword}
                            onChange={(event) => setKeyword(event.target.value)}
                            onPressEnter={() => { if (remoteSearch) void fetchModels(); }}
                        />
                        <Button icon={remoteSearch ? undefined : <ReloadOutlined />} loading={fetching} onClick={() => void fetchModels()}>
                            {remoteSearch ? "在线搜索" : "拉取模型列表"}
                        </Button>
                    </Space.Compact>
                    <Space.Compact style={{ flex: "1 1 220px" }}>
                        <Input value={newModel} placeholder={channel?.protocol === "autodl" ? "输入工作流 ID" : "输入模型名称"} onChange={(event) => setNewModel(event.target.value)} onPressEnter={addModel} />
                        <Button onClick={addModel}>增加模型</Button>
                    </Space.Compact>
                </Flex>
                {isClassifying ? (
                    <Flex gap={8} align="center" wrap>
                        <Button size="small" type="link" onClick={() => setIsClassifying(false)}>返回模型列表</Button>
                        <Typography.Text strong>模型分类设置</Typography.Text>
                    </Flex>
                ) : (
                    <Tabs
                        activeKey={activeTab}
                        tabBarStyle={{ marginBottom: 0 }}
                        onChange={(key) => setActiveTab(key as ModelSelectTabKey)}
                        items={[
                            { key: "current", label: `已有模型 (${groups.current.length})` },
                            { key: "new", label: `新获取 (${groups.new.length})` },
                        ]}
                    />
                )}
                <Flex justify="space-between" align="center" gap={8} wrap>
                    <Flex align="center" gap={8} wrap>
                        {!isClassifying && <>
                            <Select<ModelCapability> aria-label="按类型筛选" size="small" className="min-w-24" placeholder="全部类型" allowClear value={capabilityFilter} options={capabilityOptions} onChange={setCapabilityFilter} />
                            <Dropdown autoFocus trigger={["click"]} menu={{ items: [
                                { key: "select", label: "全选当前列表", disabled: !activeModels.length || activeSelectedCount === activeModels.length, onClick: selectActiveModels },
                                { key: "clear", label: "取消当前列表", disabled: !activeSelectedCount, onClick: clearActiveModels },
                            ] }}>
                                <Button size="small" aria-haspopup="menu" icon={<DownOutlined />} iconPlacement="end">批量选择</Button>
                            </Dropdown>
                        </>}
                        <Typography.Text type="secondary">
                            {isClassifying ? `${activeModels.length} 个模型` : `当前列表已选 ${activeSelectedCount} / ${activeModels.length}`}
                        </Typography.Text>
                    </Flex>
                    <Flex gap={8} align="center" wrap>
                        {onSyncContracts && <Button size="small" loading={syncing} disabled={!selected.length} onClick={() => void syncContracts()}>同步所选模型规范</Button>}
                        <Dropdown autoFocus trigger={["click"]} placement="bottomRight" menu={{ items: [
                            { key: "classify", label: "模型分类设置", disabled: isClassifying || !selected.length, onClick: () => { setIsClassifying(true); setKeyword(""); } },
                            { key: "translation", label: "自定传参转译", disabled: parameterTranslation === undefined, onClick: () => setIsTranslationOpen(true) },
                        ] }}>
                            <Button size="small" aria-haspopup="menu" icon={<DownOutlined />} iconPlacement="end">更多操作</Button>
                        </Dropdown>
                    </Flex>
                </Flex>
                <div style={{ maxHeight: 420, overflowY: "auto", scrollbarGutter: "stable", borderTop: "1px solid var(--ant-color-border-secondary)", paddingTop: 12 }}>
                    {activeModels.length ? (
                        <div className={`grid grid-cols-1 gap-x-6 gap-y-2 ${isClassifying ? "pr-1" : "md:grid-cols-2"}`}>
                            {activeModels.map((model) => isClassifying ? (
                                <Flex key={model} justify="space-between" align="center" gap={8} wrap>
                                    <Typography.Text title={model} className="min-w-0 basis-full break-all sm:flex-1">
                                        {modelLabel(model, channel)}
                                    </Typography.Text>
                                    <Segmented
                                        size="small"
                                        options={capabilityOptions}
                                        value={capabilityOptions.find((option) => modelMatchesCapability(model, option.value, channel?.protocol, modelCapabilities))?.value ?? ""}
                                        onChange={(value) => setModelCapabilities((current) => ({ ...current, [model]: value as ModelCapability }))}
                                        className="max-w-full"
                                    />
                                    {descriptionButton(model)}
                                </Flex>
                            ) : (
                                <Flex key={model} align="start" justify="space-between" gap={4}>
                                    <Checkbox checked={selected.includes(model)} onChange={(event) => toggleModel(model, event.target.checked)} style={{ minWidth: 0 }}>
                                        <Typography.Text title={model} style={{ wordBreak: "break-all" }}>{modelLabel(model, channel)}</Typography.Text>
                                        {modelMetadata[model]?.generation_contract ? <Typography.Text type="secondary" title={modelMetadata[model].generation_contract?.reason}> · {modelMetadata[model].generation_contract?.status === "ready" ? "已适配" : "待适配"}</Typography.Text> : null}
                                    </Checkbox>
                                    {descriptionButton(model)}
                                </Flex>
                            ))}
                        </div>
                    ) : (
                        <div style={{ padding: "48px 0", textAlign: "center" }}>
                            <Typography.Text type="secondary">没有匹配的模型</Typography.Text>
                        </div>
                    )}
                </div>
            </Flex>
        </Modal>
        {descriptionDraft && <Modal
            title="模型简介"
            open
            onCancel={() => setDescriptionDraft(undefined)}
            closable={!translatingDescription}
            keyboard={!translatingDescription}
            mask={{ closable: !translatingDescription }}
            footer={
                <Space>
                    <Button disabled={translatingDescription} onClick={() => setDescriptionDraft(undefined)}>取消</Button>
                    <Button loading={translatingDescription} disabled={!descriptionDraft.original.trim() && channel?.protocol !== "fal"} onClick={() => void translateDescription()}>一键翻译成中文</Button>
                    <Button type="primary" disabled={translatingDescription || !descriptionDraft.description.trim()} onClick={applyDescription}>应用简介</Button>
                </Space>
            }
        >
            <Flex vertical gap={12}>
                <Typography.Text code>{descriptionDraft.model}</Typography.Text>
                <label>
                    <Typography.Text>简介原文</Typography.Text>
                    <Input.TextArea
                        aria-label="简介原文"
                        autoSize={{ minRows: 3, maxRows: 6 }}
                        maxLength={4000}
                        disabled={translatingDescription}
                        placeholder={channel?.protocol === "fal" ? "留空时读取 Fal 官方简介" : "粘贴需要翻译的模型简介"}
                        value={descriptionDraft.original}
                        onChange={(event) => setDescriptionDraft({ ...descriptionDraft, original: event.target.value, description: "" })}
                    />
                </label>
                <label>
                    <Typography.Text>中文简介</Typography.Text>
                    <Input.TextArea
                        aria-label="中文简介"
                        autoSize={{ minRows: 3, maxRows: 6 }}
                        maxLength={4000}
                        disabled={translatingDescription}
                        value={descriptionDraft.description}
                        onChange={(event) => setDescriptionDraft({ ...descriptionDraft, description: event.target.value })}
                    />
                </label>
                <Typography.Text type="secondary">翻译使用已配置的文本模型。保存渠道后，模型广场会显示这里填写的简介。</Typography.Text>
            </Flex>
        </Modal>}
        {isTranslationOpen && <ChannelParameterTranslationEditor name={channel?.name} baseUrl={channel?.baseUrl} models={selected} value={translation ?? parameterTranslation ?? ""} onSave={setTranslation} onClose={() => setIsTranslationOpen(false)} />}
        </>
    );
}

function buildModelGroups(sourceModels: string[], existingModels: string[]): Record<ModelSelectTabKey, string[]> {
    const source = uniqueModels(sourceModels);
    const existing = uniqueModels(existingModels);
    const existingSet = new Set(existing);
    return { new: source.filter((model) => !existingSet.has(model)), current: existing };
}

function uniqueModels(models: string[]) {
    return Array.from(new Set(models.filter(Boolean)));
}

function mergeCatalogMetadata(current: ModelMetadata, incoming: ModelMetadata): ModelMetadata {
    const merged = { ...current };
    for (const [model, metadata] of Object.entries(incoming)) {
        const saved = current[model];
        merged[model] = { ...saved, ...metadata };
        if (saved?.description_original !== undefined) {
            merged[model].description_original = saved.description_original;
            merged[model].description = saved.description;
        }
    }
    return merged;
}
