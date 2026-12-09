package service

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

func validateSplitVideoModelCosts(costs []model.ModelCost, channels []model.ModelChannel) error {
	policies := map[string]model.VideoModelPolicy{}
	for _, channel := range channels {
		for name, policy := range channel.VideoPolicies {
			if IsSplitVideoPolicyMode(policy.Mode) {
				if err := validateSplitVideoPriceTiers(costs, name, policy); err != nil {
					return err
				}
				policies[name] = policy
			}
		}
	}
	for _, price := range costs {
		if price.InputVideoCreditsPerSecond != 0 && !IsSplitVideoPolicyMode(policies[price.Model].Mode) {
			return safeMessageError{message: fmt.Sprintf("模型 %s 需要启用输入与输出视频分开预扣的模板", price.Model)}
		}
	}
	return nil
}

func validateSplitVideoPriceTiers(costs []model.ModelCost, name string, policy model.VideoModelPolicy) error {
	prices := map[string]model.ModelCost{}
	for _, price := range costs {
		if price.Model != name || price.Resolution == "" {
			continue
		}
		prices[normalizeBillingResolution(price.Resolution)] = price
	}
	for _, tier := range policy.OfficialPricing.Resolutions {
		price := prices[normalizeBillingResolution(tier)]
		if price.BillingRule != model.BillingRuleFalActual || price.BillingMode != model.BillingRuleFalActual ||
			!validPricingMultiplier(price.BillingMultiplier) || !validVideoPolicyDuration(price.Credits) ||
			!validVideoPolicyDuration(price.InputVideoCreditsPerSecond) || price.InputTokenCreditsPerMillion != 0 {
			return safeMessageError{message: fmt.Sprintf("模型 %s 的 %s 档需要分别填写输入和输出视频预扣秒价，并选择官方实际账单计费", name, tier)}
		}
	}
	return nil
}

func PrepareSplitVideoBilling(ctx context.Context, channel model.ModelChannel, name string, prepared []byte, sourceSeconds, inputSeconds float64) (VideoBillingQuote, float64, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return VideoBillingQuote{}, 0, err
	}
	costs := normalizePublicSetting(settings.Public).ModelChannel.ModelCosts
	quote, outputSeconds, err := splitVideoBillingQuote(costs, channel, name, prepared, sourceSeconds, inputSeconds)
	if err != nil {
		return VideoBillingQuote{}, 0, err
	}
	if err := EnsureFalBillingAccess(ctx, channel); err != nil {
		return VideoBillingQuote{}, 0, err
	}
	return quote, outputSeconds, nil
}

func splitVideoBillingQuote(costs []model.ModelCost, channel model.ModelChannel, name string, prepared []byte, sourceSeconds, inputSeconds float64) (VideoBillingQuote, float64, error) {
	var quote VideoBillingQuote
	fail := func(message string) (VideoBillingQuote, float64, error) {
		return quote, 0, safeMessageError{message: message}
	}
	policy := channel.VideoPolicies[name]
	if !IsSplitVideoPolicyMode(policy.Mode) || validateVideoPolicy(channel, name, policy) != nil {
		return fail("请先配置输入和输出视频分开预扣的 Fal 视频模板")
	}
	if err := validateModelBillingRule(costs, name); err != nil {
		return quote, 0, err
	}
	if err := validateSplitVideoPriceTiers(costs, name, policy); err != nil {
		return quote, 0, err
	}
	entry, input, err := preparedVideoBillingInput(channel, name, prepared)
	if err != nil {
		return fail(err.Error())
	}
	resolution := normalizeBillingResolution(contractText(input[entry.Description.Bindings["resolution"].Name]))
	if !slices.ContainsFunc(policy.OfficialPricing.Resolutions, func(tier string) bool {
		return normalizeBillingResolution(tier) == resolution
	}) {
		return fail("所选分辨率未配置预扣档位")
	}
	if !finitePolicyNumber(inputSeconds, policy.VideoTotalSeconds) || !finitePolicyNumber(sourceSeconds, inputSeconds) ||
		(policy.SourceVideo != nil && sourceSeconds <= 0) {
		return fail("无法核对输入视频时长，尚未调用模型")
	}
	outputSeconds := sourceSeconds
	if policy.Mode != model.VideoPolicyModeEditVideo {
		raw := input[entry.Description.Bindings["duration"].Name]
		if raw == nil && policy.AutoOutputSeconds > 0 {
			outputSeconds = policy.AutoOutputSeconds
		} else {
			outputSeconds, _ = strconv.ParseFloat(contractText(raw), 64)
		}
	}
	if !validVideoPolicyDuration(outputSeconds) {
		return fail("请填写输出时长或配置自动时长预扣")
	}
	price := modelCostForResolution(costs, name, resolution)
	credits := normalizeCredits(outputSeconds*price.Credits + inputSeconds*price.InputVideoCreditsPerSecond)
	if credits <= 0 || math.IsInf(credits, 0) || math.IsNaN(credits) {
		return fail("预扣费用无法换算，请核对输入和输出视频秒价")
	}
	return VideoBillingQuote{
		Credits: credits, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual,
		BillingMultiplier: price.BillingMultiplier, BillingChannelFingerprint: FalBillingChannelFingerprint(channel, name),
	}, outputSeconds, nil
}
