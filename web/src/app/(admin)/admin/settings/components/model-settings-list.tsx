"use client";

import { SearchOutlined } from "@ant-design/icons";
import { Button, Flex, Input, Select, Table, Tag, Typography } from "antd";
import { useMemo, useState, type ReactNode } from "react";
import { modelFacetOptions, modelFunction } from "@/lib/model-facets";
import { isImagePricingRule } from "@/lib/image-pricing";
import { isWorkflowProtocol } from "@/lib/model-channel";
import { modelMatchesCapability } from "@/stores/use-config-store";
import type { AdminModelChannel, AdminModelCost } from "@/services/api/admin";
import { activePriceRow, billingRuleOptions, modelBillingRule, priceUnit } from "../pricing-rules";
import { priceResolutionLabel } from "../official-price-sync";

const categories = { image: "图片", video: "视频", audio: "音频", text: "文本", workflow: "工作流" } as const;
const capabilities = ["image", "video", "audio", "text"] as const;
type ModelCategory = keyof typeof categories;

export type ModelSettingsRow = {
    model: string;
    label: string;
    category: ModelCategory;
    functionLabel: string;
    channels: Array<{ index: number; name: string; category?: Exclude<ModelCategory, "workflow"> }>;
    published: boolean;
    rates: AdminModelCost[];
    motion: boolean;
    configured: boolean;
};

export function buildModelSettingsRows(channels: AdminModelChannel[], availableModels: string[], availableWorkflows: string[], modelCosts: AdminModelCost[]): ModelSettingsRow[] {
    const published = new Set([...availableModels, ...availableWorkflows]);
    const rates = new Map<string, AdminModelCost[]>();
    for (const rate of modelCosts) {
        if (!rates.has(rate.model)) rates.set(rate.model, []);
        rates.get(rate.model)!.push(rate);
    }
    const rows = new Map<string, ModelSettingsRow>();
    channels.forEach((channel, index) => {
        const namedChannel = { index, name: channel.name || channel.protocol };
        if (isWorkflowProtocol(channel.protocol)) {
            for (const entry of channel.workflows ?? []) {
                if (!entry.enabled || entry.provider !== channel.protocol) continue;
                const model = `workflow:system:${channel.id}:${entry.kind}:${entry.workflowId}`;
                rows.set(model, { model, label: entry.title || entry.workflowId, category: "workflow", functionLabel: "工作流", channels: [namedChannel], published: !availableWorkflows.length || published.has(model), rates: rates.get(model) ?? [], motion: false, configured: true });
            }
            return;
        }
        for (const model of channel.models) {
            const metadata = channel.modelMetadata?.[model];
            const contract = metadata?.generation_contract;
            const configured = channel.enabled && (!channel.strictContracts || contract?.status === "ready");
            const motion = channel.enabled && channel.videoPolicies?.[model]?.mode === "motion_transfer";
            const verifiedCategory = capabilities.find((capability) => capability === contract?.capability);
            const category = (channel.strictContracts && contract?.status === "ready" ? verifiedCategory : undefined) ??
                channel.modelCapabilities?.[model] ?? verifiedCategory ??
                capabilities.find((capability) => modelMatchesCapability(model, capability, channel.protocol, channel.modelCapabilities)) ?? "text";
            const route = { ...namedChannel, category };
            const isPublished = published.has(model) || !availableModels.length && channel.enabled;
            const existing = rows.get(model);
            if (existing) {
                const preferred = channels[existing.channels[0].index];
                if ((configured && !existing.configured) || (channel.enabled && !preferred.enabled)) {
                    existing.channels.unshift(route);
                    existing.category = category;
                    existing.label = metadata?.name || model;
                    existing.functionLabel = modelFunction(model, category, metadata) || categories[category];
                } else {
                    existing.channels.push(route);
                }
                existing.configured ||= configured;
                existing.motion ||= motion;
                existing.published ||= isPublished;
                continue;
            }
            rows.set(model, { model, label: metadata?.name || model, category, functionLabel: modelFunction(model, category, metadata) || categories[category], channels: [route], published: isPublished, rates: rates.get(model) ?? [], motion, configured });
        }
    });
    return [...rows.values()].sort((a, b) => Number(b.published) - Number(a.published) || a.label.localeCompare(b.label, "zh-CN"));
}

function priceSummary(row: ModelSettingsRow): { label: string; credits: number; inputVideoCreditsPerSecond?: number }[] {
    const rule = modelBillingRule(row.rates, row.model);
    if (isImagePricingRule(rule)) {
        const policy = row.rates.find((rate) => !rate.resolution)?.imagePricing;
        return (policy?.tiers ?? []).map((tier) => ({
            label: tier.sizes?.join("/") || `≤${tier.maxPixels.toLocaleString("zh-CN")} 像素`,
            credits: tier.credits,
        }));
    }
    const prices = row.rates.filter((rate) => rate.credits > 0 && activePriceRow(row.rates, row.model, rate.resolution, row.motion));
    const tiers = prices.filter((rate) => rate.resolution);
    return (tiers.length ? tiers : prices.slice(-1)).map((rate) => ({
        label: rate.resolution ? priceResolutionLabel(rate.resolution) : "",
        credits: rate.credits,
        inputVideoCreditsPerSecond: rate.inputVideoCreditsPerSecond,
    }));
}

export function ModelSettingsList({ rows, pricingOnly, tools, onConfigure, disabled }: {
    rows: ModelSettingsRow[];
    pricingOnly?: boolean;
    tools?: ReactNode;
    onConfigure: (row: ModelSettingsRow, tab?: string) => void;
    disabled?: boolean;
}) {
    const [query, setQuery] = useState("");
    const [channel, setChannel] = useState<string>();
    const [category, setCategory] = useState<ModelCategory>();
    const [status, setStatus] = useState<string>();
    const [page, setPage] = useState(1);
    const items = useMemo(() => rows.filter((row) => !pricingOnly || row.published || row.rates.some((rate) => rate.inputVideoCreditsPerSecond !== undefined)).map((row) => ({
        ...row,
        summary: priceSummary(row),
    })), [rows, pricingOnly]);
    const needle = query.trim().toLowerCase();
    const filtered = items.filter((row) =>
        (!needle || `${row.label} ${row.model}`.toLowerCase().includes(needle)) &&
        (!channel || row.channels.some((route) => route.name === channel)) &&
        (!category || row.category === category) &&
        (status === "unpriced" ? !row.summary.length : status === "pending" ? !row.configured : status === "public" ? row.published : true),
    );

    return (
        <div className="max-w-[1040px]">
            <Flex align="center" gap={8} wrap className="mb-4">
                <Input aria-label="搜索模型" placeholder="搜索模型名称或编号" prefix={<SearchOutlined />} allowClear className="!w-60 !max-w-full" value={query} onChange={(event) => { setQuery(event.target.value); setPage(1); }} />
                <Select aria-label="按渠道筛选" placeholder="渠道" className="min-w-28" allowClear value={channel} options={modelFacetOptions(items.flatMap((row) => row.channels.map((route) => route.name)))} onChange={(value) => { setChannel(value); setPage(1); }} />
                <Select aria-label="按类型筛选" placeholder="类型" className="min-w-24" allowClear value={category} options={Object.entries(categories).map(([value, label]) => ({ value, label }))} onChange={(value) => { setCategory(value); setPage(1); }} />
                <Select aria-label="按状态筛选" placeholder="状态" className="min-w-28" allowClear value={status} onChange={(value) => { setStatus(value); setPage(1); }} options={[
                    { value: "unpriced", label: "未定价" },
                    ...(!pricingOnly ? [{ value: "pending", label: "待适配" }, { value: "public", label: "已开放" }] : []),
                ]} />
                {tools && <Flex align="center" gap={8} wrap className="sm:ml-auto">{tools}</Flex>}
            </Flex>
            <Table
                rowKey="model"
                size="small"
                tableLayout="fixed"
                dataSource={filtered}
                pagination={{ current: Math.min(page, Math.max(1, Math.ceil(filtered.length / 20))), pageSize: 20, showSizeChanger: false, onChange: setPage, hideOnSinglePage: true }}
                locale={{ emptyText: "没有符合条件的模型" }}
                columns={[
                    {
                        title: "模型", width: "36%", render: (_, row) => (
                            <div className="min-w-0">
                                <Typography.Text className="block break-all" title={row.model}>{row.label}</Typography.Text>
                                <Typography.Text type="secondary" className="block truncate text-xs" title={row.channels.map((route) => route.name).join("、")}>
                                    {row.channels.map((route) => route.name).join("、")} · {row.functionLabel}
                                </Typography.Text>
                            </div>
                        ),
                    },
                    {
                        title: "算力点单价", render: (_, row) => {
                            const rule = modelBillingRule(row.rates, row.model);
                            return row.summary.length ? (
                                <Flex wrap gap={5} align="center">
                                    {row.summary.slice(0, 4).map((tier, index) => (
                                        <Typography.Text key={index} className="text-xs whitespace-nowrap">
                                            {tier.label && `${tier.label} `}
                                            {tier.inputVideoCreditsPerSecond !== undefined ? <>输出 <strong>{tier.credits}</strong> · 输入 <strong>{tier.inputVideoCreditsPerSecond}</strong></> : <strong>{tier.credits}</strong>}
                                        </Typography.Text>
                                    ))}
                                    {row.summary.length > 4 && <Typography.Text type="secondary" className="text-xs">+{row.summary.length - 4} 档</Typography.Text>}
                                    <Typography.Text type="secondary" className="text-xs">{priceUnit(rule, row.category === "video").replace("点（原规则）", "点")}</Typography.Text>
                                </Flex>
                            ) : <Tag>未定价</Tag>;
                        },
                    },
                    {
                        title: "计费方式", width: 156, responsive: ["md"], render: (_, row) => {
                            const rule = modelBillingRule(row.rates, row.model);
                            const multiplier = row.rates.find((rate) => rate.billingMode === "fal_actual")?.billingMultiplier;
                            return <Typography.Text className="text-xs">{multiplier ? `官方账单 × ${multiplier}` : billingRuleOptions.find((option) => option.value === (rule || ""))?.label}</Typography.Text>;
                        },
                    },
                    {
                        title: "操作", width: 72, align: "right", render: (_, row) => (
                            <Button aria-label={`配置 ${row.model}`} type="link" size="small" disabled={disabled} onClick={() => onConfigure(row, pricingOnly ? "pricing" : undefined)}>配置</Button>
                        ),
                    },
                ]}
            />
        </div>
    );
}
