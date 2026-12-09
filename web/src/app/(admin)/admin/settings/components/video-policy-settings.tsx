"use client";

import { useState } from "react";
import { App, Button, Card, Checkbox, Flex, Form, InputNumber, Modal, Select, Typography } from "antd";
import { useUserStore } from "@/stores/use-user-store";
import { syncChannelContracts, type AdminModelChannel, type AdminModelCost, type AdminSettings, type AdminVideoMaterialLimit, type AdminVideoModelPolicy } from "@/services/api/admin";
import { replaceSavedModelPrices } from "../model-settings-values";
import { priceResolutionKey, priceResolutionLabel } from "../official-price-sync";
import { splitVideoRates } from "../pricing-rules";

const mebibyte = 1024 * 1024;
const materialKinds = [
    { key: "images", label: "参考图片" },
    { key: "videos", label: "参考视频" },
    { key: "audios", label: "参考音频" },
] as const;

const emptyPolicy: AdminVideoModelPolicy = { officialPricing: { kind: "fal_video_token", resolutions: [] } };
const emptyMotionPolicy: AdminVideoModelPolicy = {
    mode: "motion_transfer",
    prechargeBasis: "driver_duration",
    officialPricing: { kind: "fal_flat_seconds", resolutions: [] },
    images: { maxItems: 1 },
    videos: { maxItems: 1 },
};
const inputTemplates = [
    { value: "prompt_video", label: "提示词生成视频" },
    { value: "motion_transfer", label: "角色图＋驱动视频" },
    { value: "reference_video", label: "参考生视频 · 分开预扣" },
    { value: "edit_video", label: "视频编辑 · 分开预扣" },
    { value: "extend_video", label: "视频延长 · 分开预扣" },
] as const;
type InputTemplate = typeof inputTemplates[number]["value"];
const sourceKind = { key: "sourceVideo", label: "源视频" } as const;

function templatePolicy(mode: InputTemplate): AdminVideoModelPolicy {
    if (mode === "prompt_video") return emptyPolicy;
    if (mode === "motion_transfer") return emptyMotionPolicy;
    const video = { minSeconds: 2, maxSeconds: 45, totalSeconds: 45, maxBytes: 100_000_000, minFps: 24, maxFps: 60 };
    return {
        mode,
        officialPricing: { kind: "fal_split_seconds", resolutions: ["480", "720", "1080"] },
        videoTotalSeconds: 45,
        ...(mode === "reference_video" ? {} : { sourceVideo: { ...video, maxItems: 1 } }),
        videos: { ...video, maxItems: mode === "reference_video" ? 10 : 9 },
        ...(mode === "extend_video" ? {} : {
            images: { maxItems: 50, maxBytes: 10_000_000 },
            audios: { maxItems: 10, maxBytes: 15_000_000, minSeconds: 2, maxSeconds: 45, totalSeconds: 45, formats: ["wav", "mp3"] },
        }),
    };
}
const motionSlots = [
    { key: "images", label: "角色图", formats: ["jpeg", "png", "webp"] },
    { key: "videos", label: "驱动视频", formats: ["mp4", "mov", "webm"] },
] as const;

function materialError(policy: AdminVideoModelPolicy) {
    for (const { key, label } of [...materialKinds, sourceKind]) {
        const limit = policy[key];
        if (!limit) continue;
        if (!limit.maxItems || !limit.maxBytes) return `请填写${label}的份数及文件大小上限`;
        if (key !== "images" && (!limit.maxSeconds || !limit.totalSeconds || (limit.minSeconds ?? 0) > Math.min(limit.maxSeconds, limit.totalSeconds))) {
            return `请检查${label}的单段和累计时长`;
        }
    }
    if (policy.officialPricing.kind === "fal_split_seconds" && !policy.videoTotalSeconds) return "请填写输入视频总秒数上限";
    return "";
}

export function VideoPolicySettings({ onApply, privateJsonMode }: { onApply: (channels: AdminModelChannel[], costs?: AdminModelCost[]) => void; privateJsonMode: boolean }) {
    const form = Form.useFormInstance<AdminSettings>();
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const channels: AdminModelChannel[] = Form.useWatch(["private", "channels"], { form, preserve: true }) || [];
    const [open, setOpen] = useState(false);
    const [loading, setLoading] = useState(false);
    const [index, setIndex] = useState<number>();
    const [models, setModels] = useState<string[]>([]);
    const [policy, setPolicy] = useState(emptyPolicy);
    const motion = policy.mode === "motion_transfer";
    const split = policy.officialPricing.kind === "fal_split_seconds";
    const materials = split && policy.mode !== "reference_video"
        ? [sourceKind, ...materialKinds.filter(({ key }) => policy.mode !== "extend_video" || key === "videos")]
        : materialKinds;
    const choices = channels.flatMap((channel, index) =>
        channel.protocol === "fal" && channel.strictContracts && channel.enabled && !channel.parameterTranslation
            ? [{ value: index, label: channel.name || `Fal 渠道 ${index + 1}` }]
            : []
    );
    const channel = index === undefined ? undefined : channels[index];
    const knownResolutions = models.flatMap((model) =>
        (channel?.modelMetadata?.[model]?.generation_contract?.bindings?.resolution?.values ?? [])
            .filter((value) => typeof value !== "boolean")
            .map(String)
    );
    const resolutions = [...new Set([...knownResolutions, ...policy.officialPricing.resolutions].map(priceResolutionKey).filter(Boolean))];
    const modelOptions = (channel?.models ?? [])
        .filter((model) => !channel?.modelCapabilities?.[model] || channel.modelCapabilities[model] === "video")
        .map((model) => ({ value: model, label: channel?.videoPolicies?.[model] ? `${model}（已配置）` : model }));

    const selectChannel = (value: number | undefined) => {
        setIndex(value);
        setModels([]);
        setPolicy(emptyPolicy);
    };

    const apply = async () => {
        if (!token || index === undefined || !channel || !models.length) return;
        const tiers = [...new Set(policy.officialPricing.resolutions.map(priceResolutionKey).filter(Boolean))];
        if (!motion && !tiers.length) {
            message.warning("请填写至少一个官方输出分辨率");
            return;
        }
        const limitsError = materialError(policy);
        if (limitsError) {
            message.warning(limitsError);
            return;
        }
        const reviewed = { ...policy, videoInputMultiplier: policy.videos ? policy.videoInputMultiplier : undefined, officialPricing: { ...policy.officialPricing, resolutions: motion ? [] : tiers } };
        const videoPolicies = { ...channel.videoPolicies };
        for (const model of models) videoPolicies[model] = reviewed;
        setLoading(true);
        try {
            const catalog = await syncChannelContracts(token, { index, channel: { ...channel, models, videoPolicies } });
            const unready = models.find((model) => catalog.modelMetadata[model]?.generation_contract?.status !== "ready");
            if (unready) {
                throw new Error(`${unready}：${catalog.modelMetadata[unready]?.generation_contract?.reason || "官方模型规范尚未就绪"}`);
            }
            const next = [...channels];
            next[index] = {
                ...channel,
                modelCapabilities: { ...channel.modelCapabilities, ...catalog.modelCapabilities },
                modelMetadata: { ...channel.modelMetadata, ...catalog.modelMetadata },
                videoPolicies,
            };
            const changedSplit = models.filter((name) => split || channel.videoPolicies?.[name]?.officialPricing.kind === "fal_split_seconds");
            const costs: AdminModelCost[] = form.getFieldValue(["public", "modelChannel", "modelCosts"]) || [];
            const nextCosts = changedSplit.reduce((current, name) => {
                if (split) return replaceSavedModelPrices(current, name, splitVideoRates(current, name, tiers));
                if (next.some((item) => item.videoPolicies?.[name]?.officialPricing.kind === "fal_split_seconds")) return current;
                return current.map((rate) => {
                    if (rate.model !== name) return rate;
                    const updated = { ...rate };
                    delete updated.inputVideoCreditsPerSecond;
                    return updated;
                });
            }, costs);
            onApply(next, changedSplit.length ? nextCosts : undefined);
            setOpen(false);
            message.success("规则已应用到表单。可继续同步官方价格，再保存设置。");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "同步模型规范失败");
        } finally {
            setLoading(false);
        }
    };

    return (
        <>
            <Button
                className="mr-2"
                disabled={!choices.length || privateJsonMode}
                title={privateJsonMode ? "请先将私有配置切换为可视化编辑" : !choices.length ? "请先启用 Fal 渠道的统一模型适配" : undefined}
                onClick={() => {
                    selectChannel(choices[0]?.value);
                    setOpen(true);
                }}
            >
                配置视频规则
            </Button>
            <Modal
                title="配置视频规则"
                open={open}
                width={920}
                okText="同步规范并应用到表单"
                okButtonProps={{ disabled: !models.length }}
                confirmLoading={loading}
                cancelButtonProps={{ disabled: loading }}
                closable={!loading}
                mask={{ closable: !loading }}
                onCancel={() => !loading && setOpen(false)}
                onOk={() => void apply()}
            >
                <Flex vertical gap={12}>
                    <Flex gap={8} wrap>
                        <Select aria-label="视频规则渠道" value={index} onChange={selectChannel} options={choices} disabled={loading} className="!min-w-48" />
                        <Select
                            aria-label="配置视频规则的模型"
                            mode="multiple"
                            showSearch
                            value={models}
                            onChange={(selected) => {
                                setModels(selected);
                                if (selected.length === 1 && !models.includes(selected[0])) setPolicy(channel?.videoPolicies?.[selected[0]] ?? emptyPolicy);
                            }}
                            options={modelOptions}
                            placeholder="选择一个或多个同规则端点"
                            disabled={loading}
                            className="min-w-60 flex-1"
                        />
                    </Flex>
                    {Boolean(Object.keys(channel?.videoPolicies ?? {}).length) && (
                        <Select
                            aria-label="复制视频规则"
                            showSearch
                            value={null}
                            onChange={(name) => {
                                const source = name ? channel?.videoPolicies?.[name] : undefined;
                                if (source) setPolicy(source);
                            }}
                            options={Object.keys(channel?.videoPolicies ?? {}).map((name) => ({ value: name, label: name }))}
                            placeholder="从已配置模型复制规则"
                            disabled={loading}
                        />
                    )}
                    <label className="flex flex-wrap items-center gap-2">
                        输入模板
                        <Select<InputTemplate>
                            aria-label="视频输入模板"
                            value={policy.mode ?? "prompt_video"}
                            options={[...inputTemplates]}
                            onChange={(value) => setPolicy(templatePolicy(value))}
                            disabled={loading}
                            className="!min-w-56"
                        />
                    </label>
                    <Card size="small" title="官方价格映射与预扣">
                        <Flex vertical gap={10}>
                            {motion ? <>
                                <label className="flex flex-wrap items-center gap-2">
                                    官方价格映射
                                    <Select aria-label="官方价格映射" value={policy.officialPricing.kind} options={[{ value: "fal_flat_seconds", label: "Fal 统一秒价" }]} onChange={(kind) => setPolicy({ ...policy, officialPricing: { kind, resolutions: [] } })} disabled={loading} className="!min-w-52" />
                                </label>
                                <label className="flex flex-wrap items-center gap-2">
                                    预扣依据
                                    <Select<NonNullable<AdminVideoModelPolicy["prechargeBasis"]>>
                                        aria-label="预扣依据"
                                        value={policy.prechargeBasis}
                                        options={[{ value: "driver_duration", label: "驱动视频时长" }, { value: "estimated_output_duration", label: "预计成片时长" }]}
                                        onChange={(prechargeBasis) => setPolicy({ ...policy, prechargeBasis, outputDurationOffsetSeconds: undefined })}
                                        disabled={loading}
                                        className="!min-w-52"
                                    />
                                </label>
                                {policy.prechargeBasis === "estimated_output_duration" && (
                                    <label className="flex flex-wrap items-center gap-2">
                                        成片与驱动视频时长差（秒）
                                        <InputNumber aria-label="成片与驱动视频时长差" min={-300} max={300} step={0.1} value={policy.outputDurationOffsetSeconds ?? 0} onChange={(value) => setPolicy({ ...policy, outputDurationOffsetSeconds: value ?? undefined })} disabled={loading} />
                                    </label>
                                )}
                                <Typography.Text type="secondary">按核验后的驱动视频或预计成片时长预扣，最终按完整官方账单乘以售价倍率结算。</Typography.Text>
                            </> : <>
                            <Typography.Text type="secondary">{split ? "分别按输入视频与输出视频时长预扣，最终按 Fal 实际账单乘以独立倍率结算。新配置默认 1.5 倍。" : "从 Fal 视频 Token 报价提取已审核档位的预扣秒价，按完整官方账单结算。"}</Typography.Text>
                            <label className="flex flex-wrap items-center gap-2">
                                官方输出分辨率
                                <Select
                                    aria-label="官方输出分辨率"
                                    mode="tags"
                                    tokenSeparators={[",", "，", " "]}
                                    value={policy.officialPricing.resolutions}
                                    onChange={(resolutions) => setPolicy({ ...policy, officialPricing: { ...policy.officialPricing, resolutions } })}
                                    options={resolutions.map((value) => ({ value, label: priceResolutionLabel(value) }))}
                                    placeholder="例如 480p、720p，回车确认"
                                    disabled={loading}
                                    className="!min-w-52"
                                />
                            </label>
                            <Flex gap={16} wrap>
                                {policy.mode !== "edit_video" && <label className="flex items-center gap-2">
                                    自动时长预扣秒数
                                    <InputNumber aria-label="自动时长预扣秒数" min={1} max={300} value={policy.autoOutputSeconds} onChange={(value) => setPolicy({ ...policy, autoOutputSeconds: value ?? undefined })} placeholder="留空要求指定时长" disabled={loading} className="!w-40" />
                                </label>}
                                {policy.mode === "edit_video" && <Typography.Text type="secondary">编辑成片按源视频时长预扣输出费用。</Typography.Text>}
                                {split && <label className="flex items-center gap-2">
                                    输入视频总秒数上限
                                    <InputNumber aria-label="输入视频总秒数上限" min={1} value={policy.videoTotalSeconds} onChange={(value) => setPolicy({ ...policy, videoTotalSeconds: value ?? undefined })} disabled={loading} />
                                </label>}
                                {!split && policy.videos && (
                                    <label className="flex items-center gap-2">
                                        有参考视频时的预扣系数
                                        <InputNumber aria-label="有参考视频时的预扣系数" min={0.0001} precision={4} value={policy.videoInputMultiplier} onChange={(value) => setPolicy({ ...policy, videoInputMultiplier: value ?? undefined })} placeholder="例如 0.614" disabled={loading} />
                                    </label>
                                )}
                            </Flex>
                            </>}
                        </Flex>
                    </Card>
                    {motion ? (
                        <div className="grid gap-2 md:grid-cols-2">
                            {motionSlots.map(({ key, label, formats }) => {
                                const limit = policy[key] ?? { maxItems: 1 };
                                const setLimit = (values: AdminVideoMaterialLimit) => {
                                    const next = { ...limit, ...values, maxItems: 1 };
                                    if (key === "videos") next.totalSeconds = next.maxSeconds;
                                    setPolicy({ ...policy, [key]: next });
                                };
                                const dimensions = [
                                    { key: "minSide", label: "最小边长" },
                                    { key: "maxShortSide", label: "短边上限" },
                                    { key: "maxLongSide", label: "长边上限" },
                                ] as const;
                                return (
                                    <Card key={key} size="small" title={`${label}（必填 1 份）`}>
                                        <Flex vertical gap={8}>
                                            <label className="flex items-center justify-between gap-2">允许格式
                                                <Select mode="multiple" aria-label={`${label}允许格式`} value={limit.formats ?? []} options={formats.map((format) => ({ value: format, label: format.toUpperCase() }))} onChange={(formats) => setLimit({ formats })} placeholder="按官方规范选择" disabled={loading} className="!min-w-40" />
                                            </label>
                                            <label className="flex items-center justify-between gap-2">大小上限（MB）
                                                <InputNumber aria-label={`${label}大小上限`} min={0.01} max={200} precision={2} value={limit.maxBytes === undefined ? undefined : limit.maxBytes / 1000000} onChange={(value) => setLimit({ maxBytes: value === null ? undefined : Math.round(value * 1000000) })} disabled={loading} />
                                            </label>
                                            {dimensions.map(({ key, label: dimensionLabel }) => <label key={key} className="flex items-center justify-between gap-2">{dimensionLabel}（像素）
                                                <InputNumber aria-label={`${label}${dimensionLabel}`} min={1} max={16384} precision={0} value={limit[key]} onChange={(value) => setLimit({ [key]: value ?? undefined })} disabled={loading} />
                                            </label>)}
                                            {key === "videos" && <>
                                                <label className="flex items-center justify-between gap-2">最短秒数 <InputNumber aria-label="驱动视频最短秒数" min={0} value={limit.minSeconds} onChange={(value) => setLimit({ minSeconds: value ?? undefined })} disabled={loading} /></label>
                                                <label className="flex items-center justify-between gap-2">最长秒数 <InputNumber aria-label="驱动视频最长秒数" min={0.1} value={limit.maxSeconds} onChange={(value) => setLimit({ maxSeconds: value ?? undefined })} disabled={loading} /></label>
                                            </>}
                                        </Flex>
                                    </Card>
                                );
                            })}
                        </div>
                    ) : (
                    <div className="grid gap-2 md:grid-cols-3">
                        {materials.map(({ key, label }) => {
                            const limit = policy[key];
                            const setLimit = (next: AdminVideoMaterialLimit | undefined) => setPolicy({ ...policy, [key]: next });
                            return (
                                <Card key={key} size="small" title={split ? key === "sourceVideo" ? "源视频（必填 1 段）" : label : <Checkbox checked={Boolean(limit)} onChange={(event) => setLimit(event.target.checked ? {} : undefined)} disabled={loading}>限制{label}</Checkbox>}>
                                    {limit ? (
                                        <Flex vertical gap={8}>
                                            {key !== "sourceVideo" && <label className="flex items-center justify-between gap-2">最多份数 <InputNumber aria-label={`${label}最多份数`} min={1} max={split && key === "images" ? 50 : 20} precision={0} value={limit.maxItems} onChange={(value) => setLimit({ ...limit, maxItems: value ?? undefined })} disabled={loading} /></label>}
                                            <label className="flex items-center justify-between gap-2">单份上限 {split ? "MB" : "MiB"} <InputNumber aria-label={`${label}单份大小上限`} min={0.01} max={200} precision={2} value={limit.maxBytes === undefined ? undefined : limit.maxBytes / (split ? 1_000_000 : mebibyte)} onChange={(value) => setLimit({ ...limit, maxBytes: value === null ? undefined : Math.round(value * (split ? 1_000_000 : mebibyte)) })} disabled={loading} /></label>
                                            {key !== "images" && (
                                                <>
                                                    <label className="flex items-center justify-between gap-2">最短秒数 <InputNumber aria-label={`${label}最短秒数`} min={0} value={limit.minSeconds} onChange={(value) => setLimit({ ...limit, minSeconds: value ?? undefined })} disabled={loading} /></label>
                                                    <label className="flex items-center justify-between gap-2">最长秒数 <InputNumber aria-label={`${label}最长秒数`} min={0.1} value={limit.maxSeconds} onChange={(value) => setLimit({ ...limit, maxSeconds: value ?? undefined, ...(key === "sourceVideo" ? { totalSeconds: value ?? undefined } : {}) })} disabled={loading} /></label>
                                                    {key !== "sourceVideo" && <label className="flex items-center justify-between gap-2">总秒数上限 <InputNumber aria-label={`${label}总秒数上限`} min={0.1} value={limit.totalSeconds} onChange={(value) => setLimit({ ...limit, totalSeconds: value ?? undefined })} disabled={loading} /></label>}
                                                </>
                                            )}
                                            {split && (key === "videos" || key === "sourceVideo") && <Flex gap={8} align="center">
                                                <span>帧率范围</span>
                                                <InputNumber aria-label={`${label}最低帧率`} min={1} max={240} value={limit.minFps} onChange={(value) => setLimit({ ...limit, minFps: value ?? undefined })} disabled={loading} className="!w-16" />
                                                <span>–</span>
                                                <InputNumber aria-label={`${label}最高帧率`} min={1} max={240} value={limit.maxFps} onChange={(value) => setLimit({ ...limit, maxFps: value ?? undefined })} disabled={loading} className="!w-16" />
                                                <span>fps</span>
                                            </Flex>}
                                        </Flex>
                                    ) : <Typography.Text type="secondary">未配置额外限制</Typography.Text>}
                                </Card>
                            );
                        })}
                    </div>
                    )}
                </Flex>
            </Modal>
        </>
    );
}
