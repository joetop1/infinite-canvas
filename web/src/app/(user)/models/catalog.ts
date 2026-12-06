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
    channel: string;
    channelKey: string;
    category: ModelCapability;
    status: "ready" | "pending" | "syncing";
    reason: string;
    tags: string[];
    prices: Array<{ label: string; credits: number | null }>;
};

function modelPrices(id: string, category: ModelCapability, costs: AdminModelCost[]) {
    const rows = costs.filter((row) => row.model.trim() === id);
    const base = rows.filter((row) => !row.resolution?.trim()).at(-1);
    const prices: CatalogModel["prices"] = [{ label: "默认", credits: base?.credits ?? null }];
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
            prices.push({ label: resolution, credits: row.credits });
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
                    const tags = status !== "ready" ? [] : category === "image" ? imageModelPickerTags(metadata) : category === "video" ? videoModelPickerTags(id, channel.protocol, metadata) : category === "audio" ? ["音频生成"] : ["文本问答"];
                    return { key: `${channelKey}:${id}`, id, name, channel: channel.name || "云端渠道", channelKey, category, status, reason, tags, prices: modelPrices(id, category, settings.modelCosts) };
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
            (!keyword || [model.name, model.id, model.channel].some((value) => value.toLocaleLowerCase().includes(keyword))),
    );
}
