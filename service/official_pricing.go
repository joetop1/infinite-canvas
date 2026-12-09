package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

type OfficialPriceRow struct {
	Model                   string   `json:"model"`
	Resolution              string   `json:"resolution"`
	USD                     *float64 `json:"usd,omitempty"`
	InputImageUSD           *float64 `json:"inputImageUsd,omitempty"`
	InputVideoUSDPerSecond  *float64 `json:"inputVideoUsdPerSecond,omitempty"`
	BillingRule             string   `json:"billingRule,omitempty"`
	BillingMode             string   `json:"billingMode,omitempty"`
	PrechargeBasis          string   `json:"prechargeBasis,omitempty"`
	InputTokenUSDPerMillion *float64 `json:"inputTokenUsdPerMillion,omitempty"`
	Unit                    string   `json:"unit"`
	CanApply                bool     `json:"canApply"`
	Reason                  string   `json:"reason,omitempty"`
	Details                 string   `json:"details,omitempty"`
	Source                  string   `json:"source"`
}
type falUnitPrice struct {
	EndpointID string   `json:"endpoint_id"`
	Price      *float64 `json:"unit_price"`
	Unit       string   `json:"unit"`
	Currency   string   `json:"currency"`
}
type falPricePage struct {
	Details       string
	ScopedDetails bool
	Endpoint      string   `json:"endpoint"`
	Unit          string   `json:"billing_unit"`
	Price         *float64 `json:"price"`
}

var priceModelObjectPattern = regexp.MustCompile(`\{\s*"id"\s*:`)
var priceInfoPattern = regexp.MustCompile(`"pricingInfoOverride":("(?:\\.|[^"\\])*")`)
var priceBillingPattern = regexp.MustCompile(`"publicEndpointBilling":(\{[^{}]*\})`)
var priceTierPattern = regexp.MustCompile(`(?i)\$\s*([0-9]+(?:\.[0-9]+)?)\s*(?:/s\s*)?(?:(?:per second|for|at)\s*){0,2}(\d{3,4}p|[1248]k)\b`)
var grokLiteImagePricePattern = regexp.MustCompile(`(?i)^Priced per second of output video and per input image, by resolution:\s*480p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*720p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*1080p at \$([0-9]+(?:\.[0-9]+)?)/sec\.\s*Each input image costs \$([0-9]+(?:\.[0-9]+)?)\.(?:\s*A ([0-9]+(?:\.[0-9]+)?)-second clip with one input image costs \$([0-9]+(?:\.[0-9]+)?) at 480p,\s*\$([0-9]+(?:\.[0-9]+)?) at 720p,\s*or \$([0-9]+(?:\.[0-9]+)?) at 1080p\.)?$`)
var grokLiteTextPricePattern = regexp.MustCompile(`(?i)^Priced per second of output video, by resolution:\s*480p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*720p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*1080p at \$([0-9]+(?:\.[0-9]+)?)/sec\.(?:\s*A ([0-9]+(?:\.[0-9]+)?)-second 480p clip costs \$([0-9]+(?:\.[0-9]+)?);\s*720p costs \$([0-9]+(?:\.[0-9]+)?);\s*1080p costs \$([0-9]+(?:\.[0-9]+)?)\.)?$`)
var inputImagePricePattern = regexp.MustCompile(`(?i)(?:input|reference)\s+images?|(?:per|each)\s+image`)
var geminiActualPricePattern = regexp.MustCompile(`(?i)^Billing is calculated per second of output video, by resolution\. For 360p, your request will cost \$([0-9]+(?:\.[0-9]+)?) per second; for 720p, \$([0-9]+(?:\.[0-9]+)?) per second; for 1080p, \$([0-9]+(?:\.[0-9]+)?) per second; and for 4K, \$([0-9]+(?:\.[0-9]+)?) per second\. Native audio is included, and the input images are not billed\. A ([0-9]+(?:\.[0-9]+)?)-second 720p clip costs about \$([0-9]+(?:\.[0-9]+)?), and the same clip at 1080p costs about \$([0-9]+(?:\.[0-9]+)?)\. You will also be charged for input tokens at a rate of \$([0-9]+(?:\.[0-9]+)?) per million tokens \(tokens of text / image / video\)\.$`)
var seedTranslationMinutePricePattern = regexp.MustCompile(`(?i)^Video translation costs \$([0-9]+(?:\.[0-9]+)?) per minute\. A 1-minute video costs \$([0-9]+(?:\.[0-9]+)?)\.$`)
var complexPricePattern = regexp.MustCompile(`(?i)token|megapixel|/mp\b|gpu|compute|discount|promotion|\boff\b|regular rates|resume|additional|extra|input video|reference token|with audio|without audio|audio enabled|voice control|double|draft|november|october|december|\bnov\b|\bdec\b`)

func validPricingMultiplier(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value > 0 && value <= 1000
}

func AdminChannelPrices(ctx context.Context, index *int, channel model.ModelChannel) ([]OfficialPriceRow, error) {
	channel, err := resolveAdminChannel(index, channel)
	if err != nil {
		return nil, err
	}
	if !IsFalChannel(channel) {
		return nil, safeMessageError{message: "目前仅支持 Fal 官方价格同步"}
	}
	if len(channel.Models) == 0 || len(channel.Models) > 10 {
		return nil, safeMessageError{message: "每次请选择 1 到 10 个模型"}
	}
	names := uniqueSortedModels(channel.Models)
	values := url.Values{"endpoint_id": names}
	priceCtx, cancelPrice := context.WithTimeout(ctx, 20*time.Second)
	req, _ := http.NewRequestWithContext(priceCtx, http.MethodGet, "https://api.fal.ai/v1/models/pricing?"+values.Encode(), nil)
	req.Header.Set("Authorization", FalAuthorizationHeader(channel.APIKey))
	data, err := readOfficialPriceResponse(req, 1<<20, true)
	cancelPrice()
	if err != nil {
		return nil, err
	}
	var payload struct {
		Prices  []falUnitPrice `json:"prices"`
		HasMore bool           `json:"has_more"`
	}
	if json.Unmarshal(data, &payload) != nil || payload.HasMore {
		return nil, safeMessageError{message: "Fal 官方价格返回不完整，请缩小同步范围重试"}
	}
	prices := map[string]falUnitPrice{}
	for _, price := range payload.Prices {
		prices[price.EndpointID] = price
	}
	rows := make([][]OfficialPriceRow, len(names))
	var workers sync.WaitGroup
	slots := make(chan struct{}, 3)
	for i, name := range names {
		workers.Add(1)
		go func(i int, name string) {
			defer workers.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			source := (&url.URL{Scheme: "https", Host: "fal.ai", Path: "/models/" + name}).String()
			manual := []OfficialPriceRow{{Model: name, Source: source, Reason: "官方资料暂时无法读取，保留原价"}}
			callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			request, _ := http.NewRequestWithContext(callCtx, http.MethodGet, source, nil)
			body, err := readOfficialPriceResponse(request, 4<<20, false)
			if err != nil {
				rows[i] = manual
				return
			}
			page, err := parseFalPricePage(body, name)
			if err != nil {
				rows[i] = manual
				return
			}
			rows[i] = officialPriceProposalForChannel(channel, name, prices[name], page)
			for _, row := range rows[i] {
				if row.BillingMode == "fal_actual" && row.CanApply {
					rows[i] = officialPriceBillingAccess(rows[i], EnsureFalBillingAccess(callCtx, channel))
					break
				}
			}
		}(i, name)
	}
	workers.Wait()
	result := []OfficialPriceRow{}
	for _, batch := range rows {
		result = append(result, batch...)
	}
	return result, nil
}

// Reuse only the server-reviewed cache; pricing preview never fetches a schema.
func officialPriceProposalForChannel(channel model.ModelChannel, name string, api falUnitPrice, page falPricePage) []OfficialPriceRow {
	entry := cachedMediaContract(channel, name)
	if policy, configured := channel.VideoPolicies[name]; configured {
		return configuredVideoPriceProposal(channel, name, policy, entry, api, page)
	}
	capability, defaultResolution := channel.ModelCapabilities[name], ""
	var resolutions []any
	if entry != nil && entry.Description.Status == "ready" {
		contract := entry.Description
		if contract.Capability == "image" || contract.Capability == "video" {
			capability = contract.Capability
		}
		defaultResolution = contractText(contract.Bindings["resolution"].Default)
		if contract.Capability == "video" {
			resolutions = contract.Bindings["resolution"].Values
		}
	}
	if capability == "" {
		if isVideoModelName(name) {
			capability = "video"
		} else if isImageModelName(name) {
			capability = "image"
		}
	}
	rows := officialPriceProposal(name, capability, defaultResolution, api, page)
	normalize := func(value string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), "p") }
	allowed := map[string]bool{}
	for _, value := range resolutions {
		switch value.(type) {
		case string, json.Number, float64, int:
		default:
			continue
		}
		if resolution := normalize(contractText(value)); resolution != "" {
			allowed[resolution] = true
		}
	}
	if len(allowed) == 0 {
		return rows
	}
	filtered := make([]OfficialPriceRow, 0, len(rows))
	for _, row := range rows {
		if row.Resolution == "" {
			if row.CanApply && defaultResolution != "" && !allowed[normalize(defaultResolution)] {
				row.USD, row.CanApply = nil, false
				row.Reason = "默认分辨率不在已审核输出选项中，默认价保留"
			}
		} else if !allowed[normalize(row.Resolution)] {
			continue
		}
		filtered = append(filtered, row)
	}
	return filtered
}

func officialPriceBillingAccess(rows []OfficialPriceRow, err error) []OfficialPriceRow {
	if err != nil {
		for i := range rows {
			if rows[i].BillingMode == "fal_actual" {
				rows[i].CanApply = false
				rows[i].Reason = "官方账单读取权限未验证，无法启用实际成本结算；请配置同时具备模型调用和 BILLING 账单读取权限的 Fal 密钥后重试，保留原价"
			}
		}
	}
	return rows
}

func readOfficialPriceResponse(request *http.Request, limit int64, retryRateLimit bool) ([]byte, error) {
	backoff := [...]time.Duration{3 * time.Second, 8 * time.Second}
	for attempt := 0; ; attempt++ {
		response, err := SafeProxyHTTPClient().Do(request)
		if err != nil {
			return nil, safeMessageError{message: "Fal 官方价格服务暂时无法连接，请稍后重试"}
		}
		if response.StatusCode == http.StatusTooManyRequests {
			_ = response.Body.Close()
			if retryRateLimit && attempt < len(backoff) {
				delay := falPriceRetryDelay(response.Header.Get("Retry-After"), time.Now(), backoff[attempt])
				if waitForFalPriceRetry(request.Context(), delay) {
					continue
				}
			}
			return nil, safeMessageError{message: "Fal 官方价格查询限流（HTTP 429），请稍后重试"}
		}
		defer response.Body.Close()
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return nil, safeMessageError{message: fmt.Sprintf("Fal 官方价格服务返回 HTTP %d，请检查渠道密钥和权限", response.StatusCode)}
		}
		if response.StatusCode != http.StatusOK {
			return nil, safeMessageError{message: fmt.Sprintf("Fal 官方价格服务返回 HTTP %d，请稍后重试", response.StatusCode)}
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
		if err != nil || int64(len(data)) > limit {
			return nil, safeMessageError{message: "Fal 官方价格资料读取不完整或过大，请稍后重试"}
		}
		return data, nil
	}
}

func falPriceRetryDelay(value string, now time.Time, fallback time.Duration) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if value != "" && strings.Trim(value, "0123456789") == "" {
		return time.Duration(math.MaxInt64)
	}
	if until, err := http.ParseTime(value); err == nil {
		return max(0, until.Sub(now))
	}
	return fallback
}

func waitForFalPriceRetry(ctx context.Context, delay time.Duration) bool {
	if deadline, ok := ctx.Deadline(); ok && delay >= time.Until(deadline) {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// Decode the site's serialized data as JSON; never execute page scripts.
func parseFalPricePage(html []byte, name string) (falPricePage, error) {
	result := falPricePage{}
	scoped, fallback := map[string]bool{}, map[string]bool{}
	var stream strings.Builder
	for _, part := range bytes.Split(html, []byte("self.__next_f.push("))[1:] {
		var frame []json.RawMessage
		if json.NewDecoder(bytes.NewReader(part)).Decode(&frame) != nil || len(frame) < 2 {
			continue
		}
		var chunk string
		if json.Unmarshal(frame[1], &chunk) != nil {
			continue
		}
		stream.WriteString(chunk)
		for _, match := range priceInfoPattern.FindAllStringSubmatch(chunk, -1) {
			var details string
			if json.Unmarshal([]byte(match[1]), &details) == nil && details != "" {
				fallback[details] = true
			}
		}
		for _, match := range priceBillingPattern.FindAllStringSubmatch(chunk, -1) {
			var billing falPricePage
			if json.Unmarshal([]byte(match[1]), &billing) == nil && billing.Endpoint == name {
				result.Endpoint = billing.Endpoint
				result.Unit = billing.Unit
				result.Price = billing.Price
			}
		}
	}
	// RSC text records can precede JSON records without a newline. Decode only model
	// objects with their own exact ID and URL rather than another variant's price.
	serialized := stream.String()
	for _, index := range priceModelObjectPattern.FindAllStringIndex(serialized, -1) {
		var item struct {
			ID      string `json:"id"`
			URL     string `json:"modelUrl"`
			Details string `json:"pricingInfoOverride"`
		}
		if json.NewDecoder(strings.NewReader(serialized[index[0]:])).Decode(&item) == nil && item.ID == name && item.URL == "https://fal.run/"+name && item.Details != "" {
			scoped[item.Details] = true
		}
	}
	result.ScopedDetails = len(scoped) != 0
	if !result.ScopedDetails {
		scoped = fallback
	}
	if len(scoped) > 1 {
		return result, fmt.Errorf("页面含多组计费说明，需人工核对")
	}
	for details := range scoped {
		result.Details = details
	}
	if result.Endpoint != name || result.Price == nil {
		return result, fmt.Errorf("未找到该模型的官方计费资料")
	}
	return result, nil
}

func officialPriceProposal(name, capability, defaultResolution string, api falUnitPrice, page falPricePage) []OfficialPriceRow {
	source := (&url.URL{Scheme: "https", Host: "fal.ai", Path: "/models/" + name}).String()
	row := OfficialPriceRow{Model: name, Source: source, Details: page.Details, Unit: page.Unit}
	manual := func(reason string) []OfficialPriceRow { row.Reason = reason; return []OfficialPriceRow{row} }
	if name == nanoBanana21Edit {
		return manual("Fal 按实际输入、输出及思考 Token 收费，暂无固定每张官方单价。请手动设置站内售价")
	}
	if api.Price == nil || api.Currency != "USD" || api.Price != nil && (!validOfficialPrice(*api.Price) || page.Price == nil || !validOfficialPrice(*page.Price)) {
		return manual("缺少有效 USD 官方单价，保留原价")
	}
	if IsSeedAudioVideoTranslation(name) {
		return seedTranslationPriceProposal(row, capability, api, page)
	}
	if math.Abs(*api.Price-*page.Price) > 0.0000001 {
		return manual("官方接口与公开页面基础价不同，需人工核对优惠或账号专属价格")
	}
	if strings.TrimSpace(page.Details) == "" {
		return manual("缺少可核对的官方计费说明，保留原价")
	}
	unit := strings.ToLower(strings.TrimSpace(page.Unit))
	apiUnit := strings.ToLower(strings.TrimSpace(api.Unit))
	if name == "google/gemini-omni-flash/v1.2/image-to-video" {
		return geminiActualPriceProposal(row, capability, defaultResolution, api, page)
	}
	if GeminiFamilyContractMode(name) != "" {
		return geminiFamilyActualPriceProposal(row, capability, defaultResolution, api, page)
	}
	grokLite := name == "xai/grok-imagine-video/v1.5/lite/image-to-video" || name == "xai/grok-imagine-video/v1.5/lite/text-to-video"
	grokUnit := grokLite && unit == "units" && apiUnit == "units" && *api.Price > 0
	video := capability == "video" && (unit == "second" || unit == "seconds" || unit == "video_second" || grokUnit)
	image := capability == "image" && (unit == "image" || unit == "images")
	other := (capability == "audio" || capability == "text") && (unit == "request" || unit == "requests")
	if !video && !image && !other {
		return manual("官方计费单位无法直接对应当前算力点计费方式，保留原价")
	}
	if apiUnit != unit && !(video && (apiUnit == "video" || apiUnit == "second" || apiUnit == "seconds")) && !(image && apiUnit == "image") && !(other && apiUnit == "request") {
		return manual("官方接口与页面计费单位不一致，需人工核对")
	}
	text := strings.TrimSpace(strings.ReplaceAll(page.Details, "*", ""))
	tiers := map[string]float64{}
	if grokLite {
		var ok bool
		tiers, row.InputImageUSD, ok = grokLitePrices(name, text)
		if !video || !ok {
			return manual("无法完整核对视频及输入图片的计费说明，保留原价")
		}
		row.Unit = "seconds"
	} else if complexPricePattern.MatchString(text) || video && inputImagePricePattern.MatchString(text) {
		return manual("含促销、附加费用或条件计费，请核对官方说明后手动设置")
	}
	matches := priceTierPattern.FindAllStringSubmatch(text, -1)
	if grokLite {
		matches = nil
	} // Keep example totals separate from the reviewed unit-price grammar.
	for _, match := range matches {
		var price float64
		if json.Unmarshal([]byte(match[1]), &price) != nil || !validOfficialPrice(price) {
			return manual("分辨率价格无法识别，保留原价")
		}
		resolution := strings.TrimSuffix(strings.ToLower(match[2]), "p")
		if old, exists := tiers[resolution]; exists && old != price {
			return manual("同一分辨率存在多个价格条件，保留原价")
		}
		tiers[resolution] = price
	}
	if len(tiers) > 0 {
		lowest := math.Inf(1)
		for _, price := range tiers {
			lowest = math.Min(lowest, price)
		}
		if !grokUnit && math.Abs(lowest-*api.Price) > 0.0000001 {
			return manual("分档价格与官方基础价无法对应，保留原价")
		}
		if grokUnit {
			prices := []float64{}
			for _, price := range tiers {
				prices = append(prices, price)
			}
			if row.InputImageUSD != nil {
				prices = append(prices, *row.InputImageUSD)
			}
			for _, price := range prices {
				units := price / *api.Price
				if math.Abs(units-math.Round(units)) > 0.0000001 {
					return manual("计费单元与视频或输入图片价格无法对应，保留原价")
				}
			}
		}
	}
	if len(tiers) > 0 && !video {
		return manual("该模型含分辨率价格，当前图片／按次计费不能完整表达，保留原价")
	}
	if video && len(tiers) == 0 {
		if strings.Contains(strings.ToLower(text), "resolution") || regexp.MustCompile(`(?i)\d{3,4}p|[1248]k\b`).MatchString(text) {
			return manual("无法明确解析全部分辨率价格，保留原价")
		}
	}
	if len(tiers) == 0 {
		row.USD = api.Price
		row.CanApply = true
		return []OfficialPriceRow{row}
	}
	results := []OfficialPriceRow{}
	resolution := strings.TrimSuffix(strings.ToLower(defaultResolution), "p")
	if value, ok := tiers[resolution]; ok {
		price := value
		row.USD = &price
		row.CanApply = true
	} else {
		row.Reason = "未确认默认分辨率，默认价保留；可同步下列分辨率"
	}
	results = append(results, row)
	keys := make([]string, 0, len(tiers))
	for key := range tiers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		price := tiers[key]
		results = append(results, OfficialPriceRow{Model: name, Resolution: key, USD: &price, InputImageUSD: row.InputImageUSD, Unit: row.Unit, CanApply: true, Source: source, Details: page.Details})
	}
	return results
}

// The published minute rate is converted to a source-second reserve estimate.
// The final charge always comes from the complete Fal request bill.
func seedTranslationPriceProposal(row OfficialPriceRow, capability string, api falUnitPrice, page falPricePage) []OfficialPriceRow {
	manual := func(reason string) []OfficialPriceRow { row.Reason = reason; return []OfficialPriceRow{row} }
	text := strings.Join(strings.Fields(strings.ReplaceAll(page.Details, "*", "")), " ")
	match := seedTranslationMinutePricePattern.FindStringSubmatch(text)
	if capability != "" && capability != "video" || match == nil {
		return manual("无法完整核对该端点的源视频计费说明，保留原价")
	}
	pricePerMinute, priceErr := strconv.ParseFloat(match[1], 64)
	example, exampleErr := strconv.ParseFloat(match[2], 64)
	if priceErr != nil || exampleErr != nil || !validOfficialPrice(pricePerMinute) || pricePerMinute <= 0 || math.Abs(example-pricePerMinute) > .0000001 {
		return manual("官方分钟价与示例不一致，保留原价")
	}
	if !isFalVideoMinuteUnit(api.Unit) || !isFalVideoMinuteUnit(page.Unit) ||
		math.Abs(*api.Price-pricePerMinute) > .0000001 || math.Abs(*page.Price-pricePerMinute) > .0000001 {
		return manual("官方接口、页面和分钟计费说明无法对应，保留原价")
	}
	pricePerSecond := pricePerMinute / 60
	row.USD, row.Unit, row.CanApply = &pricePerSecond, "seconds", true
	row.BillingRule, row.BillingMode = model.BillingRuleFalActualSourceVideo, model.BillingRuleFalActual
	row.Details = "官方分钟价折算为源视频秒价。按服务端核验的源视频时长预扣，完成后按官方完整账单 × 售价倍率结算，多退少补。\n\n" + page.Details
	return []OfficialPriceRow{row}
}

func isFalVideoMinuteUnit(unit string) bool {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "minute", "minutes", "video_minute", "video_minutes":
		return true
	default:
		return false
	}
}

// These rates reserve an estimate only. Final charges come from the verified Fal bill.
func geminiActualPriceProposal(row OfficialPriceRow, capability, defaultResolution string, api falUnitPrice, page falPricePage) []OfficialPriceRow {
	manual := func(reason string) []OfficialPriceRow { row.Reason = reason; return []OfficialPriceRow{row} }
	unit, apiUnit := strings.ToLower(strings.TrimSpace(page.Unit)), strings.ToLower(strings.TrimSpace(api.Unit))
	if unit != "second" && unit != "seconds" && unit != "video_second" || apiUnit != "second" && apiUnit != "seconds" && apiUnit != "video_second" && apiUnit != "video" {
		return manual("官方视频计费单位无法核对，保留原价")
	}
	text := strings.TrimSpace(strings.ReplaceAll(page.Details, "*", ""))
	match := geminiActualPricePattern.FindStringSubmatch(text)
	if capability != "video" || match == nil {
		return manual("无法完整核对视频、输入 token 和图片的计费说明，保留原价")
	}
	values := make([]float64, len(match)-1)
	for i, value := range match[1:] {
		price, err := strconv.ParseFloat(value, 64)
		if err != nil || !validOfficialPrice(price) {
			return manual("官方计费数值无法识别，保留原价")
		}
		values[i] = price
	}
	if values[4] <= 0 || math.Abs(values[1]*values[4]-values[5]) > .005000001 || math.Abs(values[2]*values[4]-values[6]) > .005000001 {
		return manual("官方分档与示例费用不一致，保留原价")
	}
	tiers := map[string]float64{"360": values[0], "720": values[1], "1080": values[2], "4k": values[3]}
	lowest := math.Inf(1)
	for _, price := range tiers {
		lowest = math.Min(lowest, price)
	}
	if math.Abs(lowest-*api.Price) > .0000001 {
		return manual("分档价格与官方基础价无法对应，保留原价")
	}
	zero := 0.0
	row.BillingMode, row.Unit = "fal_actual", "seconds"
	row.InputImageUSD, row.InputTokenUSDPerMillion = &zero, &values[7]
	resolution := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(defaultResolution)), "p")
	if value, ok := tiers[resolution]; ok {
		row.USD, row.CanApply = &value, true
	} else {
		row.Reason = "未确认默认分辨率，默认价保留；可同步下列分辨率"
	}
	rows := []OfficialPriceRow{row}
	for _, resolution := range []string{"360", "720", "1080", "4k"} {
		price := tiers[resolution]
		tier := row
		tier.Resolution, tier.USD, tier.CanApply, tier.Reason = resolution, &price, true, ""
		rows = append(rows, tier)
	}
	return rows
}

// Each exact endpoint has a complete reviewed grammar. Added billing clauses
// require review rather than silently becoming a partial video-only price.
var geminiFamilyVideoTierGrammar = `For 360p, your request will cost \$([0-9]+(?:\.[0-9]+)?) per second; for 720p, \$([0-9]+(?:\.[0-9]+)?) per second; for 1080p, \$([0-9]+(?:\.[0-9]+)?) per second; and for 4K, \$([0-9]+(?:\.[0-9]+)?) per second\.`
var geminiFamilyInputTokenGrammar = `You will also be charged for input tokens at a rate of \$([0-9]+(?:\.[0-9]+)?) per million tokens \(tokens of text / image / video\)\.`
var geminiFamilyActualPricePatterns = map[string]*regexp.Regexp{
	"edit":               regexp.MustCompile(`(?i)^Billing is calculated per second of the edited output video, by resolution\. ` + geminiFamilyVideoTierGrammar + ` Editing a ([0-9]+(?:\.[0-9]+)?)-second clip at 720p costs about \$([0-9]+(?:\.[0-9]+)?), or about \$([0-9]+(?:\.[0-9]+)?) at 1080p\. ` + geminiFamilyInputTokenGrammar + `$`),
	"extend":             regexp.MustCompile(`(?i)^Billing is calculated per second of newly generated video, by resolution; the input video is not billed\. ` + geminiFamilyVideoTierGrammar + ` Extending a video by ([0-9]+(?:\.[0-9]+)?) seconds at 720p costs about \$([0-9]+(?:\.[0-9]+)?), or about \$([0-9]+(?:\.[0-9]+)?) at 1080p\. ` + geminiFamilyInputTokenGrammar + `$`),
	"reference-to-video": regexp.MustCompile(`(?i)^Billing is calculated per second of output video, by resolution\. ` + geminiFamilyVideoTierGrammar + ` Native output audio is included\. Input text, reference images, and reference videos contribute billable input tokens; text and thought output tokens are also charged in addition to video generation\. A ([0-9]+(?:\.[0-9]+)?)-second 720p clip costs about \$([0-9]+(?:\.[0-9]+)?) for video generation, and the same clip at 1080p costs about \$([0-9]+(?:\.[0-9]+)?), plus token charges\.$`),
	"upscale":            regexp.MustCompile(`(?i)^Billing is calculated per second of upscaled output video, based on the source and target resolution\. Upscaling 360p to 720p or 720p to 1080p costs about \$([0-9]+(?:\.[0-9]+)?) per second; 360p to 1080p costs \$([0-9]+(?:\.[0-9]+)?) per second; and 720p or 1080p to 4K costs \$([0-9]+(?:\.[0-9]+)?) per second\. The target resolution must be higher than the source\. Upscaling a ([0-9]+(?:\.[0-9]+)?)-second 720p clip to 1080p costs about \$([0-9]+(?:\.[0-9]+)?), or about \$([0-9]+(?:\.[0-9]+)?) to 4K\.$`),
}

// These rows reserve only the reviewed video component. Every additional
// component is settled from the complete verified Fal bill, using the saved markup.
func geminiFamilyActualPriceProposal(row OfficialPriceRow, capability, defaultResolution string, api falUnitPrice, page falPricePage) []OfficialPriceRow {
	manual := func(reason string) []OfficialPriceRow { row.Reason = reason; return []OfficialPriceRow{row} }
	mode := GeminiFamilyContractMode(row.Model)
	pattern := geminiFamilyActualPricePatterns[mode]
	if pattern == nil || row.Model != "google/gemini-omni-flash/v1.2/"+mode {
		return manual("此模型端点的实际账单计费尚未审核，保留原价")
	}
	unit, apiUnit := strings.ToLower(strings.TrimSpace(page.Unit)), strings.ToLower(strings.TrimSpace(api.Unit))
	if unit != "second" && unit != "seconds" && unit != "video_second" || apiUnit != "second" && apiUnit != "seconds" && apiUnit != "video_second" && apiUnit != "video" {
		return manual("官方视频计费单位无法核对，保留原价")
	}
	text := strings.Join(strings.Fields(strings.ReplaceAll(page.Details, "*", "")), " ")
	match := pattern.FindStringSubmatch(text)
	// The reviewed endpoint IDs above are video endpoints even when the
	// channel has no explicit capability, such as a newly added upscale model.
	if (capability != "" && capability != "video") || match == nil {
		return manual("无法完整核对该端点的视频及附加费用说明，保留原价")
	}
	values := make([]float64, len(match)-1)
	for i, value := range match[1:] {
		price, err := strconv.ParseFloat(value, 64)
		if err != nil || !validOfficialPrice(price) || price <= 0 {
			return manual("官方计费数值无法识别，保留原价")
		}
		values[i] = price
	}
	tiers := map[string]float64{}
	resolutions := []string{"360", "720", "1080", "4k"}
	notice := ""
	if mode == "upscale" {
		seconds := values[3]
		if seconds > 15 || math.Abs(values[0]*seconds-values[4]) > .005000001 || math.Abs(values[2]*seconds-values[5]) > .005000001 {
			return manual("官方放大组合秒价与示例费用不一致，保留原价")
		}
		// The two quoted 1080p source alternatives have different rates. Reserve the
		// maximum; the generic API base price does not define any source-target pair.
		tiers = map[string]float64{"720": values[0], "1080": math.Max(values[0], values[1]), "4k": values[2]}
		resolutions = []string{"720", "1080", "4k"}
		notice = "视频分量按目标档全部已核实源档中的最大组合秒价×15秒保守预扣视频费用；仅核实360p→720p、360p→1080p、720p→1080p、720p→4k、1080p→4k，未核实360p→4k或未知源档。完成后按官方完整账单×售价倍率结算，多退少补。"
	} else {
		seconds := values[4]
		maximum := 15.0
		if mode == "extend" {
			maximum = 10
		}
		if seconds > maximum || ((mode == "extend" || mode == "reference-to-video") && (seconds < 3 || math.Trunc(seconds) != seconds)) || math.Abs(values[1]*seconds-values[5]) > .005000001 || math.Abs(values[2]*seconds-values[6]) > .005000001 {
			return manual("官方分档与示例费用不一致，保留原价")
		}
		tiers = map[string]float64{"360": values[0], "720": values[1], "1080": values[2], "4k": values[3]}
		lowest := math.Inf(1)
		for _, price := range tiers {
			lowest = math.Min(lowest, price)
		}
		if api.Price == nil || math.Abs(lowest-*api.Price) > .0000001 {
			return manual("分档价格与官方基础价无法对应，保留原价")
		}
		switch mode {
		case "edit":
			row.InputTokenUSDPerMillion = &values[7]
			notice = "按目标分辨率秒价×15秒保守预扣视频费用；输入文字、图片和视频Token另计，完成后按官方完整账单×售价倍率结算，多退少补。"
		case "extend":
			row.InputTokenUSDPerMillion = &values[7]
			notice = "仅按新增续写秒数预扣视频费用，原片秒数不重复计入生成视频；输入Token仍另计，完成后按官方完整账单×售价倍率结算，多退少补。"
		case "reference-to-video":
			notice = "仅预扣生成视频费用；输入文字、参考图和参考视频Token，以及文本和思考输出Token均另计，此页未确认各Token单价。原生输出音频已包含，完成后按官方完整账单×售价倍率结算，多退少补。"
		}
	}
	row.BillingMode, row.Unit = "fal_actual", "seconds"
	row.Details = notice + "\n\n" + page.Details
	resolution := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(defaultResolution)), "p")
	if value, ok := tiers[resolution]; ok {
		row.USD, row.CanApply = &value, true
	} else {
		row.Reason = "未确认默认分辨率，默认预扣价保留；可同步下列分辨率"
	}
	rows := []OfficialPriceRow{row}
	for _, resolution := range resolutions {
		price := tiers[resolution]
		tier := row
		tier.Resolution, tier.USD, tier.CanApply, tier.Reason = resolution, &price, true, ""
		rows = append(rows, tier)
	}
	return rows
}

// Accept only the reviewed grammar, with a complete tier list and one image fee.
func grokLitePrices(name, text string) (map[string]float64, *float64, bool) {
	image := strings.HasSuffix(name, "/image-to-video")
	pattern := grokLiteTextPricePattern
	if image {
		pattern = grokLiteImagePricePattern
	}
	match := pattern.FindStringSubmatch(text)
	if match == nil {
		return nil, nil, false
	}
	values := make([]float64, len(match)-1)
	for i, value := range match[1:] {
		if value == "" {
			continue
		}
		price, err := strconv.ParseFloat(value, 64)
		if err != nil || !validOfficialPrice(price) {
			return nil, nil, false
		}
		values[i] = price
	}
	tiers := map[string]float64{"480": values[0], "720": values[1], "1080": values[2]}
	var imagePrice *float64
	example := 3
	if image {
		imagePrice = &values[3]
		example = 4
	}
	if match[example+1] != "" {
		seconds, surcharge := values[example], 0.0
		if seconds <= 0 {
			return nil, nil, false
		}
		if imagePrice != nil {
			surcharge = *imagePrice
		}
		for i := 0; i < 3; i++ {
			if math.Abs(values[i]*seconds+surcharge-values[example+i+1]) > .005000001 {
				return nil, nil, false
			}
		}
	}
	return tiers, imagePrice, true
}
func validOfficialPrice(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}
