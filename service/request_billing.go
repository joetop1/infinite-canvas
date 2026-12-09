package service

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

// RequestBilling keeps the rule and prices from the same settings read.
type RequestBilling struct {
	name  string
	costs []model.ModelCost
	Rule  string
}

func LoadRequestBilling(name string) (RequestBilling, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return RequestBilling{}, err
	}
	costs := normalizePublicSetting(settings.Public).ModelChannel.ModelCosts
	name = strings.TrimSpace(name)
	if index := strings.IndexAny(name, "?#"); index >= 0 && modelBillingRule(costs, name[:index]) == model.BillingRuleFalActualImage {
		return RequestBilling{}, safeMessageError{message: "图片实际账单计费需要使用不带参数覆写的官方模型端点"}
	}
	return RequestBilling{name: name, costs: costs, Rule: modelBillingRule(costs, name)}, nil
}

func (billing RequestBilling) Rate(resolution string) float64 {
	return modelCostForResolution(billing.costs, billing.name, resolution).Credits
}

func (billing RequestBilling) Validate() error {
	return validateModelBillingRule(billing.costs, billing.name)
}

func (billing RequestBilling) ImageCredits(channel model.ModelChannel, payload map[string]any) (float64, error) {
	countFields := []string{"n", "num_images", "num_outputs"}
	resolutionFields := []string{"resolution_name", "resolution", "image_resolution", "size"}
	if channel.StrictContracts || IsFalNanoBanana21Edit(channel, billing.name) {
		contract := loadMediaContract(channel, billing.name).Description
		if contract.Status != "ready" || contract.Capability != "image" {
			return 0, fmt.Errorf("按张计费需要已适配的图片规范")
		}
		countFields = []string{contract.Bindings["count"].Name}
		resolutionFields = []string{contract.Bindings["resolution"].Name, contract.Bindings["size"].Name}
	}
	count := 0.0
	for _, field := range countFields {
		value, exists := payload[field]
		if field == "" || !exists {
			continue
		}
		number, err := strconv.ParseFloat(contractText(value), 64)
		if err != nil || !validImageBillingCount(number) || (count != 0 && count != number) {
			return 0, fmt.Errorf("无法核对图片生成张数")
		}
		count = number
	}
	if count == 0 {
		count = 1
	}
	var resolution string
	for _, field := range resolutionFields {
		if field == "" {
			continue
		}
		switch value := payload[field].(type) {
		case string, float64:
			resolution = contractText(value)
		}
		if resolution != "" {
			break
		}
	}
	credits := normalizeCredits(billing.Rate(resolution) * count)
	if credits <= 0 || math.IsInf(credits, 0) {
		return 0, fmt.Errorf("该出图规格没有有效的算力点单价，请联系管理员设置")
	}
	return credits, nil
}

func validImageBillingCount(count float64) bool {
	return count >= 1 && count <= 9007199254740991 && math.Trunc(count) == count
}
