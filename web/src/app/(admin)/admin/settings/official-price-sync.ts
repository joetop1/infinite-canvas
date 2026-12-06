import type { AdminModelCost, OfficialPriceRow } from "@/services/api/admin";

const resolutionKey = (value = "") => value.trim().toLowerCase().replace(/p$/, "");
export const priceRowKey = (row: { model: string; resolution?: string }) => `${row.model}:${resolutionKey(row.resolution)}`;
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
export function applyOfficialPrices(current: AdminModelCost[], rows: OfficialPriceRow[], multiplier: number, selected: string[]) {
    if (!Number.isFinite(multiplier) || multiplier <= 0 || multiplier > 1000) throw new Error("售价倍率必须大于 0 且不超过 1000");
    const selectedKeys = new Set(selected);
    const replacements = rows.filter((row) => selectedKeys.has(priceRowKey(row)) && row.canApply && row.usd !== undefined && Number.isFinite(row.usd) && row.usd >= 0 && (row.inputImageUsd === undefined || (Number.isFinite(row.inputImageUsd) && row.inputImageUsd >= 0)) && (row.inputTokenUsdPerMillion === undefined || (Number.isFinite(row.inputTokenUsdPerMillion) && row.inputTokenUsdPerMillion >= 0)));
    const actualModels = new Set(replacements.filter((row) => row.billingMode === "fal_actual").map((row) => row.model));
    for (const row of replacements) {
        if (row.billingMode === "fal_actual" && priceCredits(row.usd!, multiplier) <= 0) throw new Error(`模型 ${row.model}（${row.resolution || "默认分辨率"}）的预扣秒价换算后为 0，请提高售价倍率后重试`);
    }
    const actual = new Map<string, Pick<AdminModelCost, "billingMode" | "billingMultiplier" | "inputTokenCreditsPerMillion">>();
    const replacedModels = new Set(replacements.map((row) => row.model));
    for (const rate of current) if (replacedModels.has(rate.model) && rate.billingMode === "fal_actual") actual.set(rate.model, { billingMode: rate.billingMode, billingMultiplier: rate.billingMultiplier, inputTokenCreditsPerMillion: rate.inputTokenCreditsPerMillion });
    for (const row of replacements) if (row.billingMode === "fal_actual") actual.set(row.model, { billingMode: "fal_actual", billingMultiplier: multiplier, ...(row.inputTokenUsdPerMillion === undefined ? {} : { inputTokenCreditsPerMillion: priceCredits(row.inputTokenUsdPerMillion, multiplier) }) });
    const keys = new Set(replacements.map(priceRowKey));
    const next = [...current.filter((row) => !keys.has(priceRowKey(row)) && !(actualModels.has(row.model) && row.credits <= 0)), ...replacements.map((row) => ({ model: row.model, resolution: row.resolution, credits: priceCredits(row.usd!, multiplier), ...(row.inputImageUsd === undefined ? {} : { inputImageCredits: priceCredits(row.inputImageUsd, multiplier) }) }))];
    return next.map((rate) => actual.has(rate.model) ? { ...rate, ...actual.get(rate.model) } : rate);
}
