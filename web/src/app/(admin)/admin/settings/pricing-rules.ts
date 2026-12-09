import type { AdminBillingRule, AdminImageBillingRule, AdminImagePricing, AdminModelCost, AdminVideoModelPolicy, OfficialPriceRow } from "@/services/api/admin";
import { geminiVideoOperation } from "@/lib/gemini-omni-video";
import { isImagePricingRule } from "@/lib/image-pricing";
import { isSeedAudioVideoTranslation } from "@/lib/seed-audio-video-translation";

export const priceResolutionKey = (value = "") => value.trim().toLowerCase().replace(/p$/, "");
export const defaultSplitVideoMultiplier = 1.5;

export const billingRuleOptions: Array<{ value: AdminBillingRule | ""; label: string }> = [
    { value: "", label: "沿用现有规则" },
    { value: "per_request", label: "按次" },
    { value: "per_image", label: "按输出图片" },
    { value: "image_pixels", label: "按输出像素面积" },
    { value: "image_pixels_with_references", label: "像素面积＋参考图费" },
    { value: "image_result_count", label: "按实际返回图片数" },
    { value: "per_second", label: "按视频秒数" },
    { value: "per_second_by_resolution", label: "按分辨率与秒数" },
    { value: "per_second_plus_input_image", label: "视频秒数＋输入图片" },
    { value: "fal_actual", label: "官方实际账单 × 倍率" },
    { value: "fal_actual_source_video", label: "源视频时长预扣 · 官方账单" },
    { value: "fal_actual_image", label: "图片 · Fal 实际账单 × 倍率" },
];

export function billingRuleOptionsForModel(model: string, configuredVideoPolicy = false, allowImagePricing = false, currentRule?: AdminBillingRule, allowActualImagePricing = false) {
    const sourceVideo = isSeedAudioVideoTranslation(model);
    return billingRuleOptions.filter((option) => {
        if (isImagePricingRule(option.value)) return allowImagePricing || currentRule === option.value;
        if (option.value === "fal_actual_image") return allowActualImagePricing || currentRule === option.value;
        return true;
    }).map((option) => ({
        ...option,
        disabled: isImagePricingRule(option.value) ? !allowImagePricing || configuredVideoPolicy || sourceVideo
            : option.value === "fal_actual_image" ? !allowActualImagePricing || configuredVideoPolicy
            : option.value === "fal_actual_source_video" ? !sourceVideo
            : Boolean(option.value) && (sourceVideo || configuredVideoPolicy && option.value !== "fal_actual"),
    }));
}

function usesActualBilling(rule?: AdminBillingRule | "") {
    return rule === "fal_actual" || rule === "fal_actual_source_video" || rule === "fal_actual_image";
}

export function modelBillingRule(costs: AdminModelCost[], model: string) {
    return costs.find((rate) => rate.model === model && rate.billingRule)?.billingRule;
}

export function usesPriceTiers(rule?: AdminBillingRule, legacyVideo = false) {
    if (isImagePricingRule(rule)) return false;
    return rule ? !["per_request", "per_second", "fal_actual_source_video"].includes(rule) : legacyVideo;
}

export function activePriceRow(costs: AdminModelCost[], model: string, resolution = "", motionTransfer = false) {
    if (motionTransfer) return !priceResolutionKey(resolution);
    const rule = modelBillingRule(costs, model);
    if (isImagePricingRule(rule)) return false;
    if (priceResolutionKey(resolution)) return usesPriceTiers(rule, true);
    const reviewedGemini = Boolean(geminiVideoOperation(model)) || model === "google/gemini-omni-flash/v1.2/image-to-video";
    const requiresTier = rule === "per_second_plus_input_image" || rule === "fal_actual" && !reviewedGemini;
    return rule !== "per_second_by_resolution" && !(requiresTier && costs.some((rate) => rate.model === model && priceResolutionKey(rate.resolution)));
}

export function priceUnit(rule?: AdminBillingRule, legacyVideo = false, actual = false) {
    if (rule === "per_image" || isImagePricingRule(rule)) return "点 / 张输出图";
    if (rule === "per_request") return "点 / 次";
    if (rule === "fal_actual_image") return "点 / 次预扣";
    if (rule === "fal_actual_source_video") return "点 / 源视频秒";
    return rule || legacyVideo || actual ? "点 / 秒" : "点（原规则）";
}

export function changeModelBillingRule(costs: AdminModelCost[], model: string, rule: AdminBillingRule | "", motionTransfer = false) {
    const rates = costs.filter((rate) => rate.model === model);
    const needsDefault = motionTransfer || !rates.length || rule === "per_request" || rule === "per_second" || rule === "fal_actual_source_video" || rule === "fal_actual_image" || isImagePricingRule(rule);
    const imageMultiplier = rates.find((rate) => rate.billingRule === "fal_actual_image")?.billingMultiplier ?? 1.5;
    const current = needsDefault && !rates.some((rate) => !priceResolutionKey(rate.resolution)) ? [...costs, { model, credits: 0 }] : costs;
    return current.map((rate) => {
        if (rate.model !== model) return rate;
        const next = { ...rate, billingRule: rule || undefined };
        if (usesActualBilling(rule)) next.billingMode = "fal_actual";
        else if (rule || rate.billingRule === "fal_actual_source_video" || rate.billingRule === "fal_actual_image") {
            delete next.billingMode;
            delete next.billingMultiplier;
            delete next.inputTokenCreditsPerMillion;
        }
        if (rule && rule !== "per_second_plus_input_image") delete next.inputImageCredits;
        if (!isImagePricingRule(rule)) delete next.imagePricing;
        if (rule === "fal_actual_image") next.billingMultiplier = imageMultiplier;
        if (motionTransfer || rule === "fal_actual_source_video" || rule === "fal_actual_image") delete next.inputTokenCreditsPerMillion;
        return next;
    });
}

export function configureImagePricing(costs: AdminModelCost[], model: string, rule: AdminImageBillingRule, imagePricing: AdminImagePricing) {
    return changeModelBillingRule(costs, model, rule).map((rate) =>
        rate.model === model && !rate.resolution?.trim() ? { ...rate, imagePricing } : rate,
    );
}

export function splitVideoMultiplier(costs: AdminModelCost[], model: string) {
    return costs.find((rate) => rate.model === model && rate.inputVideoCreditsPerSecond !== undefined)?.billingMultiplier ?? defaultSplitVideoMultiplier;
}

export function splitVideoRates(costs: AdminModelCost[], model: string, resolutions: string[]): AdminModelCost[] {
    const multiplier = splitVideoMultiplier(costs, model);
    return resolutions.map((resolution) => {
        const previous = costs.find((rate) => rate.model === model && priceResolutionKey(rate.resolution) === priceResolutionKey(resolution));
        return {
            model,
            resolution: previous?.resolution || resolution,
            credits: previous?.credits ?? 0,
            inputVideoCreditsPerSecond: previous?.inputVideoCreditsPerSecond ?? 0,
            billingRule: "fal_actual",
            billingMode: "fal_actual",
            billingMultiplier: multiplier,
        };
    });
}

const positiveVideoRate = (value?: number) => Number.isFinite(value) && Math.round(value! * 100) > 0;

export function splitVideoPricingError(costs: AdminModelCost[], model: string, policy?: AdminVideoModelPolicy) {
    const rates = costs.filter((rate) => rate.model === model);
    if (policy?.officialPricing.kind !== "fal_split_seconds") {
        return rates.some((rate) => (rate.inputVideoCreditsPerSecond ?? 0) !== 0) ? `模型 ${model} 需要使用输入与输出分别预扣的视频模板` : "";
    }
    const tiers = new Set(policy.officialPricing.resolutions.map(priceResolutionKey));
    if (!tiers.size || rates.length !== tiers.size || rates.some((rate) => !tiers.delete(priceResolutionKey(rate.resolution)))) {
        return `模型 ${model} 需要为每个已配置的分辨率填写一组输入、输出视频秒价`;
    }
    if (rates.some((rate) => rate.billingRule !== "fal_actual" || rate.billingMode !== "fal_actual" || !positiveVideoRate(rate.credits) || !positiveVideoRate(rate.inputVideoCreditsPerSecond))) {
        return `模型 ${model} 的输入和输出视频秒价都必须大于 0，并使用官方实际账单模板`;
    }
    if (rates.some((rate) => rate.billingMultiplier !== rates[0].billingMultiplier)) {
        return `模型 ${model} 的实际账单倍率必须一致`;
    }
    return "";
}

export function imagePricingError(rule: AdminImageBillingRule, pricing?: AdminImagePricing) {
    if (!Array.isArray(pricing?.tiers) || !pricing.tiers.length) return "请配置至少一个像素价格档";
    const maxPixels = new Set<number>();
    const validCreditRate = (value?: number) => typeof value === "number" && value >= 0.0001 && value <= 1_000_000 && Math.abs(value * 10000 - Math.round(value * 10000)) < 0.00001;
    const sizeAliases = new Set<string>();
    for (const tier of pricing.tiers) {
        if (!Number.isSafeInteger(tier?.maxPixels) || tier.maxPixels <= 0 || maxPixels.has(tier.maxPixels)) return "像素上限必须为互不重复的正整数";
        if (!validCreditRate(tier.credits)) return "每档出图单价须大于 0 且不超过 1,000,000，最多四位小数";
        maxPixels.add(tier.maxPixels);
        if (tier.sizes !== undefined && !Array.isArray(tier.sizes)) return "官方尺寸值必须使用列表";
        for (const size of tier.sizes ?? []) {
            const key = typeof size === "string" ? size.trim().toLowerCase() : "";
            if (!key || ["auto", "adaptive"].includes(key) || sizeAliases.has(key)) return "官方尺寸值必须明确档位且不能重复";
            sizeAliases.add(key);
        }
    }
    if (pricing.defaultSize && (typeof pricing.defaultSize !== "string" || !sizeAliases.has(pricing.defaultSize.trim().toLowerCase()))) return "默认官方尺寸必须是价格档中已填写的官方尺寸值";
    if (rule === "image_pixels" && (pricing.inputImageCredits ?? 0) !== 0) return "此模板无需输入图片附加费";
    if (rule !== "image_pixels" && !validCreditRate(pricing.inputImageCredits)) return "输入图片附加费须大于 0 且不超过 1,000,000，最多四位小数";
    if (rule === "image_result_count" && (!Number.isInteger(pricing.maxOutputImages) || pricing.maxOutputImages! < 1 || pricing.maxOutputImages! > 100)) return "预扣输出上限须为 1 到 100 张";
    if (rule !== "image_result_count" && (pricing.maxOutputImages ?? 0) !== 0) return "此模板无需配置预扣输出上限";
    return "";
}

export function officialPriceRuleError(costs: AdminModelCost[], row: OfficialPriceRow) {
    const rule = modelBillingRule(costs, row.model);
    if (rule === "fal_actual_image") return "此模板按单次请求的 Fal 账单结算。预扣金额在「价格与计费」设置";
    if (isImagePricingRule(rule)) return "此模板使用已配置的图片像素价格，在图片计费配置中更新";
    const unit = row.unit.trim().toLowerCase();
    const seconds = ["second", "seconds", "video_second"].includes(unit);
    const splitVideo = costs.some((rate) => rate.model === row.model && rate.inputVideoCreditsPerSecond !== undefined);
    if (row.inputVideoUsdPerSecond !== undefined || splitVideo && row.canApply) {
        if (splitVideo && rule === "fal_actual" && row.billingRule === rule && row.billingMode === "fal_actual" && seconds && row.resolution && Number.isFinite(row.inputVideoUsdPerSecond) && row.inputVideoUsdPerSecond! > 0 && row.inputImageUsd === undefined && row.inputTokenUsdPerMillion === undefined) return "";
        return "请输入与输出分开计费的视频档位，并同步匹配的官方秒价";
    }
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
        const imagePricingRows = rates.filter((rate) => rate.imagePricing !== undefined);
        if (isImagePricingRule(rule)) {
            if (imagePricingRows.length !== 1 || imagePricingRows[0].resolution?.trim() || rates.filter((rate) => !rate.resolution?.trim()).length !== 1) return `模型 ${model} 的图片计费只可配置在唯一的模型主行`;
            const error = imagePricingError(rule, imagePricingRows[0].imagePricing);
            if (error) return `模型 ${model}：${error}`;
            continue;
        }
        if (imagePricingRows.length) return `模型 ${model} 请先选用图片计费模板`;
        if (usesActualBilling(rule) && rates.some((rate) => rate.billingMode !== "fal_actual" || !Number.isFinite(rate.billingMultiplier) || rate.billingMultiplier! <= 0 || rate.billingMultiplier! > 1000 || !Number.isFinite(rate.inputTokenCreditsPerMillion ?? 0) || (rate.inputTokenCreditsPerMillion ?? 0) < 0)) return `模型 ${model} 的实际账单模板需要有效的独立倍率（大于0且不超过1000）`;
        if (rule === "fal_actual_source_video") {
            if (!isSeedAudioVideoTranslation(model)) return `模型 ${model} 尚未适配源视频时长计费`;
            if (rates.some((rate) => (rate.inputTokenCreditsPerMillion ?? 0) !== 0)) return `模型 ${model} 的源视频时长模板无需配置输入 Token 参考价`;
            if (rates.some((rate) => rate.billingMultiplier !== rates[0].billingMultiplier)) return `模型 ${model} 的实际账单倍率必须一致`;
        }
        if (rule === "fal_actual_image") {
            if (rates.some((rate) => (rate.inputTokenCreditsPerMillion ?? 0) !== 0)) return `模型 ${model} 的 Fal 图片实际账单无需配置 Token 参考价`;
            if (rates.some((rate) => (rate.billingMultiplier ?? 1.5) !== (rates[0].billingMultiplier ?? 1.5))) return `模型 ${model} 的实际账单倍率必须一致`;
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
        ...(item.imagePricing !== undefined ? { imagePricing: item.imagePricing } : {}),
        ...(item.inputImageCredits !== undefined ? { inputImageCredits: Math.max(0, Number(item.inputImageCredits) || 0) } : {}),
        ...(item.inputVideoCreditsPerSecond !== undefined ? { inputVideoCreditsPerSecond: Math.max(0, Number(item.inputVideoCreditsPerSecond) || 0) } : {}),
        ...(item.billingMode === "fal_actual" ? { billingMode: "fal_actual" as const } : {}),
        ...(item.billingMode === "fal_actual" || item.billingRule ? {
            ...(item.billingMultiplier === undefined ? {} : { billingMultiplier: item.billingMultiplier }),
            ...(item.inputTokenCreditsPerMillion === undefined ? {} : { inputTokenCreditsPerMillion: Math.max(0, Number(item.inputTokenCreditsPerMillion) || 0) }),
        } : {}),
    }));
}
