import { isSeedAudioVideoTranslation } from "@/lib/seed-audio-video-translation";
import { isImagePricingRule } from "@/lib/image-pricing";
import { modelFunction, modelVendor } from "@/lib/model-facets";
import { billingRuleRequiresResolution, billingRuleUsesResolution } from "@/constant/credits";
import type { AdminBillingRule, AdminImagePricing, AdminModelCost, AdminPublicModelChannelSettings } from "@/services/api/admin";
import type { ModelCapability } from "@/stores/use-config-store";
import { modelMatchesCapability } from "@/stores/use-config-store";
import { imageModelDisplayName, imageModelPickerTags } from "@/lib/image-model-capabilities";
import { videoModelDisplayName, videoModelPickerTags } from "@/lib/model-picker-display";
import { channelModelIdError, isWorkflowProtocol } from "@/lib/model-channel";

export const modelCategories: Array<{ value: ModelCapability; label: string }> = [
    { value: "image", label: "图片" },
    { value: "video", label: "视频" },
    { value: "audio", label: "音频" },
    { value: "text", label: "文本" },
];

export type CatalogModel = {
    key: string;
    id: string;
    name: string;
    description: string;
    thumbnail: string;
    type: string;
    vendor: string;
    channel: string;
    channelKey: string;
    category: ModelCapability;
    status: "ready" | "pending" | "syncing";
    reason: string;
    tags: string[];
    priceUnit: string;
    billingRule?: AdminBillingRule;
    billingMode?: "fal_actual";
    prechargeBasis?: "driver_duration" | "estimated_output_duration";
    billingMultiplier?: number;
    inputTokenCreditsPerMillion?: number;
    imagePricing?: Pick<AdminImagePricing, "inputImageCredits" | "maxOutputImages">;
    prices: Array<{ label: string; credits: number | null; inputImageCredits?: number }>;
};

function thumbnailURL(value?: string) {
    try {
        const url = new URL(value || "");
        return ["https:", "http:"].includes(url.protocol) && !url.username && !url.password ? url.href : "";
    } catch {
        return "";
    }
}

function modelPriceUnit(rule: AdminBillingRule | undefined, category: ModelCapability) {
    if (rule === "per_request") return "点 / 次";
    if (rule === "fal_actual_image") return "点 / 次";
    if (rule === "per_image" || isImagePricingRule(rule)) return "点 / 张";
    if (rule === "fal_actual_source_video") return "点 / 源视频秒";
    if (rule || category === "video") return "点 / 秒";
    return category === "image" ? "点 / 张" : "点 / 次";
}

function modelPrices(id: string, category: ModelCapability, rows: AdminModelCost[], rule?: AdminBillingRule) {
    const base = rows.filter((row) => !row.resolution?.trim()).at(-1);
    if (isImagePricingRule(rule)) {
        return base?.imagePricing?.tiers.slice().sort((first, second) => first.maxPixels - second.maxPixels).map((tier) => ({
            label: `≤ ${tier.maxPixels.toLocaleString("zh-CN")} 像素`,
            credits: tier.credits,
        })) ?? [{ label: "像素价格档", credits: null }];
    }
    const tierRows = rows.filter((row) => row.resolution?.trim());
    const hasInputImageFee = rule ? rule === "per_second_plus_input_image" : category === "video";
    const tiersRequired = billingRuleRequiresResolution(rule, tierRows.length > 0, id);
    const prices: CatalogModel["prices"] = tiersRequired || rule === "fal_actual_image" && !base ? [] : [
        { label: rule === "per_second" || rule === "fal_actual_source_video" ? "统一秒价" : "默认", credits: base?.credits ?? null, ...(hasInputImageFee && base?.inputImageCredits !== undefined ? { inputImageCredits: base.inputImageCredits } : {}) },
    ];
    if (rule ? billingRuleUsesResolution(rule) : category === "video") {
        const seen = new Set<string>();
        for (const row of tierRows) {
            const resolution = row.resolution!.trim();
            const key = resolution.toLowerCase().replace(/p$/, "");
            if (seen.has(key)) continue;
            seen.add(key);
            prices.push({ label: resolution, credits: row.credits, ...(hasInputImageFee && row.inputImageCredits !== undefined ? { inputImageCredits: row.inputImageCredits } : {}) });
        }
    }
    return prices.length ? prices : [{ label: "分辨率档位", credits: null }];
}

export function buildModelCatalog(settings: AdminPublicModelChannelSettings | undefined): CatalogModel[] {
    if (!settings) return [];
    const allowed = new Set(settings.availableModels);
    return settings.channels
        .flatMap((channel, index) => {
            if (!channel.enabled || isWorkflowProtocol(channel.protocol)) return [];
            const channelKey = channel.id || `channel-${index}`;
            return [...new Set(channel.models)]
                .filter((id) => !allowed.size || allowed.has(id))
                .map((id) => {
                    const metadata = channel.modelMetadata?.[id];
                    const contract = metadata?.generation_contract;
                    const motionTransfer = contract?.mode === "motion_transfer";
                    const category = modelCategories.find((item) => modelMatchesCapability(id, item.value, channel.protocol, channel.modelCapabilities))?.value || "text";
                    const idError = channel.parameterTranslationModels?.includes(id) ? "" : channelModelIdError(channel.protocol, id);
                    const costRows = settings.modelCosts.filter((rate) => rate.model.trim() === id);
                    const rule = costRows.find((rate) => rate.billingRule)?.billingRule;
                    const imagePricing = isImagePricingRule(rule) ? costRows.find((rate) => !rate.resolution?.trim())?.imagePricing : undefined;
                    const billing = costRows.find((rate) => rate.billingMode === "fal_actual" && (!motionTransfer || !rate.resolution?.trim()));
                    const sourceVideoNeedsPricing = isSeedAudioVideoTranslation(id, channel.protocol) && rule !== "fal_actual_source_video";
                    const motionNeedsPricing = motionTransfer && (billing?.billingRule !== "fal_actual" || billing.credits <= 0);
                    const status: CatalogModel["status"] = contract?.status === "syncing" ? "syncing" : contract?.status === "unadapted" || idError || sourceVideoNeedsPricing || motionNeedsPricing ? "pending" : "ready";
                    const reason = contract?.reason || idError || (sourceVideoNeedsPricing ? "等待配置源视频时长计费" : motionNeedsPricing ? "等待同步动作迁移官方秒价" : "");
                    const name = metadata?.name?.replace(/^[^:]+:\s*/, "") || (category === "image" ? imageModelDisplayName(id, metadata) : category === "video" ? videoModelDisplayName(id) : id);
                    const capabilityTags = status !== "ready" ? [] : category === "image" ? imageModelPickerTags(metadata) : category === "video" ? videoModelPickerTags(id, channel.protocol, metadata) : category === "audio" ? ["音频生成"] : ["文本问答"];
                    const type = modelFunction(id, category, metadata);
                    const vendor = modelVendor(id, metadata);
                    const description = metadata?.description?.trim() || `支持${type}，可用参数与能力见下方标签。`;
                    const thumbnail = thumbnailURL(metadata?.thumbnail_url);
                    const tags = [...new Set([...(metadata?.tags || []), ...capabilityTags])];
                    return { ...(billing ? { billingMode: billing.billingMode, billingMultiplier: billing.billingMultiplier ?? (rule === "fal_actual_image" ? 1.5 : undefined), inputTokenCreditsPerMillion: billing.inputTokenCreditsPerMillion } : {}), key: `${channelKey}:${id}`, id, name, description, thumbnail, type, vendor, channel: channel.name || "云端渠道", channelKey, category, status, reason, tags, ...(rule ? { billingRule: rule } : {}), ...(imagePricing ? { imagePricing: { inputImageCredits: imagePricing.inputImageCredits, maxOutputImages: imagePricing.maxOutputImages } } : {}), ...(motionTransfer ? { prechargeBasis: contract.prechargeBasis } : {}), priceUnit: modelPriceUnit(rule, category), prices: motionTransfer ? [{ label: "统一秒价", credits: motionNeedsPricing ? null : billing?.credits ?? null }] : modelPrices(id, category, costRows, rule) };
                });
        })
        .sort((a, b) => a.name.localeCompare(b.name, "zh-CN") || a.channel.localeCompare(b.channel, "zh-CN"));
}

export function filterModelCatalog(models: CatalogModel[], filters: { keyword: string; category: string; channel: string; status: string; vendor?: string; feature?: string }) {
    const keyword = filters.keyword.trim().toLocaleLowerCase();
    return models.filter(
        (model) =>
            (filters.category === "all" || model.category === filters.category) &&
            (filters.channel === "all" || model.channelKey === filters.channel) &&
            (filters.status === "all" || model.status === filters.status) &&
            (!filters.vendor || model.vendor === filters.vendor) &&
            (!filters.feature || model.type === filters.feature) &&
            (!keyword || [model.name, model.id, model.vendor, model.channel, model.description, model.type, ...model.tags].some((value) => value.toLocaleLowerCase().includes(keyword))),
    );
}
