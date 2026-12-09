package service

import (
	"fmt"
	"math"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

// Empty is deliberately the existing billing path, not an inferred template.
func modelBillingRule(costs []model.ModelCost, name string) string {
	for _, price := range costs {
		if price.Model == strings.TrimSpace(name) && price.BillingRule != "" {
			return price.BillingRule
		}
	}
	return ""
}

func validateModelBillingRules(costs []model.ModelCost) error {
	seen := map[string]bool{}
	for _, price := range costs {
		if !seen[price.Model] {
			seen[price.Model] = true
			if err := validateModelBillingRule(costs, price.Model); err != nil {
				return err
			}
		}
	}
	return nil
}

// Motion policies activate only the endpoint's default price. Stored tiers
// remain available if an administrator switches that model to another template.
func activeMotionVideoPrices(costs []model.ModelCost, channels []model.ModelChannel) []model.ModelCost {
	motion := map[string]bool{}
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		for name, policy := range channel.VideoPolicies {
			if policy.Mode == model.VideoPolicyModeMotionTransfer {
				motion[name] = true
			}
		}
	}
	if len(motion) == 0 {
		return costs
	}
	active := make([]model.ModelCost, 0, len(costs))
	for _, price := range costs {
		if !motion[price.Model] || strings.TrimSpace(price.Resolution) == "" {
			active = append(active, price)
		}
	}
	return active
}

func modelHasResolutionPrices(costs []model.ModelCost, name string) bool {
	for _, price := range costs {
		if price.Model == name && strings.TrimSpace(price.Resolution) != "" {
			return true
		}
	}
	return false
}

func normalizeBillingResolution(value string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), "p")
}

func validateModelBillingRule(costs []model.ModelCost, name string) error {
	rule := modelBillingRule(costs, name)
	if rule == "" {
		return nil
	}
	fail := func(reason string) error {
		return safeMessageError{message: fmt.Sprintf("模型 %s：%s", name, reason)}
	}
	if strings.TrimSpace(name) == "" {
		return fail("计费规则需要明确的模型名称")
	}
	if IsImagePolicyBillingRule(rule) {
		if _, err := imagePricingPolicy(costs, name, rule); err != nil {
			return fail(err.Error())
		}
		return nil
	}
	switch rule {
	case model.BillingRulePerRequest, model.BillingRulePerImage, model.BillingRulePerSecond, model.BillingRulePerSecondByResolution, model.BillingRulePerSecondPlusInputImage, model.BillingRuleFalActual, model.BillingRuleFalActualSourceVideo, model.BillingRuleFalActualImage:
	default:
		return fail("不支持此计费规则")
	}
	actualImage := rule == model.BillingRuleFalActualImage
	if (isFalActualBillingRule(rule) || actualImage) && strings.ContainsAny(name, "?#") {
		return fail("官方账单计费需要不带查询参数的完整模型端点")
	}
	if rule == model.BillingRuleFalActualSourceVideo && !IsSeedAudioVideoTranslation(name) {
		return fail("该端点尚未适配按源视频时长预扣")
	}
	hasTiers := modelHasResolutionPrices(costs, name)
	active, seen := 0, map[string]bool{}
	imageMultiplier := 0.0
	for _, price := range costs {
		if price.Model != name {
			continue
		}
		if price.BillingRule != rule {
			return fail("同一模型的所有价格档必须使用相同计费规则，不能与旧规则混用")
		}
		if math.IsNaN(price.Credits) || math.IsInf(price.Credits, 0) || price.Credits < 0 || math.IsNaN(price.InputImageCredits) || math.IsInf(price.InputImageCredits, 0) || price.InputImageCredits < 0 {
			return fail("价格必须为有限的非负数")
		}
		if actualImage {
			multiplier := falImageBillingMultiplier(price.BillingMultiplier)
			if price.BillingMode != model.BillingRuleFalActual || !validPricingMultiplier(multiplier) {
				return fail("图片实际账单需要 fal_actual 账单模式和有效售价倍率")
			}
			if imageMultiplier != 0 && multiplier != imageMultiplier {
				return fail("同一模型的账单售价倍率不一致")
			}
			imageMultiplier = multiplier
			if math.IsNaN(price.InputTokenCreditsPerMillion) || math.IsInf(price.InputTokenCreditsPerMillion, 0) || price.InputTokenCreditsPerMillion < 0 {
				return fail("输入 Token 参考价格无效")
			}
		} else if isFalActualBillingRule(rule) {
			if price.BillingMode != model.BillingRuleFalActual || !validPricingMultiplier(price.BillingMultiplier) || math.IsNaN(price.InputTokenCreditsPerMillion) || math.IsInf(price.InputTokenCreditsPerMillion, 0) || price.InputTokenCreditsPerMillion < 0 {
				return fail("官方账单规则需要 fal_actual 账单模式和有效售价倍率")
			}
			if rule == model.BillingRuleFalActualSourceVideo && price.InputTokenCreditsPerMillion != 0 {
				return fail("按源视频时长预扣不使用 Token 参考价")
			}
		} else if price.BillingMode != "" || price.BillingMultiplier != 0 || price.InputTokenCreditsPerMillion != 0 {
			return fail("切换固定计费规则时请清除官方账单模式、倍率和 Token 参考价")
		}
		if rule != model.BillingRulePerSecondPlusInputImage && price.InputImageCredits != 0 {
			return fail("只有秒数加输入图片规则可以设置输入图片单价")
		}
		resolution := normalizeBillingResolution(price.Resolution)
		used := true
		switch rule {
		case model.BillingRulePerRequest, model.BillingRulePerSecond:
			used = resolution == ""
		case model.BillingRuleFalActualSourceVideo:
			resolution = strings.TrimSpace(price.Resolution)
			used = resolution == ""
		case model.BillingRulePerSecondByResolution:
			used = resolution != ""
		case model.BillingRulePerSecondPlusInputImage:
			used = (resolution != "") == hasTiers
		case model.BillingRuleFalActual:
			// Reviewed Gemini quotes retain their existing default fallback. New
			// generic actual quotes with tiers require an exact output tier instead.
			used = supportsActualVideoBilling(name) || !hasTiers || resolution != ""
		}
		if !used {
			continue // Preserve inactive price rows when choosing a fixed template.
		}
		if seen[resolution] {
			return fail("生效价格档位重复，请保留每档一条价格")
		}
		seen[resolution], active = true, active+1
		if price.Credits <= 0 || normalizeCredits(price.Credits) <= 0 || math.IsInf(normalizeCredits(price.Credits), 0) {
			return fail("生效单价必须大于 0")
		}
		if rule == model.BillingRulePerSecondPlusInputImage && (price.InputImageCredits <= 0 || normalizeCredits(price.InputImageCredits) <= 0 || math.IsInf(normalizeCredits(price.InputImageCredits), 0)) {
			return fail("秒数加输入图片规则需要大于 0 的输入图片单价")
		}
	}
	if active == 0 {
		return fail("此计费规则没有可用价格档，请设置默认价或对应分辨率价格")
	}
	if isFalActualBillingRule(rule) {
		if _, err := actualVideoBillingMultiplier(costs, name); err != nil {
			return fail(err.Error())
		}
	}
	return nil
}

func isFalActualBillingRule(rule string) bool {
	return rule == model.BillingRuleFalActual || rule == model.BillingRuleFalActualSourceVideo
}
