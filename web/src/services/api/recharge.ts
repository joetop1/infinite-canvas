import { apiGet, apiPost } from "./request";

export type RechargePackage = { product: string; name: string; currency: string; priceMinor: number; credits: number; enabled: boolean; since: string };
export type RechargeSettings = { enabled: boolean; organization: string; apiKey: string; apiSecret: string; webhookSecret: string; packages: RechargePackage[] };
export function normalizeRechargeSettings(value?: Partial<RechargeSettings> | null): RechargeSettings {
    return { enabled: value?.enabled === true, organization: value?.organization || "", apiKey: value?.apiKey || "", apiSecret: value?.apiSecret || "", webhookSecret: value?.webhookSecret || "", packages: value?.packages || [] };
}
export type RechargeReceipt = { id: string; paymentId: string; packageName: string; currency: string; priceMinor: number; credits: number; createdAt: string };
export type RechargeInfo = { enabled: boolean; eligible: boolean; balance: number; packages: Array<RechargePackage & { url: string }>; receipts: RechargeReceipt[] };
export function fetchRechargeInfo(token: string) { return apiGet<RechargeInfo>("/api/recharge", undefined, token); }
export function confirmRecharge(token: string, paymentId: string) { return apiPost<RechargeReceipt>("/api/recharge/confirm", { paymentId }, token); }
