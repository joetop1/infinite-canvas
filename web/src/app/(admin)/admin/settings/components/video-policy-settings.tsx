"use client";

import { useState } from "react";
import { App, Button, Card, Checkbox, Flex, Form, InputNumber, Modal, Select, Typography } from "antd";
import { useUserStore } from "@/stores/use-user-store";
import { syncChannelContracts, type AdminModelChannel, type AdminSettings, type AdminVideoMaterialLimit, type AdminVideoModelPolicy } from "@/services/api/admin";
import { priceResolutionKey, priceResolutionLabel } from "../official-price-sync";

const mebibyte = 1024 * 1024;
const materialKinds = [
    { key: "images", label: "参考图片" },
    { key: "videos", label: "参考视频" },
    { key: "audios", label: "参考音频" },
] as const;

const emptyPolicy: AdminVideoModelPolicy = { officialPricing: { kind: "fal_video_token", resolutions: [] } };

function materialError(policy: AdminVideoModelPolicy) {
    for (const { key, label } of materialKinds) {
        const limit = policy[key];
        if (!limit) continue;
        if (!limit.maxItems || !limit.maxBytes) return `请填写${label}的份数及文件大小上限`;
        if (key !== "images" && (!limit.maxSeconds || !limit.totalSeconds || (limit.minSeconds ?? 0) > Math.min(limit.maxSeconds, limit.totalSeconds))) {
            return `请检查${label}的单段和累计时长`;
        }
    }
    return "";
}

export function VideoPolicySettings({ onApply, privateJsonMode }: { onApply: (channels: AdminModelChannel[]) => void; privateJsonMode: boolean }) {
    const form = Form.useFormInstance<AdminSettings>();
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const channels: AdminModelChannel[] = Form.useWatch(["private", "channels"], { form, preserve: true }) || [];
    const [open, setOpen] = useState(false);
    const [loading, setLoading] = useState(false);
    const [index, setIndex] = useState<number>();
    const [models, setModels] = useState<string[]>([]);
    const [policy, setPolicy] = useState(emptyPolicy);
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
        if (!tiers.length) {
            message.warning("请填写至少一个官方输出分辨率");
            return;
        }
        const limitsError = materialError(policy);
        if (limitsError) {
            message.warning(limitsError);
            return;
        }
        const reviewed = { ...policy, videoInputMultiplier: policy.videos ? policy.videoInputMultiplier : undefined, officialPricing: { ...policy.officialPricing, resolutions: tiers } };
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
            onApply(next);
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
                    <Card size="small" title="官方价格映射与预扣">
                        <Flex vertical gap={10}>
                            <Typography.Text type="secondary">从 Fal 视频 Token 报价提取已审核档位的预扣秒价，按完整官方账单结算。</Typography.Text>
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
                                <label className="flex items-center gap-2">
                                    自动时长预扣秒数
                                    <InputNumber aria-label="自动时长预扣秒数" min={1} max={300} value={policy.autoOutputSeconds} onChange={(value) => setPolicy({ ...policy, autoOutputSeconds: value ?? undefined })} placeholder="留空要求指定时长" disabled={loading} className="!w-40" />
                                </label>
                                {policy.videos && (
                                    <label className="flex items-center gap-2">
                                        有参考视频时的预扣系数
                                        <InputNumber aria-label="有参考视频时的预扣系数" min={0.0001} precision={4} value={policy.videoInputMultiplier} onChange={(value) => setPolicy({ ...policy, videoInputMultiplier: value ?? undefined })} placeholder="例如 0.614" disabled={loading} />
                                    </label>
                                )}
                            </Flex>
                        </Flex>
                    </Card>
                    <div className="grid gap-2 md:grid-cols-3">
                        {materialKinds.map(({ key, label }) => {
                            const limit = policy[key];
                            const setLimit = (next: AdminVideoMaterialLimit | undefined) => setPolicy({ ...policy, [key]: next });
                            return (
                                <Card key={key} size="small" title={<Checkbox checked={Boolean(limit)} onChange={(event) => setLimit(event.target.checked ? {} : undefined)} disabled={loading}>限制{label}</Checkbox>}>
                                    {limit ? (
                                        <Flex vertical gap={8}>
                                            <label className="flex items-center justify-between gap-2">最多份数 <InputNumber aria-label={`${label}最多份数`} min={1} max={20} precision={0} value={limit.maxItems} onChange={(value) => setLimit({ ...limit, maxItems: value ?? undefined })} disabled={loading} /></label>
                                            <label className="flex items-center justify-between gap-2">单份上限 MiB <InputNumber aria-label={`${label}单份大小上限`} min={0.01} max={200} precision={2} value={limit.maxBytes === undefined ? undefined : limit.maxBytes / mebibyte} onChange={(value) => setLimit({ ...limit, maxBytes: value === null ? undefined : Math.round(value * mebibyte) })} disabled={loading} /></label>
                                            {key !== "images" && (
                                                <>
                                                    <label className="flex items-center justify-between gap-2">最短秒数 <InputNumber aria-label={`${label}最短秒数`} min={0} value={limit.minSeconds} onChange={(value) => setLimit({ ...limit, minSeconds: value ?? undefined })} disabled={loading} /></label>
                                                    <label className="flex items-center justify-between gap-2">最长秒数 <InputNumber aria-label={`${label}最长秒数`} min={0.1} value={limit.maxSeconds} onChange={(value) => setLimit({ ...limit, maxSeconds: value ?? undefined })} disabled={loading} /></label>
                                                    <label className="flex items-center justify-between gap-2">总秒数上限 <InputNumber aria-label={`${label}总秒数上限`} min={0.1} value={limit.totalSeconds} onChange={(value) => setLimit({ ...limit, totalSeconds: value ?? undefined })} disabled={loading} /></label>
                                                </>
                                            )}
                                        </Flex>
                                    ) : <Typography.Text type="secondary">未配置额外限制</Typography.Text>}
                                </Card>
                            );
                        })}
                    </div>
                </Flex>
            </Modal>
        </>
    );
}
