"use client";

import { DeleteOutlined, PlusOutlined, TranslationOutlined } from "@ant-design/icons";
import { Alert, App, Button, Drawer, Flex, Input, InputNumber, Select, Switch, Tabs, Tag, Typography } from "antd";
import { useState } from "react";
import { isImagePricingRule } from "@/lib/image-pricing";
import type { ProviderModelMetadata } from "@/lib/openrouter-catalog";
import type { ModelCapability } from "@/stores/use-config-store";
import {
    translateAdminModelDescription, type AdminBillingRule, type AdminImageBillingRule, type AdminImageInputMode, type AdminImageUpscalePolicy,
    type AdminModelChannel, type AdminModelCost,
} from "@/services/api/admin";
import {
    activePriceRow, billingRuleOptionsForModel, changeModelBillingRule, configureImagePricing, defaultSplitVideoMultiplier,
    modelBillingRule, modelPricingError, priceUnit, splitVideoPricingError, usesPriceTiers,
} from "../pricing-rules";
import { hasModelPriceResolution, priceResolutionKey, priceResolutionLabel } from "../official-price-sync";
import { ImagePricingSettings } from "./image-pricing-settings";
import { ImageInputSettings, imageInputOptions, imageInputPolicyError, makeImageInputPolicy } from "./image-input-settings";
import type { ModelSettingsEdit } from "../model-settings-values";
import type { ModelSettingsRow } from "./model-settings-list";

const categories: Array<{ value: ModelCapability; label: string }> = [
    { value: "image", label: "图片" },
    { value: "video", label: "视频" },
    { value: "audio", label: "音频" },
    { value: "text", label: "文本" },
];

export function ModelSettingsDrawer({ row, channels, pricingOnly, token, imagePricing, pricesForRule, onSave, onClose }: {
    row: ModelSettingsRow;
    channels: AdminModelChannel[];
    pricingOnly?: boolean;
    token?: string;
    imagePricing: boolean;
    pricesForRule: (rule?: AdminBillingRule) => { label: string; value: string }[];
    onSave: (edit: ModelSettingsEdit) => Promise<void>;
    onClose: () => void;
}) {
    const { message } = App.useApp();
    const workflow = row.category === "workflow";
    const [tab, setTab] = useState(pricingOnly || workflow ? "pricing" : "capability");
    const [routing, setRouting] = useState(row.channels.find((item) => channels[item.index]?.enabled)?.index ?? row.channels[0]?.index);
    const [edits, setEdits] = useState<Record<number, NonNullable<ModelSettingsEdit["channel"]>>>({});
    const [rates, setRates] = useState(row.rates);
    const [published, setPublished] = useState(row.published);
    const [pricingTemplate, setPricingTemplate] = useState<AdminImageBillingRule>();
    const [saving, setSaving] = useState(false);
    const [translating, setTranslating] = useState(false);
    const [error, setError] = useState("");
    const model = row.model;
    const channel = channels[routing];
    const currentEdit = edits[routing];
    const metadata = channel?.modelMetadata?.[model];
    const initialPolicy = channel?.imageUpscalePolicies?.[model];
    const upscale = currentEdit?.upscale === undefined ? initialPolicy : currentEdit.upscale;
    const imageInput = currentEdit?.imageInput === undefined ? channel?.imageInputPolicies?.[model] : currentEdit.imageInput;
    const capability: ModelCapability = currentEdit?.capability || row.channels.find(({ index }) => index === routing)?.category || "image";
    const allowsUpscale = capability === "image" && channel?.protocol === "fal" && channel.enabled && channel.strictContracts && !channel.parameterTranslation?.trim();
    const contract = metadata?.generation_contract;
    const allowsImageInput = channel?.protocol === "fal" && channel.enabled && channel.strictContracts && !channel.parameterTranslation?.trim() &&
        !channel.videoPolicies?.[model] && (contract?.status !== "ready" || contract.capability === "image");
    const officialResolutions = (contract?.bindings?.resolution?.values ?? []).filter((value): value is string => typeof value === "string");
    const officialTasks = (contract?.bindings?.task?.values ?? []).filter((value): value is string => typeof value === "string");
    const selectableUpscale = [...new Set([...officialResolutions, ...(upscale?.resolutions ?? [])])].map((value) => ({ label: value, value }));
    const rule = modelBillingRule(rates, model);
    const routeVideoPolicy = channel?.videoPolicies?.[model];
    const splitVideo = routeVideoPolicy?.officialPricing.kind === "fal_split_seconds";
    const imageActual = rule === "fal_actual_image";
    const allowsImageActual = !upscale && (Boolean(imageInput) || allowsImageInput && contract?.status === "ready" && contract.capability === "image");
    const regularPrice = rates.filter((rate) => !rate.resolution).at(-1);
    const tiers = rates.filter((rate) => rate.resolution && (!upscale || (rule === "per_image" && upscale.resolutions.some((resolution) => priceResolutionKey(resolution) === priceResolutionKey(rate.resolution)))));
    const hasTiers = !workflow && !row.motion && usesPriceTiers(rule, capability === "video");
    const policyResolutions = splitVideo ? routeVideoPolicy.officialPricing.resolutions : upscale && rule === "per_image" ? upscale.resolutions : imageActual && imageInput ? imageInput.resolutions : undefined;
    const priceOptions = policyResolutions
        ? policyResolutions.map((value) => ({ label: splitVideo ? priceResolutionLabel(value) : value, value: priceResolutionKey(value) }))
        : pricesForRule(rule);
    const actualPrice = regularPrice?.billingMode === "fal_actual" ? regularPrice : rates.find((rate) => rate.billingMode === "fal_actual");
    const defaultActive = activePriceRow(rates, model, "", row.motion);
    const hasLegacyFee = !rule && model === "xai/grok-imagine-video/v1.5/lite/image-to-video";
    const description = currentEdit?.description ?? descriptionFields(metadata);
    const confirm = async () => {
        if (pricingTemplate) return;
        setError("");
        const channelEdits = Object.values(edits);
        for (const edit of channelEdits) {
            const inputError = edit.imageInput && imageInputPolicyError(edit.imageInput);
            if (inputError) {
                setTab("capability");
                setError(inputError);
                return;
            }
            if (edit.upscale && (!edit.upscale.resolutions.length || !edit.upscale.resolutions.includes(edit.upscale.defaultResolution))) {
                setTab("capability");
                setError("请填写开放档位，再从中选一个默认档位");
                return;
            }
        }
        const policies = row.channels.flatMap(({ index }) => {
            const value = edits[index]?.upscale;
            const policy = value === undefined ? channels[index]?.imageUpscalePolicies?.[model] : value;
            return policy ? [policy] : [];
        });
        if (policies.length) {
            if (rule === "per_request" && policies.some((policy) => policy.maxInputImages !== 1 || policy.resolutions.length !== 1)) {
                setTab("pricing");
                setError("多张图片或多个放大档位请选择「按输出图片」");
                return;
            }
            if (rule !== "per_request" && rule !== "per_image") {
                setTab("pricing");
                setError("图片放大请选择「按次」或「按输出图片」");
                return;
            }
            if (rule === "per_image" && policies.some((policy) => policy.resolutions.some((resolution) => !rates.some((rate) => rate.resolution && priceResolutionKey(rate.resolution) === priceResolutionKey(resolution) && rate.credits > 0)))) {
                setTab("pricing");
                setError("请为每个开放的放大档位填写单价");
                return;
            }
        }
        let nextRates = policies.length && rule === "per_image" ? rates.filter((rate) => rate.resolution || rate.credits > 0) : rates;
        if (imageActual && imageInput) {
            const resolutionKeys = imageInput.resolutions.map(priceResolutionKey);
            if (rates.some((rate) => rate.resolution && !resolutionKeys.includes(priceResolutionKey(rate.resolution)))) {
                setTab("pricing");
                setError("请删除未开放分辨率的预扣档位");
                return;
            }
            if (!regularPrice?.credits) {
                if (!resolutionKeys.every((key) => rates.some((rate) => priceResolutionKey(rate.resolution) === key && rate.credits > 0))) {
                    setTab("pricing");
                    setError("请填写默认预扣，或为每个开放分辨率填写预扣金额");
                    return;
                }
                nextRates = rates.filter((rate) => rate.resolution);
            }
        }
        const pricingError = modelPricingError(nextRates, () => row.motion) || splitVideoPricingError(nextRates, model, routeVideoPolicy);
        if (pricingError) {
            setTab("pricing");
            setError(pricingError);
            return;
        }
        setSaving(true);
        try {
            await onSave({
                model,
                workflow,
                ...(rates !== row.rates || nextRates.length !== rates.length ? { rates: nextRates } : {}),
                ...(published !== row.published ? { published } : {}),
                channel: channelEdits[0],
            });
            onClose();
        } catch (failure) {
            setError(failure instanceof Error ? failure.message : "保存模型设置失败");
        } finally {
            setSaving(false);
        }
    };

    const updateChannel = (patch: Partial<NonNullable<ModelSettingsEdit["channel"]>>) => {
        if (!channel) return;
        setEdits((previous) => ({ ...previous, [routing]: { ...previous[routing], ...patch, id: channel.id } }));
    };
    const updatePolicy = (patch: Partial<AdminImageUpscalePolicy>) => {
        if (upscale) updateChannel({ upscale: { ...upscale, ...patch } });
    };
    const chooseInput = (value: "existing" | "upscale" | AdminImageInputMode) => {
        if (value === "upscale") {
            updateChannel({ capability: "image", upscale: { maxInputImages: 1, resolutions: [], defaultResolution: "" }, ...(imageInput ? { imageInput: null } : {}) });
        } else if (value === "existing") {
            updateChannel({ ...(upscale ? { upscale: null } : {}), ...(imageInput ? { imageInput: null } : {}) });
        } else {
            updateChannel({ capability: "image", imageInput: makeImageInputPolicy(value, officialResolutions, contract?.bindings?.resolution?.default), ...(upscale ? { upscale: null } : {}) });
        }
    };
    const updatePrice = (key: string, changes: Partial<AdminModelCost>) => {
        const existing = key ? rates.find((rate) => rate.resolution === key) : regularPrice;
        const inherited = actualPrice ? { billingMode: actualPrice.billingMode, billingMultiplier: actualPrice.billingMultiplier, inputTokenCreditsPerMillion: actualPrice.inputTokenCreditsPerMillion } : {};
        const next = { model, credits: 0, billingRule: rule, ...inherited, ...existing, resolution: existing?.resolution || key, ...changes };
        setRates(existing ? rates.map((rate) => rate === existing ? next : rate) : [...rates, next]);
    };
    const translate = async () => {
        if (!token || !channel) return;
        setTranslating(true);
        try {
            const result = await translateAdminModelDescription(token, { protocol: channel.protocol, model, original: description.original });
            updateChannel({ description: { original: result.original, translated: result.description } });
        } catch (failure) {
            message.error(failure instanceof Error ? failure.message : "翻译失败");
        } finally {
            setTranslating(false);
        }
    };
    const addTier = priceOptions.find((option) => !hasModelPriceResolution(rates, model, option.value));
    const limits = (
        <Flex align="center" gap={8} wrap>
            {channel && <Tag>{channel.name || channel.protocol}</Tag>}
            {contract?.status === "ready" || (channel?.enabled && !channel.strictContracts) ? <Tag color="success">可用</Tag> : <Tag>{contract?.status === "syncing" ? "同步中" : "待适配"}</Tag>}
            {contract?.reason && !upscale && !imageInput && <Typography.Text type="secondary">{contract.reason}</Typography.Text>}
        </Flex>
    );
    const tabs = [
        ...(!workflow && !pricingOnly ? [{
            key: "capability", label: "功能与参数", children: (
                <Flex vertical gap={14}>
                    {limits}
                    <label className="flex flex-wrap items-center gap-3">模型类型
                        <Select<ModelCapability> aria-label="模型类型" className="min-w-32" disabled={!channel || Boolean(upscale || imageInput) || Boolean(channel.strictContracts && (channel.protocol === "fal" || contract?.status === "ready"))} value={capability} options={categories} onChange={(value) => updateChannel({ capability: value })} />
                    </label>
                    {(allowsUpscale || allowsImageInput || upscale || imageInput) && (
                        <label className="flex flex-wrap items-center gap-3">输入功能
                            <Select<"existing" | "upscale" | AdminImageInputMode> aria-label="输入功能" className="min-w-52" value={imageInput?.mode ?? (upscale ? "upscale" : "existing")} options={[
                                { value: "existing", label: "沿用模型规范" },
                                { value: "upscale", label: "图片放大", disabled: !allowsUpscale },
                                ...imageInputOptions.map((option) => ({ ...option, disabled: !allowsImageInput })),
                            ]} onChange={chooseInput} />
                        </label>
                    )}
                    {upscale && (
                        <Flex vertical gap={12}>
                            <label className="flex flex-wrap items-center gap-3">最多输入图片
                                <InputNumber aria-label="最多输入图片" min={1} max={100} precision={0} value={upscale.maxInputImages} onChange={(value) => updatePolicy({ maxInputImages: value ?? 1 })} />
                            </label>
                            <label className="flex flex-wrap items-center gap-3">开放输出档位
                                <Select aria-label="开放输出档位" className="min-w-52" mode="tags" options={selectableUpscale} placeholder="例如 2K，回车确认" value={upscale.resolutions} onChange={(values) => {
                                    const resolutions = [...new Set(values.map((value) => value.trim().toUpperCase()).filter(Boolean))];
                                    updatePolicy({ resolutions, defaultResolution: resolutions.includes(upscale.defaultResolution) ? upscale.defaultResolution : resolutions[0] || "" });
                                }} />
                            </label>
                            <label className="flex flex-wrap items-center gap-3">默认输出档位
                                <Select aria-label="默认输出档位" className="min-w-32" value={upscale.defaultResolution || undefined} options={upscale.resolutions.map((value) => ({ value, label: value }))} onChange={(value) => updatePolicy({ defaultResolution: value })} />
                            </label>
                            <Typography.Text type="secondary">调用预览 · 上传最多 {upscale.maxInputImages} 张图，默认放大到 {upscale.defaultResolution || "待选档位"}。</Typography.Text>
                        </Flex>
                    )}
                    {imageInput && <ImageInputSettings policy={imageInput} officialResolutions={officialResolutions} officialTasks={officialTasks} onChange={(policy) => updateChannel({ imageInput: policy })} />}
                    {channel?.parameterTranslation && <Typography.Text type="secondary">该渠道已有自定参数，可在「私有配置 → 模型渠道」编辑高级设置。</Typography.Text>}
                </Flex>
            ),
        }] : []),
        {
            key: "pricing", label: "价格与计费", children: (
                <Flex vertical gap={14}>
                    {!workflow && <label className="flex flex-wrap items-center gap-3">计费模板
                        {splitVideo ? <Typography.Text>输入与输出分开预扣 · 官方实际账单</Typography.Text> : <Select<AdminBillingRule | ""> aria-label="计费模板" className="min-w-52" value={rule || ""} options={billingRuleOptionsForModel(model, row.channels.some(({ index }) => Boolean(channels[index]?.videoPolicies?.[model])), imagePricing, rule, allowsImageActual).map((option) => ({ ...option, disabled: option.disabled || Boolean(upscale && !["per_request", "per_image"].includes(option.value)) }))} onChange={(value) => {
                            if (isImagePricingRule(value)) setPricingTemplate(value);
                            else setRates(changeModelBillingRule(rates, model, value, row.motion));
                        }} />}
                    </label>}
                    {isImagePricingRule(rule) ? (
                        <Button onClick={() => setPricingTemplate(rule)} className="self-start">配置像素档位</Button>
                    ) : (
                        <>
                            <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,.85fr)_32px] items-center gap-2 text-xs">
                                <Typography.Text type="secondary">档位</Typography.Text>
                                <Typography.Text type="secondary">{splitVideo ? "点 / 输出视频秒" : priceUnit(rule, capability === "video")}</Typography.Text>
                                <Typography.Text type="secondary">{splitVideo ? "点 / 输入视频秒" : rule === "per_second_plus_input_image" || hasLegacyFee ? "输入图费 / 张" : ""}</Typography.Text>
                                <span />
                                {!splitVideo && (!upscale || rule !== "per_image") && <>
                                    <Typography.Text>{upscale?.defaultResolution || (imageActual ? "默认预扣" : "默认价")}</Typography.Text>
                                    <InputNumber aria-label="默认单价" className="!w-full" value={regularPrice?.credits ?? 0} disabled={!defaultActive} min={0} precision={2} onChange={(value) => updatePrice("", { credits: value ?? 0 })} />
                                    {(rule === "per_second_plus_input_image" || hasLegacyFee) ? <InputNumber aria-label="默认输入图费" className="!w-full" value={regularPrice?.inputImageCredits} min={0} precision={2} disabled={!defaultActive} onChange={(value) => updatePrice("", { inputImageCredits: value ?? 0 })} /> : <span />}
                                    <span />
                                </>}
                                {tiers.map((rate, index) => {
                                    const resolution = rate.resolution || "";
                                    const active = hasTiers && activePriceRow(rates, model, resolution, row.motion);
                                    return (
                                        <div className="contents" key={`${resolution}:${index}`}>
                                            <Select aria-label={`档位 ${index + 1}`} disabled={!active} value={priceResolutionKey(resolution)} labelRender={({ label, value }) => label ?? priceResolutionLabel(String(value))} options={priceOptions.map((option) => ({ ...option, disabled: option.value !== priceResolutionKey(resolution) && hasModelPriceResolution(rates, model, option.value) }))} onChange={(value) => updatePrice(resolution, { resolution: value })} />
                                            <InputNumber aria-label={`${resolution} ${splitVideo ? "输出视频秒价" : "单价"}`} className="!w-full" value={rate.credits} disabled={!active} min={0} precision={2} onChange={(value) => updatePrice(resolution, { credits: value ?? 0 })} />
                                            {splitVideo ? <InputNumber aria-label={`${resolution} 输入视频秒价`} className="!w-full" value={rate.inputVideoCreditsPerSecond} min={0} precision={2} disabled={!active} onChange={(value) => updatePrice(resolution, { inputVideoCreditsPerSecond: value ?? 0 })} /> : (rule === "per_second_plus_input_image" || hasLegacyFee) ? <InputNumber aria-label={`${resolution} 输入图费`} className="!w-full" value={rate.inputImageCredits} min={0} precision={2} disabled={!active} onChange={(value) => updatePrice(resolution, { inputImageCredits: value ?? 0 })} /> : <span />}
                                            <Button aria-label={`删除 ${resolution} 价格档`} type="text" danger icon={<DeleteOutlined />} onClick={() => setRates(rates.filter((item) => item !== rate))} />
                                        </div>
                                    );
                                })}
                            </div>
                            {hasTiers && <Button type="dashed" className="self-start" icon={<PlusOutlined />} disabled={!addTier} onClick={() => addTier && updatePrice(addTier.value, {})}>添加价格档</Button>}
                            {upscale && <Typography.Text type="secondary">这里填写本站售价。按 Token 收费的上游成本以实际账单为准。</Typography.Text>}
                        </>
                    )}
                    {(actualPrice || rule === "fal_actual" || rule === "fal_actual_source_video" || imageActual) && (
                        <label className="flex flex-wrap items-center gap-3">官方账单独立倍率
                            <InputNumber aria-label="官方账单独立倍率" min={0.0001} max={1000} precision={4} value={actualPrice?.billingMultiplier ?? (splitVideo ? defaultSplitVideoMultiplier : imageActual ? 1.5 : undefined)} onChange={(value) => setRates(rates.map((rate) => ({ ...rate, billingMultiplier: value ?? (splitVideo ? defaultSplitVideoMultiplier : imageActual ? 1.5 : undefined) })))} />
                            <Typography.Text type="secondary">{splitVideo ? "两种秒价均用于预扣，最终按 Fal 实际账单乘以独立倍率结算。" : imageActual ? "提交时按次预扣。Fal 账单到达后自动结算，多退少补。" : "单价用于预扣，最终按完整官方账单结算"}</Typography.Text>
                        </label>
                    )}
                </Flex>
            ),
        },
        ...(!pricingOnly ? [{
            key: "visibility", label: "简介与开放", children: (
                <Flex vertical gap={12}>
                    <Flex align="center" gap={10}><Switch aria-label="在创作台开放" checked={published} onChange={setPublished} disabled={!published && !row.channels.some(({ index }) => channels[index]?.enabled)} />在创作台开放</Flex>
                    {!workflow && channel && <>
                        <label className="grid gap-2">模型简介<Input.TextArea rows={5} value={description.translated} onChange={(event) => updateChannel({ description: { original: description.original, translated: event.target.value } })} /></label>
                        {channel.protocol === "fal" && <Button className="self-start" icon={<TranslationOutlined />} loading={translating} onClick={() => void translate()}>一键翻译</Button>}
                    </>}
                </Flex>
            ),
        }] : []),
    ];

    return (
        <>
            <Drawer
                open
                title={<Typography.Text copyable={{ text: model }} title={model}>{row.label}</Typography.Text>}
                size={680}
                onClose={() => !saving && onClose()}
                extra={<Button type="primary" loading={saving} disabled={translating} onClick={() => void confirm()}>{pricingOnly ? "应用到表单" : "保存"}</Button>}
            >
                {!pricingOnly && row.channels.length > 1 && (
                    <label className="mb-3 flex flex-wrap items-center gap-3">配置渠道
                        <Select aria-label="配置渠道" className="min-w-40" disabled={Boolean(currentEdit) || translating} value={routing} options={row.channels.map((item) => ({ value: item.index, label: item.name }))} onChange={setRouting} />
                    </label>
                )}
                {error && <Alert className="mb-3" type="error" showIcon title={error} />}
                {pricingOnly ? tabs.find((item) => item.key === "pricing")?.children : <Tabs activeKey={tab} onChange={setTab} items={tabs} />}
            </Drawer>
            {pricingTemplate && (
                <ImagePricingSettings
                    model={model}
                    rule={pricingTemplate}
                    value={regularPrice?.imagePricing}
                    onCancel={() => setPricingTemplate(undefined)}
                    onApply={(pricing) => { setRates(configureImagePricing(rates, model, pricingTemplate, pricing)); setPricingTemplate(undefined); }}
                />
            )}
        </>
    );
}

function descriptionFields(metadata?: ProviderModelMetadata) {
    return { original: metadata?.description_original ?? metadata?.description ?? "", translated: metadata?.description ?? "" };
}
