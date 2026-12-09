package service

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

func validateImageUpscalePolicy(channel model.ModelChannel, name string, policy model.ImageUpscalePolicy) error {
	if !channel.StrictContracts || !officialFalBillingChannel(channel) || strings.TrimSpace(channel.ParameterTranslation) != "" {
		return fmt.Errorf("图片放大需要启用统一模型适配的 Fal 官方渠道")
	}
	if !fullModelPolicyEndpoint.MatchString(name) {
		return fmt.Errorf("请选择不带额外参数的完整图片模型端点")
	}
	if _, ok := channel.VideoPolicies[name]; ok {
		return fmt.Errorf("图片放大不能与视频规则用于同一端点")
	}
	if policy.MaxInputImages < 1 || policy.MaxInputImages > maxPricedImages || len(policy.Resolutions) == 0 {
		return fmt.Errorf("请填写有效的输入图片数量和输出分辨率")
	}
	seen := map[string]bool{}
	for _, resolution := range policy.Resolutions {
		key := normalizeBillingResolution(resolution)
		if key == "" || seen[key] {
			return fmt.Errorf("输出分辨率不可为空或重复")
		}
		seen[key] = true
	}
	if !seen[normalizeBillingResolution(policy.DefaultResolution)] {
		return fmt.Errorf("默认分辨率必须是已允许的输出档位")
	}
	return nil
}

func validateImageUpscalePolicies(channels, saved []model.ModelChannel, costs []model.ModelCost) error {
	previous := make(map[string]model.ModelChannel, len(saved))
	for _, channel := range saved {
		previous[channel.ID] = channel
	}
	for _, channel := range channels {
		for name, policy := range channel.ImageUpscalePolicies {
			fail := func(reason string) error {
				return safeMessageError{message: fmt.Sprintf("模型 %s 的图片放大配置：%s", name, reason)}
			}
			if !slices.Contains(channel.Models, name) {
				return fail("模型不在该渠道中")
			}
			if err := validateImageUpscalePolicy(channel, name, policy); err != nil {
				return fail(err.Error())
			}
			if !channel.Enabled {
				continue
			}
			billing := RequestBilling{name: name, costs: costs, Rule: modelBillingRule(costs, name)}
			if err := billing.ValidateImageUpscaleBilling(channel); err != nil {
				return fail(err.Error())
			}
			old := previous[channel.ID]
			if !old.Enabled || !reflect.DeepEqual(old.ImageUpscalePolicies[name], policy) {
				entry := cachedMediaContract(channel, name)
				if entry == nil || entry.Description.Status != "ready" || entry.Description.Mode != model.MediaContractModeImageUpscale {
					return fail("请先同步并验证图片放大规范")
				}
			}
		}
	}
	return nil
}

func applyImageUpscalePolicy(entry *mediaContractEntry, policy model.ImageUpscalePolicy) error {
	contract := &entry.Description
	images, resolution := contract.Bindings["images"], contract.Bindings["resolution"]
	if contract.Capability != "image" || images.Name != "image_urls" || images.Type != "array" || !images.Required ||
		resolution.Name != "resolution" || resolution.Type != "string" || len(resolution.Values) == 0 ||
		contract.Bindings["prompt"].Required {
		return fmt.Errorf("官方规范须提供图像数组和分辨率档位，且无需提示词")
	}
	imageSchema := contractTypeSchema(entry.Properties[images.Name], "array", 0)
	// If the provider does not publish an array bound, require a single input.
	officialMax := images.MaxItems
	if officialMax == 0 {
		officialMax = 1
	}
	if imageSchema == nil || policy.MaxInputImages > officialMax || policy.MaxInputImages < imageSchema.MinItems {
		return fmt.Errorf("输入图片数量超出官方规范可用范围")
	}
	values := make([]any, 0, len(policy.Resolutions))
	for _, selected := range policy.Resolutions {
		value, err := castContractValue(selected, resolution)
		if err != nil {
			return fmt.Errorf("官方规范不支持已选的 %s 档位", selected)
		}
		values = append(values, value)
	}
	resolution.Values = values
	defaultValue, err := castContractValue(policy.DefaultResolution, resolution)
	if err != nil {
		return fmt.Errorf("请选择已核对的默认分辨率")
	}
	resolution.Default = defaultValue
	images.MaxItems = policy.MaxInputImages
	contract.Bindings = map[string]model.MediaContractField{"images": images, "resolution": resolution}
	if format := contractTypeSchema(entry.Properties["output_format"], "string", 0); format != nil && len(format.Enum) > 0 {
		contract.Bindings["output_format"] = contractField("output_format", format)
	}
	contract.Mode = model.MediaContractModeImageUpscale
	contract.MaxReferences = images.MaxItems
	return nil
}

func prepareImageUpscaleInput(entry *mediaContractEntry, body, out map[string]any) (map[string]any, error) {
	images := entry.Description.Bindings["images"]
	sources := contractReferences(body["image"])
	if len(sources) < 1 || len(sources) > images.MaxItems {
		return nil, fmt.Errorf("请提交 1 至 %d 张待放大的图片", images.MaxItems)
	}
	imageURLs := make([]any, len(sources))
	for i, source := range sources {
		imageURLs[i] = source
	}
	out[images.Name] = imageURLs
	delete(out, "prompt")
	resolution := entry.Description.Bindings["resolution"]
	requested := contractText(body["resolution_name"])
	if requested == "" {
		requested = contractText(resolution.Default)
	}
	selected, err := castContractValue(requested, resolution)
	if err != nil {
		return nil, fmt.Errorf("图片放大输出档位无效：%w", err)
	}
	out[resolution.Name] = selected
	if format, ok := entry.Description.Bindings["output_format"]; ok && contractText(body[format.Name]) != "" {
		value, err := castContractValue(body[format.Name], format)
		if err != nil {
			return nil, err
		}
		out[format.Name] = value
	}
	if err := entry.Schema.Validate(out); err != nil {
		return nil, fmt.Errorf("图片放大参数不符合官方规范：%s", contractValidationMessage(err))
	}
	return out, nil
}

func (billing RequestBilling) ValidateImageUpscaleBilling(channel model.ModelChannel) error {
	policy, configured := channel.ImageUpscalePolicies[billing.name]
	if !configured {
		return nil
	}
	if billing.Rule == model.BillingRulePerImage {
		for _, resolution := range policy.Resolutions {
			if !validImageUpscaleRate(billing.imageUpscaleRate(resolution)) {
				return fmt.Errorf("请设置 %s 图片放大的有效单价", resolution)
			}
		}
		return nil
	}
	if billing.Rule == model.BillingRulePerRequest && policy.MaxInputImages == 1 && len(policy.Resolutions) == 1 && validImageUpscaleRate(billing.Rate("")) {
		return nil
	}
	return fmt.Errorf("请配置图片放大的按输出图片价格，或在单图单档时配置按次价格")
}

func (billing RequestBilling) imageUpscaleQuote(channel model.ModelChannel, payload map[string]any) (ImageBillingQuote, error) {
	entry := loadMediaContract(channel, billing.name)
	if entry.Description.Status != "ready" || entry.Description.Mode != model.MediaContractModeImageUpscale {
		return ImageBillingQuote{}, fmt.Errorf("请先同步并验证图片放大规范")
	}
	images := entry.Description.Bindings["images"]
	count := len(contractReferences(payload[images.Name]))
	resolution := entry.Description.Bindings["resolution"]
	size := contractText(payload[resolution.Name])
	if count < 1 || count > images.MaxItems {
		return ImageBillingQuote{}, fmt.Errorf("无法核对本次图片放大张数")
	}
	if _, err := castContractValue(size, resolution); err != nil {
		return ImageBillingQuote{}, fmt.Errorf("无法核对本次图片放大分辨率")
	}
	rate := billing.imageUpscaleRate(size)
	if !validImageUpscaleRate(rate) {
		return ImageBillingQuote{}, fmt.Errorf("请设置 %s 图片放大的有效单价", size)
	}
	quote := ImageBillingQuote{maxOutputs: count, outputUnits: imagePricingUnits(rate)}
	credits, err := quote.FinalCredits(count)
	quote.Reserve = credits
	return quote, err
}

func (billing RequestBilling) imageUpscaleRate(resolution string) float64 {
	key := normalizeBillingResolution(resolution)
	for _, cost := range billing.costs {
		if cost.Model == billing.name && normalizeBillingResolution(cost.Resolution) == key {
			return cost.Credits
		}
	}
	return 0
}

func validImageUpscaleRate(rate float64) bool {
	return rate >= 0.005 && rate <= 1_000_000 && !math.IsNaN(rate)
}
