package service

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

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
