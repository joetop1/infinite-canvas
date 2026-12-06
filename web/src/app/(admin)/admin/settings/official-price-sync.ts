import type { AdminModelCost, OfficialPriceRow } from "@/services/api/admin";

const resolutionKey = (value = "") => value.trim().toLowerCase().replace(/p$/, "");
export const priceRowKey = (row: { model: string; resolution?: string }) => `${row.model}:${resolutionKey(row.resolution)}`;
export function priceCredits(usd: number, multiplier: number) {
    const value = usd * 100 * multiplier;
    return Math.round((value + Number.EPSILON * Math.max(1, Math.abs(value))) * 100) / 100;
}
function currentModelRate(costs: AdminModelCost[], row: OfficialPriceRow) {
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
    const replacements = rows.filter((row) => selectedKeys.has(priceRowKey(row)) && row.canApply && row.usd !== undefined && Number.isFinite(row.usd) && row.usd >= 0 && (row.inputImageUsd === undefined || (Number.isFinite(row.inputImageUsd) && row.inputImageUsd >= 0)));
    const keys = new Set(replacements.map(priceRowKey));
    return [...current.filter((row) => !keys.has(priceRowKey(row))), ...replacements.map((row) => ({ model: row.model, resolution: row.resolution, credits: priceCredits(row.usd!, multiplier), ...(row.inputImageUsd === undefined ? {} : { inputImageCredits: priceCredits(row.inputImageUsd, multiplier) }) }))];
}
