package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

const geminiActualVideoModel = "google/gemini-omni-flash/v1.2/image-to-video"

func supportsActualVideoBilling(name string) bool {
	return name == geminiActualVideoModel || GeminiFamilyContractMode(name) != "" && !strings.ContainsAny(name, "?#")
}

func configuredActualVideoBilling(costs []model.ModelCost, name string) bool {
	rule := modelBillingRule(costs, name)
	if rule == model.BillingRuleFalActualImage {
		return false
	}
	return supportsActualVideoBilling(name) || rule == model.BillingRuleFalActual ||
		rule == model.BillingRuleFalActualSourceVideo && IsSeedAudioVideoTranslation(name)
}

type VideoBillingQuote struct {
	Credits                                             float64
	BillingRule, BillingMode, BillingChannelFingerprint string
	BillingMultiplier                                   float64
}

func actualVideoBillingMultiplier(costs []model.ModelCost, name string) (float64, error) {
	multiplier := 0.0
	for _, price := range costs {
		if price.Model != name || price.BillingMode == "" {
			continue
		}
		if price.BillingMode != "fal_actual" || !configuredActualVideoBilling(costs, name) || !validPricingMultiplier(price.BillingMultiplier) {
			return 0, fmt.Errorf("此模型的官方账单计费配置无效，请重新同步价格")
		}
		if multiplier != 0 && multiplier != price.BillingMultiplier {
			return 0, fmt.Errorf("同一模型的账单售价倍率不一致，请重新同步价格")
		}
		multiplier = price.BillingMultiplier
	}
	return multiplier, nil
}

// Only validated public pricing fields enter this user-facing error.
func validateActualVideoModelCosts(costs []model.ModelCost) error {
	for _, price := range costs {
		if price.BillingMode == "" || price.BillingRule == model.BillingRuleFalActualImage {
			continue
		}
		if price.BillingMode != "fal_actual" || !configuredActualVideoBilling(costs, price.Model) || !validPricingMultiplier(price.BillingMultiplier) {
			return safeMessageError{message: "官方账单计费的模型或倍率无效，请重新同步价格"}
		}
		inactiveDefault := price.BillingRule == model.BillingRuleFalActual && !supportsActualVideoBilling(price.Model) && price.Resolution == "" && modelHasResolutionPrices(costs, price.Model)
		inactiveTier := price.BillingRule == model.BillingRuleFalActualSourceVideo && strings.TrimSpace(price.Resolution) != ""
		if math.IsNaN(price.Credits) || math.IsInf(price.Credits, 0) || price.Credits < 0 || price.Credits == 0 && !inactiveDefault && !inactiveTier {
			resolution := price.Resolution
			if resolution == "" {
				resolution = "默认价"
			}
			return safeMessageError{message: fmt.Sprintf("模型 %s（%s）的预扣秒价必须大于 0，请删除未设置的价格档位或填写秒价", price.Model, resolution)}
		}
		if _, err := actualVideoBillingMultiplier(costs, price.Model); err != nil {
			return safeMessageError{message: err.Error()}
		}
	}
	return nil
}

func PrepareVideoBilling(ctx context.Context, channel model.ModelChannel, name, resolution string, seconds int, prepared []byte) (VideoBillingQuote, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return VideoBillingQuote{}, err
	}
	costs := normalizePublicSetting(settings.Public).ModelChannel.ModelCosts
	quote, err := videoBillingQuote(costs, channel, name, resolution, seconds, prepared)
	if err != nil {
		return VideoBillingQuote{}, err
	}
	if quote.BillingMode == "fal_actual" {
		if err := EnsureFalBillingAccess(ctx, channel); err != nil {
			return VideoBillingQuote{}, err
		}
	}
	return quote, nil
}

// PrepareMotionVideoBilling uses the server-measured duration of the exact
// driving file that will be submitted. The final charge uses the Fal bill.
func PrepareMotionVideoBilling(ctx context.Context, channel model.ModelChannel, name string, driverSeconds float64) (VideoBillingQuote, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return VideoBillingQuote{}, err
	}
	quote, err := motionVideoBillingQuote(normalizePublicSetting(settings.Public).ModelChannel.ModelCosts, channel, name, driverSeconds)
	if err != nil {
		return VideoBillingQuote{}, err
	}
	if err := EnsureFalBillingAccess(ctx, channel); err != nil {
		return VideoBillingQuote{}, err
	}
	return quote, nil
}

func motionVideoBillingQuote(costs []model.ModelCost, channel model.ModelChannel, name string, driverSeconds float64) (VideoBillingQuote, error) {
	policy := channel.VideoPolicies[name]
	if policy.Mode != model.VideoPolicyModeMotionTransfer {
		return VideoBillingQuote{}, safeMessageError{message: "请先配置角色图和驱动视频模板"}
	}
	if err := validateVideoPolicy(channel, name, policy); err != nil {
		return VideoBillingQuote{}, err
	}
	if !validVideoPolicyDuration(driverSeconds) || driverSeconds < policy.Videos.MinSeconds || driverSeconds > min(policy.Videos.MaxSeconds, policy.Videos.TotalSeconds) {
		return VideoBillingQuote{}, safeMessageError{message: "无法核对符合限制的驱动视频时长，尚未调用模型"}
	}
	seconds := driverSeconds
	if policy.PrechargeBasis == model.VideoPolicyPrechargeEstimatedOutput {
		// Short clips still need a positive reserve when a transition is trimmed.
		seconds = max(min(1, driverSeconds), seconds+policy.OutputDurationOffsetSeconds)
	}
	prices := activeMotionVideoPrices(costs, []model.ModelChannel{channel})
	if modelBillingRule(prices, name) != model.BillingRuleFalActual {
		return VideoBillingQuote{}, safeMessageError{message: "请先同步并保存该模型的官方账单计费价格"}
	}
	if err := validateModelBillingRule(prices, name); err != nil {
		return VideoBillingQuote{}, err
	}
	price := modelCostForResolution(prices, name, "")
	credits := normalizeCredits(price.Credits * seconds)
	if !validVideoPolicyDuration(credits) {
		return VideoBillingQuote{}, safeMessageError{message: "动作迁移预扣费用无法换算，请核对单价"}
	}
	return VideoBillingQuote{Credits: credits, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual,
		BillingMultiplier: price.BillingMultiplier, BillingChannelFingerprint: FalBillingChannelFingerprint(channel, name)}, nil
}

// PrepareSourceVideoBilling receives the duration of the verified source file.
// User-supplied duration fields and output options never enter this calculation.
func PrepareSourceVideoBilling(ctx context.Context, channel model.ModelChannel, name string, verifiedSourceSeconds float64) (VideoBillingQuote, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return VideoBillingQuote{}, err
	}
	quote, err := sourceVideoBillingQuote(normalizePublicSetting(settings.Public).ModelChannel.ModelCosts, channel, name, verifiedSourceSeconds)
	if err != nil {
		return VideoBillingQuote{}, err
	}
	if err := EnsureFalBillingAccess(ctx, channel); err != nil {
		return VideoBillingQuote{}, err
	}
	return quote, nil
}

func sourceVideoBillingQuote(costs []model.ModelCost, channel model.ModelChannel, name string, verifiedSourceSeconds float64) (VideoBillingQuote, error) {
	if !IsSeedAudioVideoTranslation(name) || !officialFalBillingChannel(channel) || strings.TrimSpace(channel.ParameterTranslation) != "" {
		return VideoBillingQuote{}, safeMessageError{message: "按源视频时长预扣仅支持已适配的 Fal 官方端点"}
	}
	if modelBillingRule(costs, name) != model.BillingRuleFalActualSourceVideo {
		return VideoBillingQuote{}, safeMessageError{message: "请先为此模型选择「源视频时长预扣 · 官方账单」并保存价格"}
	}
	if err := validateModelBillingRule(costs, name); err != nil {
		return VideoBillingQuote{}, err
	}
	if math.IsNaN(verifiedSourceSeconds) || math.IsInf(verifiedSourceSeconds, 0) || verifiedSourceSeconds <= 0 {
		return VideoBillingQuote{}, safeMessageError{message: "无法核对源视频的时长，尚未调用模型"}
	}
	for _, price := range costs {
		if price.Model != name || strings.TrimSpace(price.Resolution) != "" {
			continue
		}
		credits := normalizeCredits(price.Credits * verifiedSourceSeconds)
		if credits <= 0 || math.IsInf(credits, 0) {
			break
		}
		return VideoBillingQuote{
			Credits: credits, BillingRule: model.BillingRuleFalActualSourceVideo, BillingMode: model.BillingRuleFalActual,
			BillingMultiplier: price.BillingMultiplier, BillingChannelFingerprint: FalBillingChannelFingerprint(channel, name),
		}, nil
	}
	return VideoBillingQuote{}, safeMessageError{message: "源视频预扣费用无法换算，请核对单价"}
}

func videoBillingQuote(costs []model.ModelCost, channel model.ModelChannel, name, resolution string, seconds int, prepared []byte) (result VideoBillingQuote, resultErr error) {
	rule := modelBillingRule(costs, name)
	if IsSeedAudioVideoTranslation(name) || rule == model.BillingRuleFalActualSourceVideo {
		return VideoBillingQuote{}, safeMessageError{message: "请使用已适配的源视频时长核验及官方账单计费流程"}
	}
	if path := mediaContractModelID(channel, name); channel.VideoPolicies[path].OfficialPricing.Kind != "" {
		if path != name {
			return VideoBillingQuote{}, safeMessageError{message: "已配置视频规则的模型需要使用无参数覆写的完整端点"}
		}
		if channel.VideoPolicies[path].Mode == model.VideoPolicyModeMotionTransfer {
			return VideoBillingQuote{}, safeMessageError{message: "动作迁移须核验实际驱动视频后计算预扣"}
		}
		if IsSplitVideoPolicyMode(channel.VideoPolicies[path].Mode) {
			return VideoBillingQuote{}, safeMessageError{message: "须核验实际输入视频时长后计算预扣"}
		}
		if rule != model.BillingRuleFalActual {
			return VideoBillingQuote{}, safeMessageError{message: "请先同步并保存该模型的官方账单计费价格"}
		}
	}
	if rule != "" {
		defer func() {
			if resultErr != nil {
				if _, safe := resultErr.(interface{ SafeMessage() string }); !safe {
					resultErr = safeMessageError{message: resultErr.Error()}
				}
			}
		}()
		if err := validateModelBillingRule(costs, name); err != nil {
			return VideoBillingQuote{}, err
		}
		if rule != model.BillingRuleFalActual || !supportsActualVideoBilling(name) {
			return explicitVideoBillingQuote(costs, channel, name, rule, prepared)
		}
	}
	multiplier, err := actualVideoBillingMultiplier(costs, name)
	if err != nil {
		return VideoBillingQuote{}, err
	}
	if multiplier == 0 {
		if GeminiFamilyContractMode(name) != "" {
			return VideoBillingQuote{}, fmt.Errorf("请先同步并保存该模型的官方账单计费价格")
		}
		credits, err := videoModelCost(costs, channel, name, resolution, seconds, prepared)
		return VideoBillingQuote{Credits: credits}, err
	}
	if strings.TrimSpace(channel.ParameterTranslation) != "" {
		return VideoBillingQuote{}, fmt.Errorf("官方账单计费不支持自定义参数转译")
	}
	if !officialFalBillingChannel(channel) {
		return VideoBillingQuote{}, fmt.Errorf("官方账单计费仅支持 Fal 官方渠道")
	}
	var input map[string]any
	if json.Unmarshal(prepared, &input) != nil {
		return VideoBillingQuote{}, fmt.Errorf("无法核对实际提交的视频参数，尚未调用模型")
	}
	duration, resolution := 0.0, contractText(input["resolution"])
	if GeminiFamilyContractMode(name) != "" {
		if err := ValidateGeminiFamilyInput(name, input); err != nil {
			return VideoBillingQuote{}, err
		}
		mode := GeminiFamilyContractMode(name)
		if mode == "edit" || mode == "upscale" {
			duration = 15
		} else {
			duration, _ = strconv.ParseFloat(contractText(input["duration"]), 64)
		}
	} else {
		duration, _ = strconv.ParseFloat(contractText(input["duration"]), 64)
		if duration < 3 || duration > 15 || math.Trunc(duration) != duration || contractText(input["image_url"]) == "" {
			return VideoBillingQuote{}, fmt.Errorf("无法核对实际提交的视频时长或首帧，尚未调用模型")
		}
		if contractText(input["end_image_url"]) != "" && duration > 10 {
			return VideoBillingQuote{}, fmt.Errorf("使用结束帧时最长为 10 秒，请调整时长")
		}
		if resolution != "360p" && resolution != "720p" && resolution != "1080p" && resolution != "4k" {
			return VideoBillingQuote{}, fmt.Errorf("无法核对实际提交的视频分辨率，尚未调用模型")
		}
	}
	price := modelCostForResolution(costs, name, resolution)
	if price.Model == "" || price.Credits <= 0 {
		return VideoBillingQuote{}, fmt.Errorf("请先同步并设置该模型的预扣秒价")
	}
	return VideoBillingQuote{Credits: normalizeCredits(price.Credits * duration), BillingRule: rule, BillingMode: "fal_actual", BillingMultiplier: multiplier, BillingChannelFingerprint: FalBillingChannelFingerprint(channel, name)}, nil
}

func modelCostForResolution(costs []model.ModelCost, name, resolution string) model.ModelCost {
	name = strings.TrimSpace(name)
	resolution = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(resolution)), "p")
	var fallback model.ModelCost
	for _, item := range costs {
		if item.Model != name {
			continue
		}
		if item.Resolution == "" {
			fallback = item
			continue
		}
		if strings.TrimSuffix(strings.ToLower(strings.TrimSpace(item.Resolution)), "p") == resolution {
			return item
		}
	}
	return fallback
}

// Billing uses the prepared Fal payload so defaults and model-specific overrides
// cannot make the charged duration, resolution or image count differ from submission.
func VideoModelCost(channel model.ModelChannel, name, resolution string, seconds int, prepared []byte) (float64, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return 0, err
	}
	return videoModelCost(normalizePublicSetting(settings.Public).ModelChannel.ModelCosts, channel, name, resolution, seconds, prepared)
}

func videoModelCost(costs []model.ModelCost, channel model.ModelChannel, name, resolution string, seconds int, prepared []byte) (float64, error) {
	if IsSeedAudioVideoTranslation(name) {
		return 0, safeMessageError{message: "此模型需要使用已适配的源视频时长核验及官方账单计费流程"}
	}
	if rule := modelBillingRule(costs, name); rule != "" {
		if isFalActualBillingRule(rule) {
			return 0, safeMessageError{message: "该模型需要官方账单计费，请使用已适配的 Fal 渠道"}
		}
		quote, err := videoBillingQuote(costs, channel, name, resolution, seconds, prepared)
		return quote.Credits, err
	}
	if GeminiFamilyContractMode(name) != "" {
		return 0, fmt.Errorf("此 Gemini 端点需要已适配的 Fal 官方账单计费渠道")
	}
	if multiplier, err := actualVideoBillingMultiplier(costs, name); err != nil {
		return 0, err
	} else if multiplier > 0 {
		return 0, fmt.Errorf("该模型需要官方账单计费，请使用已适配的 Fal 渠道")
	}
	images := 0
	grokLite := name == "xai/grok-imagine-video/v1.5/lite/image-to-video" || name == "xai/grok-imagine-video/v1.5/lite/text-to-video"
	if !IsFalChannel(channel) || !grokLite || strings.TrimSpace(channel.ParameterTranslation) != "" {
		for _, price := range costs {
			if price.Model == name && price.InputImageCredits > 0 {
				return 0, fmt.Errorf("此渠道或模型的输入图片计费尚未适配，尚未调用模型")
			}
		}
	}
	if IsFalChannel(channel) && grokLite && strings.TrimSpace(channel.ParameterTranslation) == "" {
		var payload struct {
			Duration    float64           `json:"duration"`
			Resolution  string            `json:"resolution"`
			ImageURL    string            `json:"image_url"`
			EndImageURL string            `json:"end_image_url"`
			Keyframes   []json.RawMessage `json:"keyframes"`
		}
		if json.Unmarshal(prepared, &payload) != nil || payload.Duration < 1 || math.Trunc(payload.Duration) != payload.Duration || payload.Duration > 30 {
			return 0, fmt.Errorf("无法核对实际提交的视频时长，尚未调用模型")
		}
		if payload.Resolution != "480p" && payload.Resolution != "720p" && payload.Resolution != "1080p" {
			return 0, fmt.Errorf("无法核对实际提交的视频分辨率，尚未调用模型")
		}
		if payload.EndImageURL != "" || len(payload.Keyframes) > 0 {
			return 0, fmt.Errorf("Grok Lite 尚不支持结束帧或关键帧，请移除后重试")
		}
		if strings.HasSuffix(name, "/image-to-video") {
			if strings.TrimSpace(payload.ImageURL) == "" {
				return 0, fmt.Errorf("此模型需要一张输入图片，尚未调用模型")
			}
			images = 1
		} else if strings.TrimSpace(payload.ImageURL) != "" {
			return 0, fmt.Errorf("文生视频模型不支持输入图片")
		}
		resolution, seconds = payload.Resolution, int(payload.Duration)
	}
	price := modelCostForResolution(costs, name, resolution)
	return normalizeCredits(price.Credits*float64(seconds) + price.InputImageCredits*float64(images)), nil
}
