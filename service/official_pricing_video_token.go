package service

import (
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
)

const videoTokenResolution = `(?:[1-9]\d{2,3}p|[1248]k)`
const videoTokenNumber = `[0-9]+(?:\.[0-9]+)?`

var falVideoTokenTierPattern = regexp.MustCompile(`^for (` + videoTokenResolution + `), (?:your request will cost|you will be charged) roughly \$(` + videoTokenNumber + `) per second of generated video$`)
var falVideoTokenPricingPattern = regexp.MustCompile(
	`^(for .+?)\. your request will cost \$(` + videoTokenNumber + `) per (\d+|\d{1,3}(?:,\d{3})+) tokens\.` +
		` the number of tokens is roughly given by \(height of output video \* width of output video \* \(input video duration \+ output video duration\) \* 24\) / 1024\.` +
		`(?: if video inputs are provided the price is multiplied by (` + videoTokenNumber + `)\.` +
		` with video inputs and (` + videoTokenResolution + `) resolution, the price is roughly \$(` + videoTokenNumber + `) per second of generated video\.` +
		` with video references, you will be charged for both input and output videos\.)?$`,
)

func configuredVideoPriceProposal(channel model.ModelChannel, name string, policy model.VideoModelPolicy, entry *mediaContractEntry, api falUnitPrice, page falPricePage) []OfficialPriceRow {
	source := (&url.URL{Scheme: "https", Host: "fal.ai", Path: "/models/" + name}).String()
	row := OfficialPriceRow{Model: name, Source: source, Details: page.Details, Unit: page.Unit}
	manual := func(reason string) []OfficialPriceRow { row.Reason = reason; return []OfficialPriceRow{row} }
	if err := validateVideoPolicy(channel, name, policy); err != nil {
		return manual(err.Error())
	}
	if policy.Mode == model.VideoPolicyModeMotionTransfer {
		if entry == nil || entry.Description.Status != "ready" || entry.Description.Mode != model.VideoPolicyModeMotionTransfer {
			return manual("请先同步动作迁移模型的官方输入规范")
		}
		if !verifiedFalFlatSecondPrice(name, api, page) {
			return manual("官方接口和模型页未确认一致的固定秒价，保留原价")
		}
		row.USD, row.Unit, row.CanApply = api.Price, "seconds", true
		row.BillingMode, row.BillingRule = model.BillingRuleFalActual, model.BillingRuleFalActual
		row.PrechargeBasis = policy.PrechargeBasis
		return []OfficialPriceRow{row}
	}
	if entry == nil || entry.Description.Status != "ready" || entry.Description.Capability != "video" || entry.Description.Bindings["resolution"].Name == "" {
		return manual("请先同步此端点的官方视频规范，确认可用分辨率")
	}
	if IsSplitVideoPolicyMode(policy.Mode) {
		return splitVideoPriceProposal(row, policy, entry, api, page)
	}
	if !page.ScopedDetails || page.Endpoint != name || api.EndpointID != name || api.Currency != "USD" || api.Price == nil || page.Price == nil {
		return manual("未找到该端点可核对的官方视频 Token 价格，保留原价")
	}
	tiers := falVideoTokenPriceTiers(policy.VideoInputMultiplier, api, page)
	if len(tiers) == 0 {
		return manual("官方视频 Token 单位、费率或计费说明与已选映射不匹配，保留原价")
	}
	allowed := map[string]bool{}
	for _, resolution := range entry.Description.Bindings["resolution"].Values {
		allowed[normalizeBillingResolution(contractText(resolution))] = true
	}
	rows := make([]OfficialPriceRow, 0, len(policy.OfficialPricing.Resolutions))
	for _, value := range policy.OfficialPricing.Resolutions {
		resolution := normalizeBillingResolution(value)
		price, found := tiers[resolution]
		if !allowed[resolution] || !found {
			return manual("已设分辨率缺少官方规范或对应估算秒价，保留原价")
		}
		tier := row
		tier.Resolution, tier.USD, tier.Unit, tier.CanApply = resolution, &price, "seconds", true
		tier.BillingMode, tier.BillingRule = model.BillingRuleFalActual, model.BillingRuleFalActual
		rows = append(rows, tier)
	}
	return rows
}

// Fal omits a pricing override on models with the standard flat second rate.
// With an override, require the entire endpoint-scoped description to be flat.
var falFlatSecondPricePattern = regexp.MustCompile(`(?i)^(?:your request will cost|you will be charged|priced at|price:)\s*\$([0-9]+(?:\.[0-9]+)?)\s*(?:per second|/\s*sec(?:ond)?)(?: of (?:generated|output|driving|input) video)?\.?$`)

func verifiedFalFlatSecondPrice(name string, api falUnitPrice, page falPricePage) bool {
	if api.EndpointID != name || page.Endpoint != name || api.Currency != "USD" || api.Price == nil || page.Price == nil ||
		!falPerSecondUnit(api.Unit) || !falPerSecondUnit(page.Unit) || !validOfficialPrice(*api.Price) || !validOfficialPrice(*page.Price) ||
		*api.Price <= 0 || math.Abs(*api.Price-*page.Price) > 0.0000001 {
		return false
	}
	if page.Details == "" {
		return true
	}
	if !page.ScopedDetails {
		return false
	}
	description := strings.Join(strings.Fields(strings.ReplaceAll(page.Details, "**", "")), " ")
	match := falFlatSecondPricePattern.FindStringSubmatch(description)
	if match == nil {
		return false
	}
	price, err := strconv.ParseFloat(match[1], 64)
	return err == nil && math.Abs(*api.Price-price) <= 0.0000001
}

func falPerSecondUnit(unit string) bool {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "second", "seconds", "video_second", "video_seconds":
		return true
	}
	return false
}

func falVideoTokenPriceTiers(videoInputMultiplier float64, api falUnitPrice, page falPricePage) map[string]float64 {
	// Remove Markdown emphasis but retain multiplication in the formula.
	text := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(page.Details, "**", "")), " "))
	match := falVideoTokenPricingPattern.FindStringSubmatch(text)
	if match == nil {
		return nil
	}
	tokenPrice, err := strconv.ParseFloat(match[2], 64)
	unit := strings.ReplaceAll(match[3], ",", "") + " tokens"
	if err != nil || !validOfficialPrice(tokenPrice) || tokenPrice <= 0 ||
		!validOfficialPrice(*api.Price) || !validOfficialPrice(*page.Price) ||
		falVideoTokenUnit(api.Unit) != unit || falVideoTokenUnit(page.Unit) != unit ||
		math.Abs(*api.Price-tokenPrice) > 0.0000001 || math.Abs(*page.Price-tokenPrice) > 0.0000001 {
		return nil
	}
	tiers := map[string]float64{}
	heading := strings.ReplaceAll(match[1], ", and for ", ", for ")
	for _, clause := range strings.Split(strings.TrimPrefix(heading, "for "), ", for ") {
		tier := falVideoTokenTierPattern.FindStringSubmatch("for " + clause)
		if tier == nil {
			return nil
		}
		resolution := normalizeBillingResolution(tier[1])
		price, err := strconv.ParseFloat(tier[2], 64)
		if err != nil || !validOfficialPrice(price) || price <= 0 || tiers[resolution] != 0 {
			return nil
		}
		tiers[resolution] = price
	}
	if match[4] != "" {
		factor, factorErr := strconv.ParseFloat(match[4], 64)
		example, priceErr := strconv.ParseFloat(match[6], 64)
		expected := tiers[normalizeBillingResolution(match[5])] * factor
		if factorErr != nil || priceErr != nil || !validOfficialPrice(example) || example <= 0 ||
			factor <= 0 || math.Abs(factor-videoInputMultiplier) > 0.0000001 || expected <= 0 ||
			math.Abs(example-expected) > math.Max(0.00005, expected*0.001) {
			return nil
		}
	} else if videoInputMultiplier != 0 && videoInputMultiplier != 1 {
		return nil
	}
	return tiers
}

func falVideoTokenUnit(unit string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(strings.ToLower(unit), ",", "")), " ")
}
