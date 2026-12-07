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
		if price.BillingMode != "fal_actual" || !supportsActualVideoBilling(name) && modelBillingRule(costs, name) != model.BillingRuleFalActual || !validPricingMultiplier(price.BillingMultiplier) {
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
		if price.BillingMode == "" {
			continue
		}
		if price.BillingMode != "fal_actual" || !supportsActualVideoBilling(price.Model) && modelBillingRule(costs, price.Model) != model.BillingRuleFalActual || !validPricingMultiplier(price.BillingMultiplier) {
			return safeMessageError{message: "官方账单计费的模型或倍率无效，请重新同步价格"}
		}
		inactiveDefault := price.BillingRule == model.BillingRuleFalActual && !supportsActualVideoBilling(price.Model) && price.Resolution == "" && modelHasResolutionPrices(costs, price.Model)
		if math.IsNaN(price.Credits) || math.IsInf(price.Credits, 0) || price.Credits < 0 || price.Credits == 0 && !inactiveDefault {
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

func videoBillingQuote(costs []model.ModelCost, channel model.ModelChannel, name, resolution string, seconds int, prepared []byte) (result VideoBillingQuote, resultErr error) {
	rule := modelBillingRule(costs, name)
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
	if rule := modelBillingRule(costs, name); rule != "" {
		if rule == model.BillingRuleFalActual {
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
