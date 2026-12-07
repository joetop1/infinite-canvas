import { geminiVideoLabels, geminiVideoOperation } from "@/lib/gemini-omni-video";
import type { AdminModelCost, AdminPublicModelChannelSettings } from "@/services/api/admin";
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
    channel: string;
    channelKey: string;
    category: ModelCapability;
    status: "ready" | "pending" | "syncing";
    reason: string;
    tags: string[];
    billingMode?: "fal_actual";
    billingMultiplier?: number;
    inputTokenCreditsPerMillion?: number;
    prices: Array<{ label: string; credits: number | null; inputImageCredits?: number }>;
};

const typeLabels: Record<string, string> = {
    "text-to-image": "文生图",
    "image-to-image": "图像编辑",
    "image-editing": "图像编辑",
    "text-to-video": "文生视频",
    "image-to-video": "图生视频",
    "video-to-video": "视频编辑",
    "reference-to-video": "参考生视频",
    "keyframes-to-video": "关键帧生视频",
    "text-to-audio": "文本生成音频",
    "text-to-speech": "语音合成",
    "audio-to-audio": "音频处理",
};

function modelType(id: string, category: ModelCapability, official?: string) {
    const gemini = geminiVideoOperation(id);
    if (gemini) return geminiVideoLabels[gemini];
    if (official) return typeLabels[official] || official;
    const suffix = id.split("/").at(-1) || "";
    return typeLabels[suffix] || (suffix === "edit" ? "图像编辑" : modelCategories.find((item) => item.value === category)!.label + "生成");
}

function thumbnailURL(value?: string) {
    try {
        const url = new URL(value || "");
        return ["https:", "http:"].includes(url.protocol) && !url.username && !url.password ? url.href : "";
    } catch {
        return "";
    }
}

function modelPrices(id: string, category: ModelCapability, costs: AdminModelCost[]) {
    const rows = costs.filter((row) => row.model.trim() === id);
    const base = rows.filter((row) => !row.resolution?.trim()).at(-1);
    const prices: CatalogModel["prices"] = [{ label: "默认", credits: base?.credits ?? null, ...(category === "video" && base?.inputImageCredits !== undefined ? { inputImageCredits: base.inputImageCredits } : {}) }];
    // The server matches resolution prices only for video requests. Its first
    // matching resolution wins; its last default row supplies the fallback.
    if (category === "video") {
        const seen = new Set<string>();
        for (const row of rows) {
            const resolution = row.resolution?.trim();
            if (!resolution) continue;
            const key = resolution.toLowerCase().replace(/p$/, "");
            if (seen.has(key)) continue;
            seen.add(key);
            prices.push({ label: resolution, credits: row.credits, ...(row.inputImageCredits === undefined ? {} : { inputImageCredits: row.inputImageCredits }) });
        }
    }
    return prices;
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
                    const category = modelCategories.find((item) => modelMatchesCapability(id, item.value, channel.protocol, channel.modelCapabilities))?.value || "text";
                    const idError = channel.parameterTranslationModels?.includes(id) ? "" : channelModelIdError(channel.protocol, id);
                    const status: CatalogModel["status"] = contract?.status === "syncing" ? "syncing" : contract?.status === "unadapted" || idError ? "pending" : "ready";
                    const reason = contract?.reason || idError;
                    const name = metadata?.name?.replace(/^[^:]+:\s*/, "") || (category === "image" ? imageModelDisplayName(id, metadata) : category === "video" ? videoModelDisplayName(id) : id);
                    const capabilityTags = status !== "ready" ? [] : category === "image" ? imageModelPickerTags(metadata) : category === "video" ? videoModelPickerTags(id, channel.protocol, metadata) : category === "audio" ? ["音频生成"] : ["文本问答"];
                    const type = modelType(id, category, metadata?.category);
                    const description = metadata?.description?.trim() || `支持${type}，可用参数与能力见下方标签。`;
                    const thumbnail = thumbnailURL(metadata?.thumbnail_url);
                    const tags = [...new Set([...(metadata?.tags || []), ...capabilityTags])];
                    const billing = settings.modelCosts.find((rate) => rate.model === id && rate.billingMode === "fal_actual");
                    return { ...(billing ? { billingMode: billing.billingMode, billingMultiplier: billing.billingMultiplier, inputTokenCreditsPerMillion: billing.inputTokenCreditsPerMillion } : {}), key: `${channelKey}:${id}`, id, name, description, thumbnail, type, channel: channel.name || "云端渠道", channelKey, category, status, reason, tags, prices: modelPrices(id, category, settings.modelCosts) };
                });
        })
        .sort((a, b) => a.name.localeCompare(b.name, "zh-CN") || a.channel.localeCompare(b.channel, "zh-CN"));
}

export function filterModelCatalog(models: CatalogModel[], filters: { keyword: string; category: string; channel: string; status: string }) {
    const keyword = filters.keyword.trim().toLocaleLowerCase();
    return models.filter(
        (model) =>
            (filters.category === "all" || model.category === filters.category) &&
            (filters.channel === "all" || model.channelKey === filters.channel) &&
            (filters.status === "all" || model.status === filters.status) &&
            (!keyword || [model.name, model.id, model.channel, model.description, model.type, ...model.tags].some((value) => value.toLocaleLowerCase().includes(keyword))),
    );
}
