package service

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

var falSplitVideoRate = regexp.MustCompile(`^\$(` + videoTokenNumber + `)/sec (?:at|for) (` + videoTokenResolution + `)$`)
var falSplitVideoExample = regexp.MustCompile(
	`^(?:a \d+-second output with \d+ seconds of reference video costs|(?:editing a|extending a) \d+-second source (?:into a \d+-second output|by \d+ seconds) costs) \$` +
		videoTokenNumber + ` at ` + videoTokenResolution + `(?:, without additional reference video)?\.` +
		`(?: limited-time offer: get (\d+)% off this endpoint until ([a-z]+ \d{1,2}, \d{4} at \d{2}:\d{2} utc)\.)?$`,
)

func splitVideoPriceProposal(row OfficialPriceRow, policy model.VideoModelPolicy, entry *mediaContractEntry, api falUnitPrice, page falPricePage) []OfficialPriceRow {
	return splitVideoPriceProposalAt(row, policy, entry, api, page, time.Now())
}

func splitVideoPriceProposalAt(row OfficialPriceRow, policy model.VideoModelPolicy, entry *mediaContractEntry, api falUnitPrice, page falPricePage, at time.Time) []OfficialPriceRow {
	manual := func(reason string) []OfficialPriceRow {
		row.Reason = reason
		return []OfficialPriceRow{row}
	}
	if entry.Description.Mode != policy.Mode || !page.ScopedDetails || page.Endpoint != row.Model || api.EndpointID != row.Model ||
		api.Currency != "USD" || !falPerSecondUnit(api.Unit) || !falPerSecondUnit(page.Unit) ||
		api.Price == nil || page.Price == nil || !validOfficialPrice(*api.Price) || !validOfficialPrice(*page.Price) ||
		*api.Price <= 0 || *page.Price <= 0 {
		return manual("未核对到此端点的官方视频秒价，保留原价")
	}
	// The page's generic billing unit price does not describe either tier.
	// Reserve at the documented regular rates and settle any discount from the bill.
	text := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(page.Details, "**", "")), " "))
	outputClause, rest, hasOutput := strings.Cut(text, ". ")
	inputClause, example, hasInput := strings.Cut(rest, ". ")
	outputList, outputOK := strings.CutPrefix(outputClause, "generated video costs ")
	inputList, inputOK := strings.CutPrefix(inputClause, "input video is billed at the output resolution at ")
	match := falSplitVideoExample.FindStringSubmatch(example)
	if !hasOutput || !hasInput || !outputOK || !inputOK || match == nil {
		return manual("官方说明未明确匹配输入和输出视频分档秒价，保留原价")
	}
	const tolerance = 0.0000001
	if math.Abs(*api.Price-*page.Price) > tolerance {
		percent, percentErr := strconv.Atoi(match[1])
		expires, expiresErr := time.Parse("January 2, 2006 at 15:04 utc", match[2])
		if percentErr != nil || percent < 1 || percent > 99 || expiresErr != nil || !expires.After(at) ||
			math.Abs(*api.Price-*page.Price*(1-float64(percent)/100)) > tolerance {
			return manual("官方接口秒价与常规价或有效限时折扣不一致，保留原价")
		}
	}
	outputRates, inputRates := splitVideoRateTiers(outputList), splitVideoRateTiers(inputList)
	allowed := map[string]bool{}
	for _, value := range entry.Description.Bindings["resolution"].Values {
		allowed[normalizeBillingResolution(contractText(value))] = true
	}
	rows := make([]OfficialPriceRow, 0, len(policy.OfficialPricing.Resolutions))
	for _, tier := range policy.OfficialPricing.Resolutions {
		resolution := normalizeBillingResolution(tier)
		outputRate, inputRate := outputRates[resolution], inputRates[resolution]
		if !allowed[resolution] || outputRate <= 0 || inputRate <= 0 {
			return manual("已设分辨率缺少官方输入或输出视频秒价，保留原价")
		}
		item := row
		item.Resolution, item.USD, item.InputVideoUSDPerSecond, item.Unit = resolution, &outputRate, &inputRate, "seconds"
		item.CanApply, item.BillingMode, item.BillingRule = true, model.BillingRuleFalActual, model.BillingRuleFalActual
		rows = append(rows, item)
	}
	return rows
}

func splitVideoRateTiers(value string) map[string]float64 {
	tiers := map[string]float64{}
	for _, clause := range strings.Split(strings.ReplaceAll(value, ", and ", ", "), ", ") {
		match := falSplitVideoRate.FindStringSubmatch(clause)
		if match == nil {
			return nil
		}
		resolution := normalizeBillingResolution(match[2])
		price, err := strconv.ParseFloat(match[1], 64)
		if err != nil || !validOfficialPrice(price) || price <= 0 || tiers[resolution] != 0 {
			return nil
		}
		tiers[resolution] = price
	}
	return tiers
}
