"use client";

import { geminiVideoUsesSourceDuration } from "@/lib/gemini-omni-video";
import { modelFacetOptions } from "@/lib/model-facets";

import { useCallback, useEffect, useMemo, useState } from "react";
import { Alert, Button, Empty, Input, Select, Spin, Tag } from "antd";
import { AudioLines, Cpu, ImageIcon, MessageSquare, RefreshCw, Search, Video } from "lucide-react";

import { useConfigStore } from "@/stores/use-config-store";
import { buildModelCatalog, filterModelCatalog, modelCategories } from "./catalog";

const categoryIcons = { image: ImageIcon, video: Video, audio: AudioLines, text: MessageSquare };
const statuses = { ready: { label: "已接入", color: "success" }, pending: { label: "待适配", color: "warning" }, syncing: { label: "同步中", color: "processing" } } as const;
const numberFormat = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 4 });

export default function ModelsPage() {
    const settings = useConfigStore((state) => state.publicSettings);
    const loading = useConfigStore((state) => state.isPublicSettingsLoading);
    const loadSettings = useConfigStore((state) => state.loadPublicSettings);
    const [failedCovers, setFailedCovers] = useState<Set<string>>(new Set());
    const [error, setError] = useState(false);
    const [keyword, setKeyword] = useState("");
    const [category, setCategory] = useState("all");
    const [vendor, setVendor] = useState<string>();
    const [feature, setFeature] = useState<string>();
    const [channel, setChannel] = useState("all");
    const [status, setStatus] = useState("all");
    const refresh = useCallback(() => {
        void loadSettings()
            .then(() => setError(false))
            .catch(() => setError(true));
    }, [loadSettings]);

    useEffect(() => {
        refresh();
        const onFocus = () => {
            if (document.visibilityState === "visible") refresh();
        };
        const timer = setInterval(onFocus, 60_000);
        window.addEventListener("focus", onFocus);
        return () => {
            clearInterval(timer);
            window.removeEventListener("focus", onFocus);
        };
    }, [refresh]);

    const models = useMemo(() => buildModelCatalog(settings?.modelChannel), [settings]);
    const matchingModels = useMemo(() => filterModelCatalog(models, { keyword, category: "all", vendor, feature, channel, status }), [models, keyword, vendor, feature, channel, status]);
    const filtered = category === "all" ? matchingModels : matchingModels.filter((model) => model.category === category);
    const channels = useMemo(() => [...new Map(models.map((model) => [model.channelKey, { label: model.channel, value: model.channelKey }])).values()], [models]);
    const vendors = useMemo(() => modelFacetOptions(models.map((model) => model.vendor)), [models]);
    const features = useMemo(() => modelFacetOptions(models.map((model) => model.type)), [models]);
    const ready = models.filter((model) => model.status === "ready").length;
    const clearFilters = () => {
        setKeyword("");
        setCategory("all");
        setVendor(undefined);
        setFeature(undefined);
        setChannel("all");
        setStatus("all");
    };
    const selectedFilters = [
        { id: "type", value: modelCategories.find((item) => item.value === category)?.label, clear: () => setCategory("all") },
        { id: "vendor", value: vendor, clear: () => setVendor(undefined) },
        { id: "feature", value: feature, clear: () => setFeature(undefined) },
        { id: "channel", value: channels.find((item) => item.value === channel)?.label || (channel !== "all" ? channel : ""), clear: () => setChannel("all") },
        { id: "status", value: status === "all" ? "" : statuses[status as keyof typeof statuses].label, clear: () => setStatus("all") },
    ].filter(({ value }) => value);

    return (
        <main className="h-full overflow-y-auto bg-background text-foreground">
            <div className="mx-auto max-w-7xl space-y-7 px-4 py-7 md:px-6 md:py-10">
                <header className="flex flex-wrap items-start justify-between gap-4">
                    <div>
                        <div className="mb-3 flex items-center gap-2 text-sm text-muted-foreground">
                            <Cpu className="size-4" />
                            站点模型目录
                        </div>
                        <h1 className="text-3xl font-semibold tracking-tight">模型广场</h1>
                        <p className="mt-3 max-w-2xl text-sm leading-6 text-muted-foreground">浏览已接入的模型、创作能力与算力点价格，找到适合下一次创作的模型。</p>
                    </div>
                    <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={refresh}>
                        刷新模型
                    </Button>
                </header>

                {error ? <Alert type="error" showIcon title="模型配置加载失败" description={settings ? "当前显示上次加载的配置，请刷新重试。" : "请检查网络后点击刷新模型。"} /> : null}
                {settings && !settings.modelChannel.allowUserRemoteChannel ? <Alert type="info" showIcon title="当前站点云端渠道仅向管理员开放，普通账号可使用自己的直连渠道。" /> : null}

                <div className="flex flex-wrap gap-x-8 gap-y-2 border-y border-border py-4 text-sm text-muted-foreground" aria-label="模型统计">
                    <span>
                        <strong className="mr-2 text-xl font-semibold text-foreground">{models.length}</strong>模型条目
                    </span>
                    <span>
                        <strong className="mr-2 text-xl font-semibold text-foreground">{ready}</strong>已接入
                    </span>
                    <span>
                        <strong className="mr-2 text-xl font-semibold text-foreground">{models.length - ready}</strong>待适配 / 同步中
                    </span>
                    <span>
                        <strong className="mr-2 text-xl font-semibold text-foreground">{channels.length}</strong>个渠道
                    </span>
                </div>

                <section className="space-y-3" aria-label="筛选模型">
                    <div className="flex flex-wrap gap-2">
                        <Input
                            aria-label="搜索模型"
                            placeholder="搜索模型名称、ID 或厂商"
                            value={keyword}
                            onChange={(event) => setKeyword(event.target.value)}
                            allowClear
                            prefix={<Search className="size-4 text-muted-foreground" />}
                            className="w-full sm:!w-64 lg:!w-72"
                        />
                        <Select aria-label="筛选厂商" value={vendor} onChange={setVendor} placeholder="全部厂商" options={vendors} allowClear className="!w-32" />
                        <Select aria-label="筛选功能" value={feature} onChange={setFeature} placeholder="全部功能" options={features} allowClear className="!w-36" />
                        <Select aria-label="筛选渠道" value={channel} onChange={setChannel} options={[{ label: "全部渠道", value: "all" }, ...channels]} className="!w-36" />
                        <Select aria-label="筛选状态" value={status} onChange={setStatus} options={[{ label: "全部状态", value: "all" }, ...Object.entries(statuses).map(([value, entry]) => ({ value, label: entry.label }))]} className="!w-28" />
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                        {[{ value: "all", label: "全部" }, ...modelCategories].map((item) => (
                            <Button key={item.value} type={category === item.value ? "primary" : "default"} aria-pressed={category === item.value} onClick={() => setCategory(item.value)}>
                                {item.label}
                                <span className="ml-1 opacity-65">{item.value === "all" ? matchingModels.length : matchingModels.filter((model) => model.category === item.value).length}</span>
                            </Button>
                        ))}
                        <span className="ml-auto text-sm text-muted-foreground" aria-live="polite">共 {filtered.length} 个结果</span>
                    </div>
                    {selectedFilters.length > 0 || keyword.trim() ? (
                        <div className="flex flex-wrap items-center gap-2" aria-label="已选筛选条件">
                            {selectedFilters.map(({ id, value, clear }) => (
                                <Tag key={id} closable={{ "aria-label": `清除筛选 ${value}` }} onClose={clear} className="!m-0">{value}</Tag>
                            ))}
                            <Button type="link" size="small" onClick={clearFilters}>清除筛选</Button>
                        </div>
                    ) : null}
                </section>

                {!settings && !error ? (
                    <div className="flex justify-center py-24">
                        <Spin description="正在加载模型…" />
                    </div>
                ) : filtered.length ? (
                    <section className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3" aria-label="模型列表">
                        {filtered.map((model) => {
                            const Icon = categoryIcons[model.category];
                            const state = statuses[model.status];
                            return (
                                <article key={model.key} className="flex min-w-0 flex-col overflow-hidden rounded-xl border border-border bg-card text-card-foreground">
                                    <div className="relative aspect-video overflow-hidden border-b border-border bg-muted">
                                        {model.thumbnail && !failedCovers.has(model.thumbnail) ? (
                                            <img
                                                src={model.thumbnail}
                                                alt={`${model.name} 示例封面`}
                                                loading="lazy"
                                                decoding="async"
                                                referrerPolicy="no-referrer"
                                                className="h-full w-full object-cover"
                                                onError={() => setFailedCovers((previous) => new Set(previous).add(model.thumbnail))}
                                            />
                                        ) : (
                                            <div className="flex h-full flex-col items-center justify-center gap-3 text-muted-foreground">
                                                <Icon className="size-10 opacity-40" />
                                                <span className="text-xs">暂无模型封面</span>
                                            </div>
                                        )}
                                    </div>
                                    <div className="flex flex-1 flex-col p-5">
                                        <div className="flex items-center justify-between gap-3">
                                            <div className="flex items-center gap-2 text-sm text-muted-foreground">
                                                <Icon className="size-4" />
                                                {modelCategories.find((item) => item.value === model.category)?.label}
                                            </div>
                                            <Tag color={state.color} className="!m-0">
                                                {state.label}
                                            </Tag>
                                        </div>
                                        <h2 className="mt-4 line-clamp-2 break-words text-lg font-semibold leading-7" title={model.name}>
                                            {model.name}
                                        </h2>
                                        <p className="mt-1 break-all font-mono text-xs leading-5 text-muted-foreground">{model.id}</p>
                                        <p className="mt-3 line-clamp-3 text-sm leading-6 text-muted-foreground" title={model.description}>
                                            {model.description}
                                        </p>
                                        <p className="mt-2 break-words text-xs text-muted-foreground">{[model.vendor, model.channel].filter(Boolean).join(" · ")}</p>
                                        {model.tags.length ? (
                                            <div className="mt-4 flex flex-wrap gap-2">
                                                {model.tags.map((tag, i) => (
                                                    <span key={`${i}:${tag}`} className="rounded-md bg-muted px-2 py-1 text-xs leading-5 text-muted-foreground">
                                                        {tag}
                                                    </span>
                                                ))}
                                            </div>
                                        ) : null}
                                        <div className="mt-4">
                                            <Tag icon={<Icon className="inline size-3.5" />} color={model.category === "video" ? "blue" : model.category === "image" ? "purple" : "default"}>
                                                {model.type}
                                            </Tag>
                                        </div>
                                        {model.status !== "ready" ? <p className="mt-4 text-sm leading-6 text-muted-foreground">{model.reason || "适配完成后即可使用。"}</p> : null}
                                        <div className="mt-auto pt-5">
                                            <div className="space-y-2 border-t border-border pt-4 text-sm">
                                                {model.billingMode === "fal_actual" ? <div className="space-y-1 pb-2 text-xs text-muted-foreground"><div>{model.prechargeBasis === "estimated_output_duration" ? "按预计成片时长预扣。最终按" : model.prechargeBasis === "driver_duration" ? "按驱动视频时长预扣。最终按" : model.billingRule === "fal_actual_source_video" ? "按源视频时长预扣。最终按" : geminiVideoUsesSourceDuration(model.id) ? "按15秒保守预扣视频费用，待" : "最终按"}官方完整账单 × {model.billingMultiplier} 倍结算，多退少补。</div>{model.inputTokenCreditsPerMillion !== undefined ? <div>输入 Token 参考：{numberFormat.format(model.inputTokenCreditsPerMillion)} 点 / 百万；实际用量以官方账单为准。</div> : null}</div> : null}
                                                <div className="mb-3 text-xs text-muted-foreground">{model.billingRule === "fal_actual_image" ? "图片预扣" : model.billingMode === "fal_actual" ? "视频预扣估算" : "算力点单价"} · {model.priceUnit}</div>
                                                {model.prices.map((price) => (
                                                    <div key={price.label} className="flex items-start justify-between gap-4">
                                                        <span className="text-muted-foreground">{price.label === "默认" && model.category === "video" && model.priceUnit === "点 / 秒" ? "默认 / 其他分辨率" : price.label}</span>
                                                        <span className="text-right font-medium tabular-nums">{price.credits === null ? "未设置" : numberFormat.format(price.credits)}{price.inputImageCredits !== undefined ? <span className="mt-1 block text-xs font-normal text-muted-foreground">+ {numberFormat.format(price.inputImageCredits)} 点 / 张输入图</span> : null}</span>
                                                    </div>
                                                ))}
                                                {model.imagePricing?.inputImageCredits !== undefined && (
                                                    <div className="text-xs text-muted-foreground">
                                                        {model.billingRule === "image_result_count"
                                                            ? `每次另收 ${numberFormat.format(model.imagePricing.inputImageCredits)} 点输入图费，按最多 ${model.imagePricing.maxOutputImages} 张预扣，完成后按实际返回张数结算。`
                                                            : `每张成图另收 ${numberFormat.format(model.imagePricing.inputImageCredits)} 点 × 参考图张数。`}
                                                    </div>
                                                )}
                                            </div>
                                        </div>
                                    </div>
                                </article>
                            );
                        })}
                    </section>
                ) : settings ? (
                    <div className="rounded-xl border border-dashed border-border py-16">
                        <Empty description={models.length ? "没有找到符合条件的模型" : "站点暂未公开模型"}>{models.length ? <Button onClick={clearFilters}>清除筛选</Button> : null}</Empty>
                    </div>
                ) : null}
                <p className="pb-4 text-xs leading-6 text-muted-foreground">价格读取站点当前算力点配置。同名模型在不同渠道分别列出。页面每分钟自动更新，适配状态不代表实时服务连通性。</p>
            </div>
        </main>
    );
}
