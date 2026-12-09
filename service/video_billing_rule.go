package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

var explicitVideoResolutionPattern = regexp.MustCompile(`(?i)^(?:[1-9][0-9]*(?:p|k)?|[1-9][0-9]*x[1-9][0-9]*)$`)

func explicitVideoBillingQuote(costs []model.ModelCost, channel model.ModelChannel, name, rule string, prepared []byte) (VideoBillingQuote, error) {
	quote := VideoBillingQuote{BillingRule: rule}
	if rule == model.BillingRuleFalActualImage {
		return quote, fmt.Errorf("图片实际账单计费不能用于视频生成")
	}
	if rule == model.BillingRulePerImage {
		return quote, fmt.Errorf("每张图片计费不能用于视频生成")
	}
	if rule == model.BillingRulePerRequest {
		price := modelCostForResolution(costs, name, "")
		quote.Credits = normalizeCredits(price.Credits)
		return quote, nil
	}
	entry, input, err := preparedVideoBillingInput(channel, name, prepared)
	if err != nil {
		return quote, err
	}
	durationField := entry.Description.Bindings["duration"]
	durationText := contractText(input[durationField.Name])
	duration, err := strconv.ParseFloat(durationText, 64)
	policy, configured := channel.VideoPolicies[name]
	if configured && rule == model.BillingRuleFalActual && durationText == "auto" && policy.AutoOutputSeconds > 0 {
		duration, err = policy.AutoOutputSeconds, nil
	}
	if durationField.Name == "" || err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return quote, fmt.Errorf("此计费规则需要可核对的实际输出秒数，尚未调用模型")
	}
	resolution := contractText(input[entry.Description.Bindings["resolution"].Name])
	byResolution := rule == model.BillingRulePerSecondByResolution || (rule == model.BillingRulePerSecondPlusInputImage || rule == model.BillingRuleFalActual) && modelHasResolutionPrices(costs, name)
	if configured {
		if err := validateVideoPolicy(channel, name, policy); err != nil {
			return quote, err
		}
		byResolution = true
		if !slices.ContainsFunc(policy.OfficialPricing.Resolutions, func(tier string) bool {
			return normalizeBillingResolution(tier) == normalizeBillingResolution(resolution)
		}) {
			return quote, fmt.Errorf("所选分辨率未配置官方预扣档位")
		}
		if count := len(contractReferences(input[entry.Description.Bindings["videos"].Name])); count > 0 {
			if policy.Videos == nil || count > policy.Videos.MaxItems {
				return quote, fmt.Errorf("参考视频超出已配置的素材限制")
			}
			// Reserve from the reviewed input limit. The source is checked before
			// submission and the final charge uses the complete Fal bill.
			duration += min(policy.Videos.TotalSeconds, float64(count)*policy.Videos.MaxSeconds)
			if policy.VideoInputMultiplier > 0 {
				duration *= policy.VideoInputMultiplier
			}
		}
	}
	if rule == model.BillingRuleFalActual {
		if strings.ContainsAny(name, "?#") {
			return quote, fmt.Errorf("官方账单计费需要完整且不带查询参数的官方模型端点")
		}
		if !officialFalBillingChannel(channel) {
			return quote, fmt.Errorf("官方账单计费仅支持 Fal 官方渠道")
		}
		if entry.Description.Bindings["resolution"].Name == "" || !explicitVideoResolutionPattern.MatchString(resolution) {
			return quote, fmt.Errorf("官方账单预扣需要明确的实际输出分辨率")
		}
	}
	var price model.ModelCost
	if byResolution {
		if resolution == "" {
			return quote, fmt.Errorf("分档计费需要可核对的实际输出分辨率")
		}
		for _, rate := range costs {
			if rate.Model == name && rate.Resolution != "" && normalizeBillingResolution(rate.Resolution) == normalizeBillingResolution(resolution) {
				price = rate
				break
			}
		}
	} else {
		price = modelCostForResolution(costs, name, "")
	}
	if price.Model == "" || price.Credits <= 0 {
		return quote, fmt.Errorf("此计费规则缺少实际输出档位的有效价格，请先设置后再生成")
	}
	credits := price.Credits * duration
	if rule == model.BillingRulePerSecondPlusInputImage {
		images, err := preparedBillingImageCount(entry, input)
		if err != nil {
			return quote, err
		}
		credits += price.InputImageCredits * float64(images)
	}
	if math.IsNaN(credits) || math.IsInf(credits, 0) || credits <= 0 || normalizeCredits(credits) <= 0 {
		return quote, fmt.Errorf("本次费用无法有效换算，请核对计费规则和单价")
	}
	quote.Credits = normalizeCredits(credits)
	if rule == model.BillingRuleFalActual {
		multiplier, err := actualVideoBillingMultiplier(costs, name)
		if err != nil {
			return quote, err
		}
		quote.BillingMode, quote.BillingMultiplier = model.BillingRuleFalActual, multiplier
		quote.BillingChannelFingerprint = FalBillingChannelFingerprint(channel, name)
	}
	return quote, nil
}

// Explicit count-based rules use only the same reviewed, validated provider body
// as submission; raw request seconds and model-query overrides cannot quote it.
func preparedVideoBillingInput(channel model.ModelChannel, name string, prepared []byte) (*mediaContractEntry, map[string]any, error) {
	if !channel.StrictContracts || !usesMediaContract(channel) || strings.TrimSpace(channel.ParameterTranslation) != "" {
		return nil, nil, fmt.Errorf("此计费规则需要启用统一模型适配，且不能与自定义参数转译混用")
	}
	entry := cachedMediaContract(channel, name)
	if entry == nil || entry.Description.Status != "ready" || entry.Description.Capability != "video" || entry.Schema == nil {
		return nil, nil, fmt.Errorf("此计费规则需要已审核的视频模型规范，请先同步规范")
	}
	input := map[string]any{}
	decoder := json.NewDecoder(bytes.NewReader(prepared))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		return nil, nil, fmt.Errorf("无法核对实际提交的视频参数，尚未调用模型")
	}
	if IsReplicateChannel(channel) {
		input, _ = input["input"].(map[string]any)
	}
	if input == nil {
		return nil, nil, fmt.Errorf("无法核对实际提交的视频参数，尚未调用模型")
	}
	if err := entry.Schema.Validate(input); err != nil {
		return nil, nil, fmt.Errorf("实际计费参数不符合官方规范：%s", contractValidationMessage(err))
	}
	return entry, input, nil
}

func preparedBillingImageCount(entry *mediaContractEntry, input map[string]any) (int, error) {
	seen, known := map[string]bool{}, map[string]bool{}
	for _, field := range entry.Description.Bindings {
		known[field.Name] = true
	}
	count, hasImages := 0, false
	for _, role := range []string{"images", "first_frame", "last_frame"} {
		field := entry.Description.Bindings[role]
		if field.Name == "" || seen[field.Name] {
			continue
		}
		hasImages, seen[field.Name] = true, true
		value := input[field.Name]
		if value == nil {
			continue
		}
		switch field.Type {
		case "array":
			items, ok := value.([]any)
			if !ok {
				return 0, fmt.Errorf("无法核对输入图片计费数量")
			}
			for _, item := range items {
				if text, ok := item.(string); !ok || strings.TrimSpace(text) == "" {
					return 0, fmt.Errorf("输入图片计费素材包含无效地址")
				}
			}
			count += len(items)
		case "string":
			text, ok := value.(string)
			if !ok {
				return 0, fmt.Errorf("无法核对输入图片计费数量")
			}
			if strings.TrimSpace(text) != "" {
				count++
			}
		default:
			return 0, fmt.Errorf("输入图片计费仅支持已审核的图片地址字段")
		}
	}
	if !hasImages {
		return 0, fmt.Errorf("此模型没有已审核的输入图片计费字段")
	}
	for key, value := range input {
		if known[key] || value == nil {
			continue
		}
		// Optional unbound structured/file context can contain more billable images.
		switch value := value.(type) {
		case []any:
			if len(value) == 0 {
				continue
			}
		case map[string]any:
			if len(value) == 0 {
				continue
			}
		case string:
			if !strings.HasPrefix(value, "https://") && !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "data:") {
				continue
			}
		default:
			continue
		}
		return 0, fmt.Errorf("请求包含尚未适配的素材字段 %s，无法完整核对输入图片费用", key)
	}
	return count, nil
}
