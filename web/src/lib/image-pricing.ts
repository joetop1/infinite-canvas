import type { AdminBillingRule, AdminImageBillingRule, AdminModelCost } from "@/services/api/admin";

export function isImagePricingRule(rule?: AdminBillingRule | ""): rule is AdminImageBillingRule {
    return rule === "image_pixels" || rule === "image_pixels_with_references" || rule === "image_result_count";
}

export function imagePricingRuleForModel(costs?: AdminModelCost[], model?: string) {
    const rule = costs?.find((rate) => rate.model === model && rate.billingRule)?.billingRule;
    return isImagePricingRule(rule) ? rule : undefined;
}

export function imagePricingSummary(rule?: AdminImageBillingRule) {
    if (rule === "image_result_count") return "按上限预扣，按实际返回张数结算";
    if (rule === "image_pixels_with_references") return "按像素档位及参考图张数计费";
    return rule === "image_pixels" ? "按输出像素档位计费" : "";
}
