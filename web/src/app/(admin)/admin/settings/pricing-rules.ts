import type { AdminBillingRule, AdminModelCost, OfficialPriceRow } from "@/services/api/admin";
import { geminiVideoOperation } from "@/lib/gemini-omni-video";
import { isSeedAudioVideoTranslation } from "@/lib/seed-audio-video-translation";

export const priceResolutionKey = (value = "") => value.trim().toLowerCase().replace(/p$/, "");

export const billingRuleOptions: Array<{ value: AdminBillingRule | ""; label: string }> = [
    { value: "", label: "沿用现有规则" },
    { value: "per_request", label: "按次" },
    { value: "per_image", label: "按输出图片" },
    { value: "per_second", label: "按视频秒数" },
    { value: "per_second_by_resolution", label: "按分辨率与秒数" },
    { value: "per_second_plus_input_image", label: "视频秒数＋输入图片" },
    { value: "fal_actual", label: "官方实际账单 × 倍率" },
    { value: "fal_actual_source_video", label: "源视频时长预扣 · 官方账单" },
];

export function billingRuleOptionsForModel(model: string, configuredVideoPolicy = false) {
    const sourceVideo = isSeedAudioVideoTranslation(model);
    return billingRuleOptions.map((option) => ({
        ...option,
        disabled: option.value === "fal_actual_source_video" ? !sourceVideo : Boolean(option.value) && (sourceVideo || configuredVideoPolicy && option.value !== "fal_actual"),
    }));
}

function usesActualBilling(rule?: AdminBillingRule | "") {
    return rule === "fal_actual" || rule === "fal_actual_source_video";
}

export function modelBillingRule(costs: AdminModelCost[], model: string) {
    return costs.find((rate) => rate.model === model && rate.billingRule)?.billingRule;
}

export function usesPriceTiers(rule?: AdminBillingRule, legacyVideo = false) {
    return rule ? !["per_request", "per_second", "fal_actual_source_video"].includes(rule) : legacyVideo;
}

export function activePriceRow(costs: AdminModelCost[], model: string, resolution = "", motionTransfer = false) {
    if (motionTransfer) return !priceResolutionKey(resolution);
    const rule = modelBillingRule(costs, model);
    if (priceResolutionKey(resolution)) return usesPriceTiers(rule, true);
    const reviewedGemini = Boolean(geminiVideoOperation(model)) || model === "google/gemini-omni-flash/v1.2/image-to-video";
    const requiresTier = rule === "per_second_plus_input_image" || rule === "fal_actual" && !reviewedGemini;
    return rule !== "per_second_by_resolution" && !(requiresTier && costs.some((rate) => rate.model === model && priceResolutionKey(rate.resolution)));
}

export function priceUnit(rule?: AdminBillingRule, legacyVideo = false, actual = false) {
    if (rule === "per_image") return "点 / 张输出图";
    if (rule === "per_request") return "点 / 次";
    if (rule === "fal_actual_source_video") return "点 / 源视频秒";
    return rule || legacyVideo || actual ? "点 / 秒" : "点（原规则）";
}

export function changeModelBillingRule(costs: AdminModelCost[], model: string, rule: AdminBillingRule | "", motionTransfer = false) {
    const rates = costs.filter((rate) => rate.model === model);
    const needsDefault = motionTransfer || !rates.length || rule === "per_request" || rule === "per_second" || rule === "fal_actual_source_video";
    const current = needsDefault && !rates.some((rate) => !priceResolutionKey(rate.resolution)) ? [...costs, { model, credits: 0 }] : costs;
    return current.map((rate) => {
        if (rate.model !== model) return rate;
        const next = { ...rate, billingRule: rule || undefined };
        if (usesActualBilling(rule)) next.billingMode = "fal_actual";
        else if (rule || rate.billingRule === "fal_actual_source_video") {
            delete next.billingMode;
            delete next.billingMultiplier;
            delete next.inputTokenCreditsPerMillion;
        }
        if (rule && rule !== "per_second_plus_input_image") delete next.inputImageCredits;
        if (motionTransfer || rule === "fal_actual_source_video") delete next.inputTokenCreditsPerMillion;
        return next;
    });
}

export function officialPriceRuleError(costs: AdminModelCost[], row: OfficialPriceRow) {
    const rule = modelBillingRule(costs, row.model);
    const unit = row.unit.trim().toLowerCase();
    const seconds = ["second", "seconds", "video_second"].includes(unit);
    if (row.billingRule === "fal_actual_source_video") {
        if (isSeedAudioVideoTranslation(row.model) && (!rule || rule === row.billingRule) && row.billingMode === "fal_actual" && seconds && !row.resolution && row.inputImageUsd === undefined && row.inputTokenUsdPerMillion === undefined) return "";
        return "官方报价需要选择源视频时长模板并使用统一秒价，保留当前价格";
    }
    if (row.billingRule === "fal_actual") {
        if (row.prechargeBasis) {
            if ((!rule || rule === row.billingRule) && row.billingMode === "fal_actual" && seconds && !row.resolution && row.inputImageUsd === undefined && row.inputTokenUsdPerMillion === undefined) return "";
            return "动作迁移官方报价需要使用统一秒价和实际账单模板";
        }
        if ((!rule || rule === row.billingRule) && row.billingMode === "fal_actual" && seconds && row.resolution && row.inputImageUsd === undefined && row.inputTokenUsdPerMillion === undefined) return "";
        return "此官方报价使用分档预扣和实际账单结算，请核对模型计费模板";
    }
    if (!rule) return "";
    const hasImageFee = (row.inputImageUsd ?? 0) > 0;
    const compatible = rule === "fal_actual_source_video" ? false
        : rule === "fal_actual" ? row.billingMode === "fal_actual" && seconds
        : row.billingMode === "fal_actual" ? false
        : rule === "per_image" ? ["image", "images"].includes(unit) && !hasImageFee
        : rule === "per_request" ? ["request", "requests"].includes(unit) && !row.resolution && !hasImageFee
        : rule === "per_second_plus_input_image" ? seconds && hasImageFee
        : seconds && !hasImageFee && (rule === "per_second" ? !row.resolution : Boolean(row.resolution));
    return compatible ? "" : `官方价格单位与“${billingRuleOptions.find((option) => option.value === rule)?.label || rule}”模板不匹配，保留当前价格`;
}

export function modelPricingError(costs: AdminModelCost[], motionTransfer = (_model: string) => false) {
    for (const model of new Set(costs.map((rate) => rate.model))) {
        const rates = costs.filter((rate) => rate.model === model);
        const rules = new Set(rates.map((rate) => rate.billingRule || ""));
        if (rules.size > 1) return `模型 ${model} 的所有价格档必须使用相同计费模板`;
        const rule = modelBillingRule(rates, model);
        if (rule && !billingRuleOptions.some((option) => option.value === rule)) return `模型 ${model} 的计费模板无效`;
        if (rule && !usesActualBilling(rule) && rates.some((rate) => rate.billingMode === "fal_actual" || (rate.billingMultiplier ?? 0) !== 0 || (rate.inputTokenCreditsPerMillion ?? 0) !== 0)) return `模型 ${model} 切换固定规则请清除官方账单模式、倍率和Token参考价`;
        if (rule && rates.some((rate) => !Number.isFinite(rate.credits) || rate.credits < 0 || !Number.isFinite(rate.inputImageCredits ?? 0) || (rate.inputImageCredits ?? 0) < 0)) return `模型 ${model} 的价格必须是有限的非负数`;
        if (rule && rule !== "per_second_plus_input_image" && rates.some((rate) => (rate.inputImageCredits ?? 0) !== 0)) return `模型 ${model} 仅视频秒数＋输入图片模板可设置输入图片附加费`;
        if (usesActualBilling(rule) && rates.some((rate) => rate.billingMode !== "fal_actual" || !Number.isFinite(rate.billingMultiplier) || rate.billingMultiplier! <= 0 || rate.billingMultiplier! > 1000 || !Number.isFinite(rate.inputTokenCreditsPerMillion ?? 0) || (rate.inputTokenCreditsPerMillion ?? 0) < 0)) return `模型 ${model} 的实际账单模板需要有效的独立倍率（大于0且不超过1000）`;
        if (rule === "fal_actual_source_video") {
            if (!isSeedAudioVideoTranslation(model)) return `模型 ${model} 尚未适配源视频时长计费`;
            if (rates.some((rate) => (rate.inputTokenCreditsPerMillion ?? 0) !== 0)) return `模型 ${model} 的源视频时长模板无需配置输入 Token 参考价`;
            if (rates.some((rate) => rate.billingMultiplier !== rates[0].billingMultiplier)) return `模型 ${model} 的实际账单倍率必须一致`;
        }
        if (rule === "per_second_by_resolution" && !rates.some((rate) => priceResolutionKey(rate.resolution))) return `模型 ${model} 的分辨率秒价模板需要至少一个分辨率价格档`;
        if (rule) {
            const active = rates.filter((rate) => activePriceRow(rates, model, rate.resolution, motionTransfer(model)));
            const seen = new Set<string>();
            for (const rate of active) {
                const resolution = priceResolutionKey(rate.resolution);
                if (seen.has(resolution)) return `模型 ${model} 的生效价格档位重复，请每档只保留一条`;
                seen.add(resolution);
            }
            if (!active.length || active.some((rate) => !(rate.credits > 0) || Math.round(rate.credits * 100) <= 0)) return `模型 ${model} 的生效单价必须大于0，请填写默认价或对应分辨率价格`;
        }
        if (rule === "per_second_plus_input_image" && rates.some((rate) => activePriceRow(rates, model, rate.resolution) && (!(rate.inputImageCredits! > 0) || Math.round(rate.inputImageCredits! * 100) <= 0))) return `模型 ${model} 的生效档位需要正数视频秒价和输入图片单价；没有图片附加费请选择普通秒价模板`;
    }
    return "";
}

export function normalizeModelCosts(items: Partial<AdminModelCost>[]): AdminModelCost[] {
    return items.filter((item) => item.model).map((item) => ({
        model: item.model || "",
        resolution: item.resolution || "",
        credits: Math.max(0, Number(item.credits) || 0),
        ...(item.billingRule ? { billingRule: item.billingRule } : {}),
        ...(item.inputImageCredits !== undefined ? { inputImageCredits: Math.max(0, Number(item.inputImageCredits) || 0) } : {}),
        ...(item.billingMode === "fal_actual" ? { billingMode: "fal_actual" as const } : {}),
        ...(item.billingMode === "fal_actual" || item.billingRule ? {
            ...(item.billingMultiplier === undefined ? {} : { billingMultiplier: item.billingMultiplier }),
            ...(item.inputTokenCreditsPerMillion === undefined ? {} : { inputTokenCreditsPerMillion: Math.max(0, Number(item.inputTokenCreditsPerMillion) || 0) }),
        } : {}),
    }));
}
