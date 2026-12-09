import { modelBillingRule, officialPriceRuleError, priceResolutionKey, splitVideoMultiplier } from "./pricing-rules";
import type { ModelMetadata } from "@/lib/openrouter-catalog";
import type { AdminModelChannel, AdminModelCost, OfficialPriceRow } from "@/services/api/admin";

export { priceResolutionKey } from "./pricing-rules";
export const priceRowKey = (row: { model: string; resolution?: string }) => `${row.model}:${priceResolutionKey(row.resolution)}`;

type PriceResolutionOption = { value: string; label: string };
type PriceContractChannel = {
    id?: string;
    protocol?: string;
    baseUrl?: string;
    enabled?: boolean;
    models?: string[];
    modelMetadata?: ModelMetadata;
    videoPolicies?: AdminModelChannel["videoPolicies"];
};

export function priceResolutionLabel(resolution: string) {
    const key = priceResolutionKey(resolution);
    if (/^\d+$/.test(key)) return `${key}p`;
    if (/^\d+k$/.test(key)) return key.toUpperCase();
    return resolution;
}

export function reviewedVideoPriceOptions(channels: PriceContractChannel[], publishedChannels: PriceContractChannel[] = [], capability: "video" | "image" = "video") {
    const result = new Map<string, PriceResolutionOption[]>();
    for (const channel of channels) {
        if (channel.enabled === false) continue;
        const published = channel.id && publishedChannels.find((item) =>
            item.id === channel.id && item.protocol === channel.protocol && item.baseUrl === channel.baseUrl,
        );
        for (const model of channel.models ?? []) {
            const live = published ? published.modelMetadata?.[model]?.generation_contract : undefined;
            const saved = channel.modelMetadata?.[model]?.generation_contract;
            const configured = capability === "video" ? channel.videoPolicies?.[model]?.officialPricing?.resolutions : undefined;
            const contract = configured && saved?.status === "ready" ? saved : live && live.status !== "syncing" ? live : saved;
            if (contract?.status !== "ready" || contract.capability !== capability) continue;
            const options = result.get(model) ?? [];
            const mapped = configured?.map(priceResolutionKey);
            for (const resolution of contract.bindings?.resolution?.values ?? []) {
                if (typeof resolution !== "string" && typeof resolution !== "number") continue;
                const value = priceResolutionKey(String(resolution));
                if (value && (!mapped || mapped.includes(value)) && !options.some((option) => option.value === value)) {
                    options.push({ value, label: priceResolutionLabel(String(resolution).trim()) });
                }
            }
            result.set(model, options);
        }
    }
    return result;
}

export function hasModelPriceResolution(costs: AdminModelCost[], model: string, resolution: string) {
    const key = priceResolutionKey(resolution);
    return costs.some((cost) => cost.model === model && priceResolutionKey(cost.resolution) === key);
}
export function priceCredits(usd: number, multiplier: number) {
    const value = usd * 100 * multiplier;
    return Math.round((value + Number.EPSILON * Math.max(1, Math.abs(value))) * 100) / 100;
}
export function currentModelRate(costs: AdminModelCost[], row: OfficialPriceRow) {
    const matches = costs.filter((cost) => priceRowKey(cost) === priceRowKey(row));
    return row.resolution ? matches[0] : matches.at(-1);
}
export function currentModelPrice(costs: AdminModelCost[], row: OfficialPriceRow) {
    return currentModelRate(costs, row)?.credits;
}
export function currentInputImagePrice(costs: AdminModelCost[], row: OfficialPriceRow) {
    return currentModelRate(costs, row)?.inputImageCredits;
}
export function officialPriceMultiplier(costs: AdminModelCost[], row: OfficialPriceRow, multiplier: number) {
    return row.inputVideoUsdPerSecond === undefined ? multiplier : splitVideoMultiplier(costs, row.model);
}
export function applyOfficialPrices(current: AdminModelCost[], rows: OfficialPriceRow[], multiplier: number, selected: string[]): AdminModelCost[] {
    if (!Number.isFinite(multiplier) || multiplier <= 0 || multiplier > 1000) throw new Error("售价倍率必须大于 0 且不超过 1000");
    const selectedKeys = new Set(selected);
    for (const row of rows) {
        if (selectedKeys.has(priceRowKey(row)) && row.canApply) {
            const error = officialPriceRuleError(current, row);
            if (error) throw new Error(`${row.model}：${error}`);
        }
    }
    const replacements = rows.filter((row) => selectedKeys.has(priceRowKey(row)) && row.canApply && row.usd !== undefined && Number.isFinite(row.usd) && row.usd >= 0 && (row.inputImageUsd === undefined || (Number.isFinite(row.inputImageUsd) && row.inputImageUsd >= 0)) && (row.inputTokenUsdPerMillion === undefined || (Number.isFinite(row.inputTokenUsdPerMillion) && row.inputTokenUsdPerMillion >= 0)));
    const actualModels = new Set(replacements.filter((row) => row.billingMode === "fal_actual").map((row) => row.model));
    const sourceVideoModels = new Set(replacements.filter((row) => row.billingRule === "fal_actual_source_video").map((row) => row.model));
    const motionTransferModels = new Set(replacements.filter((row) => row.prechargeBasis).map((row) => row.model));
    const splitVideoModels = new Set(replacements.filter((row) => row.inputVideoUsdPerSecond !== undefined).map((row) => row.model));
    const mappedActualModels = new Set(replacements.filter((row) => row.billingRule === "fal_actual").map((row) => row.model));
    const multiplierFor = (row: OfficialPriceRow) => officialPriceMultiplier(current, row, multiplier);
    for (const row of replacements) {
        const rule = modelBillingRule(current, row.model);
        if (row.billingMode === "fal_actual" && priceCredits(row.usd!, multiplierFor(row)) <= 0) throw new Error(`模型 ${row.model}（${row.resolution || "默认分辨率"}）的预扣秒价换算后为 0，请提高售价倍率后重试`);
        if (rule && priceCredits(row.usd!, multiplierFor(row)) <= 0) throw new Error(`模型 ${row.model} 的模板单价换算后为0，请提高售价倍率后重试`);
        if (row.inputVideoUsdPerSecond !== undefined && priceCredits(row.inputVideoUsdPerSecond, multiplierFor(row)) <= 0) throw new Error(`模型 ${row.model} 的输入视频预扣秒价换算后为 0，请提高售价倍率后重试`);
        if (rule === "per_second_plus_input_image" && priceCredits(row.inputImageUsd!, multiplier) <= 0) throw new Error(`模型 ${row.model} 的输入图片附加费换算后为0，请提高售价倍率后重试`);
    }
    const actual = new Map<string, Pick<AdminModelCost, "billingMode" | "billingMultiplier" | "inputTokenCreditsPerMillion">>();
    const replacedModels = new Set(replacements.map((row) => row.model));
    for (const rate of current) if (replacedModels.has(rate.model) && rate.billingMode === "fal_actual") actual.set(rate.model, { billingMode: rate.billingMode, billingMultiplier: rate.billingMultiplier, inputTokenCreditsPerMillion: rate.inputTokenCreditsPerMillion });
    for (const row of replacements) if (row.billingMode === "fal_actual") actual.set(row.model, { billingMode: "fal_actual", billingMultiplier: multiplierFor(row), ...(row.inputTokenUsdPerMillion === undefined ? {} : { inputTokenCreditsPerMillion: priceCredits(row.inputTokenUsdPerMillion, multiplier) }) });
    const keys = new Set(replacements.map(priceRowKey));
    const next = [...current.filter((row) => !keys.has(priceRowKey(row)) && !(actualModels.has(row.model) && !sourceVideoModels.has(row.model) && !motionTransferModels.has(row.model) && !splitVideoModels.has(row.model) && row.credits <= 0)), ...replacements.map((row) => ({
        model: row.model,
        resolution: row.resolution,
        credits: priceCredits(row.usd!, multiplierFor(row)),
        ...(row.inputImageUsd === undefined ? {} : { inputImageCredits: priceCredits(row.inputImageUsd, multiplier) }),
        ...(row.inputVideoUsdPerSecond === undefined ? {} : { inputVideoCreditsPerSecond: priceCredits(row.inputVideoUsdPerSecond, multiplierFor(row)) }),
    }))];
    return next.map((rate) => {
        if (!replacedModels.has(rate.model)) return rate;
        const rule = modelBillingRule(current, rate.model);
        const synced = actual.has(rate.model) ? { ...rate, ...actual.get(rate.model) } : rate;
        if (sourceVideoModels.has(rate.model) || mappedActualModels.has(rate.model)) {
            const next: AdminModelCost = { ...synced, billingRule: sourceVideoModels.has(rate.model) ? "fal_actual_source_video" : "fal_actual" };
            delete next.inputImageCredits;
            delete next.inputTokenCreditsPerMillion;
            return next;
        }
        return rule ? { ...synced, billingRule: rule } : synced;
    });
}
