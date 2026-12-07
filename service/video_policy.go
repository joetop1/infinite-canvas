package service

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

var videoPolicyEndpoint = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*(/[a-zA-Z0-9][a-zA-Z0-9._-]*)+$`)

func validateVideoPolicy(channel model.ModelChannel, name string, policy model.VideoModelPolicy) error {
	fail := func(reason string) error {
		return safeMessageError{message: fmt.Sprintf("模型 %s 的视频规则：%s", name, reason)}
	}
	if !channel.StrictContracts || !officialFalBillingChannel(channel) || strings.TrimSpace(channel.ParameterTranslation) != "" {
		return fail("需要启用统一模型适配的 Fal 官方渠道")
	}
	if !videoPolicyEndpoint.MatchString(name) || IsSeedAudioVideoTranslation(name) || supportsActualVideoBilling(name) {
		return fail("请选择使用通用视频规范的完整模型端点")
	}
	if !finitePolicyNumber(policy.AutoOutputSeconds, 300) || policy.AutoOutputSeconds > 0 && policy.AutoOutputSeconds < 1 {
		return fail("自动时长预扣需为 1 到 300 秒")
	}
	if policy.VideoInputMultiplier != 0 && (policy.Videos == nil || !validPricingMultiplier(policy.VideoInputMultiplier)) {
		return fail("参考视频计费系数需要有效的参考视频限制和正数倍率")
	}
	for _, config := range []struct {
		label string
		limit *model.VideoPolicyMediaLimits
		timed bool
	}{{"参考图片", policy.Images, false}, {"参考视频", policy.Videos, true}, {"参考音频", policy.Audios, true}} {
		limit := config.limit
		if limit == nil {
			continue
		}
		if limit.MaxItems < 1 || limit.MaxItems > 20 || limit.MaxBytes < 1 || limit.MaxBytes > 200<<20 {
			return fail(config.label + "需要 1 到 20 份的数量上限及不超过 200 MiB 的单份体积上限")
		}
		if config.timed && (!finitePolicyNumber(limit.MinSeconds, 3600) || !finitePolicyNumber(limit.MaxSeconds, 3600) || !finitePolicyNumber(limit.TotalSeconds, 3600) || limit.MaxSeconds <= 0 || limit.MaxSeconds < limit.MinSeconds || limit.TotalSeconds < limit.MinSeconds || limit.TotalSeconds <= 0) {
			return fail(config.label + "的单份时长和总时长限制无效")
		}
		if !config.timed && (limit.MinSeconds != 0 || limit.MaxSeconds != 0 || limit.TotalSeconds != 0) {
			return fail(config.label + "无需时长限制")
		}
	}
	pricing := policy.OfficialPricing
	if pricing.Kind != model.VideoPriceMappingFalToken || len(pricing.Resolutions) == 0 || len(pricing.Resolutions) > 10 {
		return fail("请选择官方价格映射并填写 1 到 10 个分辨率档位")
	}
	seen := map[string]bool{}
	for _, resolution := range pricing.Resolutions {
		key := normalizeBillingResolution(resolution)
		if !explicitVideoResolutionPattern.MatchString(resolution) || seen[key] {
			return fail("官方价格档位无效或重复")
		}
		seen[key] = true
	}
	return nil
}

func finitePolicyNumber(value, max float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= max
}

func validateVideoChannelPolicies(channels []model.ModelChannel) error {
	for _, channel := range channels {
		for name, policy := range channel.VideoPolicies {
			if !slices.Contains(channel.Models, name) {
				return safeMessageError{message: fmt.Sprintf("模型 %s 不在配置其视频规则的渠道中", name)}
			}
			if err := validateVideoPolicy(channel, name, policy); err != nil {
				return err
			}
			if !channel.Enabled {
				continue
			}
			// Prices are shared across channels for the same model. All enabled
			// routes must use the same metering and limits for an opted-in model.
			for _, other := range channels {
				if other.Enabled && slices.Contains(other.Models, name) && !reflect.DeepEqual(other.VideoPolicies[name], policy) {
					return safeMessageError{message: fmt.Sprintf("模型 %s 在多个启用渠道中，需使用相同的视频规则", name)}
				}
			}
		}
	}
	return nil
}
