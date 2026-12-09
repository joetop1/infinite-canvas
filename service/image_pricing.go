package service

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

const (
	maxPricedImages          = 100
	maxImagePixels           = 1<<53 - 1
	imagePriceUnitsPerCredit = 10000
)

func IsImagePolicyBillingRule(rule string) bool {
	switch rule {
	case model.BillingRuleImagePixels, model.BillingRuleImagePixelsWithReferences, model.BillingRuleImageResultCount:
		return true
	}
	return false
}

func imagePricingPolicy(costs []model.ModelCost, name, rule string) (*model.ImagePricingPolicy, error) {
	var policy *model.ImagePricingPolicy
	for _, price := range costs {
		if price.Model != name {
			continue
		}
		if price.BillingRule != rule {
			return nil, fmt.Errorf("同一模型的价格行必须使用同一计费模板")
		}
		if strings.TrimSpace(price.Resolution) != "" {
			if price.ImagePricing != nil {
				return nil, fmt.Errorf("图片计费配置须填写在模型主行")
			}
			continue
		}
		if policy != nil || price.ImagePricing == nil {
			return nil, fmt.Errorf("请在唯一的模型主行填写图片计费配置")
		}
		policy = price.ImagePricing
	}
	if policy == nil || len(policy.Tiers) == 0 {
		return nil, fmt.Errorf("请设置至少一个图片像素面积档位")
	}
	seenPixels, seenSizes := map[int64]bool{}, map[string]bool{}
	for _, tier := range policy.Tiers {
		if tier.MaxPixels <= 0 || tier.MaxPixels > maxImagePixels || seenPixels[tier.MaxPixels] || !validImagePriceRate(tier.Credits) {
			return nil, fmt.Errorf("像素面积上限须为互不重复的正整数，单价须为有效正数且最多四位小数")
		}
		seenPixels[tier.MaxPixels] = true
		for _, size := range tier.Sizes {
			key := imagePricingSizeKey(size)
			if key == "" || key == "auto" || key == "adaptive" || seenSizes[key] {
				return nil, fmt.Errorf("官方尺寸枚举须明确且不能重复")
			}
			seenSizes[key] = true
		}
	}
	if key := imagePricingSizeKey(policy.DefaultSize); key != "" && !seenSizes[key] {
		return nil, fmt.Errorf("默认尺寸须对应已配置的官方尺寸枚举")
	}
	if rule == model.BillingRuleImagePixels && policy.InputImageCredits != 0 {
		return nil, fmt.Errorf("请清除文生图模板的参考图单价")
	}
	if rule != model.BillingRuleImagePixels && !validImagePriceRate(policy.InputImageCredits) {
		return nil, fmt.Errorf("请填写有效的参考图单价，最多四位小数")
	}
	if rule == model.BillingRuleImageResultCount {
		if policy.MaxOutputImages < 1 || policy.MaxOutputImages > maxPricedImages {
			return nil, fmt.Errorf("最大返回图片数须为 1 到 100，包含底图")
		}
	} else if policy.MaxOutputImages != 0 {
		return nil, fmt.Errorf("只有按实际返回图片结算的模板可以设置最大返回图片数")
	}
	return policy, nil
}

func imagePricingSizeKey(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func validImagePriceRate(rate float64) bool {
	units := rate * imagePriceUnitsPerCredit
	return rate > 0 && rate <= 1_000_000 && units >= 1 && math.Abs(units-math.Round(units)) < 0.00001
}

func validateImagePricingChannels(costs []model.ModelCost, channels []model.ModelChannel) error {
	for _, price := range costs {
		if price.ImagePricing == nil || !IsImagePolicyBillingRule(price.BillingRule) {
			continue
		}
		for _, channel := range channels {
			if channel.Enabled && slices.Contains(channel.Models, price.Model) && !usesImagePricing(channel) {
				return safeMessageError{message: fmt.Sprintf("模型 %s 的图片计费模板需要启用统一模型适配的 Fal 渠道", price.Model)}
			}
		}
	}
	return nil
}

func usesImagePricing(channel model.ModelChannel) bool {
	return IsFalChannel(channel) && channel.StrictContracts && strings.TrimSpace(channel.ParameterTranslation) == ""
}

// ImageBillingQuote snapshots the configured unit prices before the upstream call.
// Four-decimal unit prices are accumulated before rounding the transaction to cents.
type ImageBillingQuote struct {
	Reserve     float64
	maxOutputs  int
	outputUnits int64
	fixedUnits  int64
}

func (quote ImageBillingQuote) FinalCredits(outputCount int) (float64, error) {
	if outputCount < 1 || outputCount > quote.maxOutputs {
		return 0, fmt.Errorf("实际返回张数超出本次可结算范围")
	}
	units := quote.fixedUnits + int64(outputCount)*quote.outputUnits
	return float64((units+50)/100) / 100, nil
}

// ImagePolicyQuote applies the configured size default and return limit to the
// submitted Fal payload. Existing image rules continue to use ImageCredits.
func (billing RequestBilling) ImagePolicyQuote(channel model.ModelChannel, payload map[string]any) (ImageBillingQuote, error) {
	if !usesImagePricing(channel) {
		return ImageBillingQuote{}, fmt.Errorf("图片计费模板需要启用统一模型适配的 Fal 渠道")
	}
	if payload == nil {
		return ImageBillingQuote{}, fmt.Errorf("无法核对图片生成参数")
	}
	if _, upscale := channel.ImageUpscalePolicies[billing.name]; upscale && billing.Rule == model.BillingRulePerImage {
		return billing.imageUpscaleQuote(channel, payload)
	}
	policy, err := imagePricingPolicy(billing.costs, billing.name, billing.Rule)
	if err != nil {
		return ImageBillingQuote{}, err
	}
	entry := loadMediaContract(channel, billing.name)
	if entry.Description.Status != "ready" || entry.Description.Capability != "image" || entry.Schema == nil {
		return ImageBillingQuote{}, fmt.Errorf("请先同步模型规范并完成图片适配")
	}
	if payload["sync_mode"] == true {
		return ImageBillingQuote{}, fmt.Errorf("图片计费模板需要 Fal 返回图片链接")
	}
	bindings := entry.Description.Bindings
	sizeField := bindings["size"].Name
	if sizeField == "" {
		sizeField = bindings["resolution"].Name
	}
	size := payload[sizeField]
	preset, _ := size.(string)
	if defaultSize := strings.TrimSpace(policy.DefaultSize); sizeField != "" && defaultSize != "" && (size == nil || automaticImageSize(preset)) {
		sizeSchema := contractTypeSchema(entry.Properties[sizeField], "string", 0)
		if sizeSchema == nil {
			return ImageBillingQuote{}, fmt.Errorf("此模型不支持已配置的默认尺寸枚举")
		}
		size, err = castContractValue(defaultSize, contractField(sizeField, sizeSchema))
		if err != nil {
			return ImageBillingQuote{}, fmt.Errorf("默认图片尺寸无效：%w", err)
		}
		payload[sizeField] = size
	}
	if size == nil && bindings["width"].Name != "" && bindings["height"].Name != "" {
		size = map[string]any{"width": payload[bindings["width"].Name], "height": payload[bindings["height"].Name]}
	}
	rate, err := imagePricingRate(policy.Tiers, size)
	if err != nil {
		return ImageBillingQuote{}, err
	}
	refs := len(contractReferences(payload[bindings["images"].Name]))
	quote := ImageBillingQuote{maxOutputs: 1, outputUnits: imagePricingUnits(rate)}
	if billing.Rule == model.BillingRuleImageResultCount {
		if effectiveContractSchema(entry.Properties["max_images"], 0) == nil || refs != 1 {
			return ImageBillingQuote{}, fmt.Errorf("按实际返回图片结算需要一张输入图及官方最大返回张数字段")
		}
		quote.maxOutputs = policy.MaxOutputImages
		if current, ok := imagePricingInteger(payload["max_images"]); ok && current < int64(quote.maxOutputs) {
			quote.maxOutputs = int(current)
		}
		payload["max_images"] = float64(quote.maxOutputs)
		quote.fixedUnits = imagePricingUnits(policy.InputImageCredits)
	} else {
		if billing.Rule == model.BillingRuleImagePixelsWithReferences {
			if refs == 0 || refs > maxPricedImages {
				return ImageBillingQuote{}, fmt.Errorf("请提供有效的参考图片")
			}
			quote.outputUnits += int64(refs) * imagePricingUnits(policy.InputImageCredits)
		} else if refs != 0 {
			return ImageBillingQuote{}, fmt.Errorf("按像素面积计费的文生图模板不接收参考图")
		}
		if value := payload[bindings["count"].Name]; value != nil {
			n, ok := imagePricingInteger(value)
			if !ok || n > maxPricedImages {
				return ImageBillingQuote{}, fmt.Errorf("无法核对本次生成张数")
			}
			quote.maxOutputs = int(n)
		}
	}
	if err := entry.Schema.Validate(payload); err != nil {
		return ImageBillingQuote{}, fmt.Errorf("图片计费参数不符合官方规范：%s", contractValidationMessage(err))
	}
	quote.Reserve, err = quote.FinalCredits(quote.maxOutputs)
	if err == nil && quote.Reserve <= 0 {
		err = fmt.Errorf("本次预扣金额低于可计费精度")
	}
	return quote, err
}

func automaticImageSize(value string) bool {
	switch imagePricingSizeKey(value) {
	case "auto", "adaptive":
		return true
	}
	return false
}

func imagePricingRate(tiers []model.ImagePricingTier, size any) (float64, error) {
	if dims, ok := size.(map[string]any); ok {
		width, widthOK := imagePricingInteger(dims["width"])
		height, heightOK := imagePricingInteger(dims["height"])
		if !widthOK || !heightOK || width > maxImagePixels/height {
			return 0, fmt.Errorf("无法核对图片宽高")
		}
		area := width * height
		var match model.ImagePricingTier
		for _, tier := range tiers {
			if area <= tier.MaxPixels && (match.MaxPixels == 0 || tier.MaxPixels < match.MaxPixels) {
				match = tier
			}
		}
		if match.MaxPixels != 0 {
			return match.Credits, nil
		}
	} else if key := imagePricingSizeKey(contractText(size)); key != "" {
		for _, tier := range tiers {
			if slices.ContainsFunc(tier.Sizes, func(value string) bool { return imagePricingSizeKey(value) == key }) {
				return tier.Credits, nil
			}
		}
	}
	return 0, fmt.Errorf("当前图片尺寸未匹配计费档位，请选择已配置的尺寸")
}

func imagePricingInteger(value any) (int64, bool) {
	n, err := strconv.ParseFloat(contractText(value), 64)
	if err != nil || n < 1 || n > maxImagePixels || n != math.Trunc(n) {
		return 0, false
	}
	return int64(n), true
}

func imagePricingUnits(credits float64) int64 {
	return int64(math.Round(credits * imagePriceUnitsPerCredit))
}
