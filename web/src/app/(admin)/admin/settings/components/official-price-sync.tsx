"use client";

import { useState } from "react";
import { Alert, App, Button, Form, InputNumber, Modal, Select, Space, Table, Tag, Typography } from "antd";
import { RefreshCw } from "lucide-react";
import { fetchChannelPrices, type AdminModelChannel, type AdminModelCost, type AdminSettings, type OfficialPriceRow } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";
import { applyOfficialPrices, currentInputImagePrice, currentModelPrice, currentModelRate, officialPriceMultiplier, priceCredits, priceResolutionLabel, priceRowKey } from "../official-price-sync";

import { officialPriceRuleError } from "../pricing-rules";

const billingUnits: Record<string, string> = { seconds: "秒", second: "秒", video_second: "秒", image: "张", images: "张", request: "次", requests: "次" };
const priceBatchSize = 10;

export function OfficialPriceSync({ onApply }: { onApply: (costs: AdminModelCost[], multiplier: number) => void }) {
    const form = Form.useFormInstance<AdminSettings>();
    const token = useUserStore((state) => state.token);
    const { message } = App.useApp();
    const channels: AdminModelChannel[] = Form.useWatch(["private", "channels"], { form, preserve: true }) || [];
    const costs: AdminModelCost[] = Form.useWatch(["public", "modelChannel", "modelCosts"], { form, preserve: true }) || [];
    const allowedModels: string[] = Form.useWatch(["public", "modelChannel", "availableModels"], { form, preserve: true }) || [];
    const savedMultiplier = Form.useWatch(["private", "pricingMultiplier"], { form, preserve: true }) ?? 1.5;
    const [open, setOpen] = useState(false);
    const [channelIndex, setChannelIndex] = useState<number>();
    const [modelScope, setModelScope] = useState<string[]>([]);
    const [multiplier, setMultiplier] = useState(1.5);
    const [rows, setRows] = useState<OfficialPriceRow[]>([]);
    const [selected, setSelected] = useState<string[]>([]);
    const [loading, setLoading] = useState(false);
    const [fetchedAt, setFetchedAt] = useState("");
    const [failure, setFailure] = useState<{ pendingModels: string[]; reason: string }>();
    const choices = channels.flatMap((channel, index) => (channel.protocol === "fal" && channel.enabled !== false ? [{ label: channel.name || `Fal 渠道 ${index + 1}`, value: index }] : []));
    const channel = channelIndex === undefined ? undefined : channels[channelIndex];
    const modelOptions = [...new Set(channel?.models ?? [])].filter((name) => !allowedModels.length || allowedModels.includes(name) || channel?.videoPolicies?.[name]?.officialPricing.kind === "fal_split_seconds");
    const validMultiplier = Number.isFinite(multiplier) && multiplier > 0 && multiplier <= 1000;
    const failedBatch = failure?.pendingModels.slice(0, priceBatchSize) ?? [];
    const unattemptedCount = (failure?.pendingModels.length ?? 0) - failedBatch.length;
    const previewRows = rows.map((row) => {
        const error = officialPriceRuleError(costs, row);
        return error ? { ...row, canApply: false, reason: error } : row;
    });

    const clearPreview = () => {
        setRows([]);
        setSelected([]);
        setFetchedAt("");
        setFailure(undefined);
    };
    const load = async () => {
        if (!token || !channel || channelIndex === undefined || loading) return;
        const models = failure?.pendingModels ?? (modelScope.length ? modelOptions.filter((name) => modelScope.includes(name)) : modelOptions);
        if (!models.length) {
            message.info("当前渠道没有已公开的模型");
            return;
        }
        setLoading(true);
        if (!failure) clearPreview();
        let start = 0;
        try {
            for (; start < models.length; start += priceBatchSize) {
                const batch = models.slice(start, start + priceBatchSize);
                const result = await fetchChannelPrices(token, { index: channelIndex, channel: { ...channel, models: batch } });
                setRows((current) => [...current, ...result]);
                const applicable = result.filter((row) => row.canApply && !officialPriceRuleError(costs, row)).map(priceRowKey);
                setSelected((current) => [...current, ...applicable]);
                setFetchedAt(new Date().toLocaleString("zh-CN"));
            }
            setFailure(undefined);
        } catch (error) {
            setFailure({
                pendingModels: models.slice(start),
                reason: error instanceof Error ? error.message : "官方价格暂时无法读取，请稍后重试。",
            });
        } finally {
            setLoading(false);
        }
    };

    const apply = () => {
        try {
            const latest = form.getFieldValue(["public", "modelChannel", "modelCosts"]) || [];
            const next = applyOfficialPrices(latest, rows, multiplier, selected);
            const selectedRows = previewRows.filter((row) => row.canApply && selected.includes(priceRowKey(row)));
            const appliedMultiplier = selectedRows.length && selectedRows.every((row) => row.inputVideoUsdPerSecond !== undefined) ? savedMultiplier : multiplier;
            form.setFieldValue(["public", "modelChannel", "modelCosts"], next);
            form.setFieldValue(["private", "pricingMultiplier"], appliedMultiplier);
            onApply(next, appliedMultiplier);
            setOpen(false);
            message.success("已应用到表单，请点击页面顶部“保存设置”后生效");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "应用失败");
        }
    };

    return (
        <>
            <Space wrap className="mb-4">
                <Button
                    icon={<RefreshCw className="size-4" />}
                    disabled={!choices.length}
                    onClick={() => {
                        setMultiplier(savedMultiplier);
                        setChannelIndex(choices[0]?.value);
                        setModelScope([]);
                        clearPreview();
                        setOpen(true);
                    }}
                >
                    一键同步官方价格
                </Button>
                <Typography.Text type="secondary">同步售价倍率：{savedMultiplier} 倍 · 100 算力点 = 1 美元</Typography.Text>
            </Space>
            <Modal
                title="同步官方价格"
                open={open}
                width={1100}
                onCancel={() => {
                    if (!loading) setOpen(false);
                }}
                mask={{ closable: !loading }}
                closable={!loading}
                onOk={apply}
                okText="应用到表单"
                okButtonProps={{ disabled: loading || !validMultiplier }}
                cancelButtonProps={{ disabled: loading }}
            >
                <div className="mb-4 rounded-lg border border-border bg-muted p-3 text-foreground">
                    <p className="font-medium">售价 = 官方美元单价 × 100 × 售价倍率</p>
                    <p className="mt-2 text-sm leading-6 text-muted-foreground">只更新勾选且与计费模板匹配的价格。实际账单模式按模型统一倍率，秒价用于预扣，最终按完整官方账单结算。输入 Token 单价仅供参考。应用后需保存设置。</p>
                    {rows.some((row) => row.inputVideoUsdPerSecond !== undefined) && <p className="mt-2 text-sm leading-6 text-muted-foreground">输入与输出视频分别预扣的模型使用各自的官方账单倍率。常规秒价用于预扣，实际按 Fal 账单结算。</p>}
                </div>
                <Space wrap className="mb-4">
                    <Select
                        aria-label="官方价格同步渠道"
                        placeholder="选择 Fal 渠道"
                        value={channelIndex}
                        options={choices}
                        disabled={loading}
                        className="!w-56"
                        onChange={(value) => {
                            setChannelIndex(value);
                            setModelScope([]);
                            clearPreview();
                        }}
                    />
                    <Select
                        aria-label="同步价格的模型"
                        mode="multiple"
                        showSearch
                        allowClear
                        maxTagCount={2}
                        value={modelScope}
                        options={modelOptions.map((name) => ({ label: name, value: name }))}
                        placeholder="全部公开模型"
                        disabled={loading || !modelOptions.length}
                        className="!min-w-60"
                        onChange={(value) => {
                            setModelScope(value);
                            clearPreview();
                        }}
                    />
                    <label className="flex items-center gap-2">
                        售价倍率
                        <InputNumber aria-label="售价倍率" min={0.01} max={1000} precision={4} step={0.1} value={multiplier} status={validMultiplier ? undefined : "error"} onChange={(value) => setMultiplier(value ?? 0)} />
                    </label>
                    <Button loading={loading} onClick={() => void load()} disabled={channelIndex === undefined}>
                        {failure ? "重试未读取模型" : "读取官方价格"}
                    </Button>
                </Space>
                {failure ? (
                    <Alert
                        className="mb-4"
                        showIcon
                        type={rows.length ? "warning" : "error"}
                        title={rows.length ? "已保留成功读取的价格" : "官方价格暂时无法读取"}
                        description={
                            <>
                                <p>{failure.reason}</p>
                                <p className="mt-2">{failedBatch.length} 个模型读取失败{unattemptedCount > 0 ? `，另有 ${unattemptedCount} 个模型等待首次读取` : ""}。</p>
                                <ul className="max-h-36 list-disc overflow-y-auto break-all pl-5">
                                    {failedBatch.map((name) => <li key={name}>{name}</li>)}
                                </ul>
                            </>
                        }
                    />
                ) : null}
                <Table<OfficialPriceRow>
                    rowKey={priceRowKey}
                    dataSource={previewRows}
                    loading={loading}
                    size="small"
                    pagination={false}
                    scroll={{ x: 900, y: 420 }}
                    locale={{ emptyText: "选择渠道后读取官方价格；也可只修改倍率后应用保存" }}
                    rowSelection={{ selectedRowKeys: selected, onChange: (keys) => setSelected(keys.map(String)), getCheckboxProps: (row) => ({ disabled: !row.canApply }) }}
                    expandable={{ expandedRowRender: (row) => <div className="whitespace-pre-wrap text-sm">{row.details || "官方未提供可核对的详细说明。"}</div> }}
                    columns={[
                        {
                            title: "模型 / 官方说明",
                            dataIndex: "model",
                            width: 270,
                            render: (_, row) => (
                                <a className="break-all" href={row.source} target="_blank" rel="noreferrer">
                                    {row.model}
                                </a>
                            ),
                        },
                        { title: "价格档位", dataIndex: "resolution", width: 100, render: (value, row) => row.billingRule === "fal_actual_source_video" ? "源视频统一秒价" : row.prechargeBasis ? "统一秒价" : value ? priceResolutionLabel(value) : "默认价" },
                        {
                            title: "官方成本",
                            width: 160,
                            render: (_, row) => <div>{row.usd === undefined ? "待核对" : `$${row.usd} / ${row.inputVideoUsdPerSecond !== undefined ? "输出视频秒" : row.billingRule === "fal_actual_source_video" ? "源视频秒" : billingUnits[row.unit] || row.unit}${row.billingMode === "fal_actual" && row.inputVideoUsdPerSecond === undefined ? "（预扣估算）" : ""}`}{row.inputVideoUsdPerSecond !== undefined ? <div className="text-xs text-muted-foreground">${row.inputVideoUsdPerSecond} / 输入视频秒</div> : null}{row.inputImageUsd !== undefined ? <div className="text-xs text-muted-foreground">+ ${row.inputImageUsd} / 张输入图</div> : null}{row.inputTokenUsdPerMillion !== undefined ? <div className="text-xs text-muted-foreground">输入 Token 参考：${row.inputTokenUsdPerMillion} / 百万</div> : null}</div>,
                        },
                        { title: "当前算力点", width: 140, render: (_, row) => {
                            const rate = currentModelRate(costs, row);
                            return <div>{currentModelPrice(costs, row) ?? "未设置"}{rate?.inputVideoCreditsPerSecond !== undefined && <> / 输出视频秒<div className="text-xs text-muted-foreground">{rate.inputVideoCreditsPerSecond} / 输入视频秒</div></>}{rate?.billingMode === "fal_actual" ? <div className="text-xs text-muted-foreground">预扣估算 · 账单 × {rate.billingMultiplier} 倍</div> : null}{currentInputImagePrice(costs, row) !== undefined ? <div className="text-xs text-muted-foreground">+ {currentInputImagePrice(costs, row)} / 张输入图</div> : null}</div>;
                        } },
                        { title: "新算力点", width: 140, render: (_, row) => {
                            if (!row.canApply || row.usd === undefined || !validMultiplier) return "保留原价";
                            const effectiveMultiplier = officialPriceMultiplier(costs, row, multiplier);
                            return <div>{priceCredits(row.usd, effectiveMultiplier)}{row.inputVideoUsdPerSecond !== undefined && <> / 输出视频秒<div className="text-xs text-muted-foreground">{priceCredits(row.inputVideoUsdPerSecond, effectiveMultiplier)} / 输入视频秒</div></>}{row.billingMode === "fal_actual" ? <div className="text-xs text-muted-foreground">预扣秒价 · 最终账单 × {effectiveMultiplier} 倍</div> : null}{row.inputTokenUsdPerMillion !== undefined ? <div className="text-xs text-muted-foreground">输入 Token 参考：{priceCredits(row.inputTokenUsdPerMillion, effectiveMultiplier)} 点 / 百万</div> : null}{row.inputImageUsd !== undefined ? <div className="text-xs text-muted-foreground">+ {priceCredits(row.inputImageUsd, effectiveMultiplier)} / 张输入图</div> : null}</div>;
                        } },
                        { title: "同步状态", width: 250, render: (_, row) => (row.canApply ? <Tag color="success">可同步</Tag> : <Typography.Text type="secondary">{row.reason}</Typography.Text>) },
                    ]}
                />
                <Typography.Paragraph type="secondary" className="!mt-3 !mb-0">
                    {fetchedAt ? `读取时间：${fetchedAt}。` : ""}已核对的输入图片附加费会与视频秒价共同同步；实际账单模式的输入 Token 费用不计入视频预扣估算，任务完成后按完整账单多退少补。其他未适配的条件计费保留原价。展开行可查看官方原文。
                </Typography.Paragraph>
            </Modal>
        </>
    );
}
