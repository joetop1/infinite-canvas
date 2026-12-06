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
	Model         string   `json:"model"`
	Resolution    string   `json:"resolution"`
	USD           *float64 `json:"usd,omitempty"`
	InputImageUSD *float64 `json:"inputImageUsd,omitempty"`
	Unit          string   `json:"unit"`
	CanApply      bool     `json:"canApply"`
	Reason        string   `json:"reason,omitempty"`
	Details       string   `json:"details,omitempty"`
	Source        string   `json:"source"`
}
type falUnitPrice struct {
	EndpointID string   `json:"endpoint_id"`
	Price      *float64 `json:"unit_price"`
	Unit       string   `json:"unit"`
	Currency   string   `json:"currency"`
}
type falPricePage struct {
	Details  string
	Endpoint string   `json:"endpoint"`
	Unit     string   `json:"billing_unit"`
	Price    *float64 `json:"price"`
}

var priceModelObjectPattern = regexp.MustCompile(`\{\s*"id"\s*:`)
var priceInfoPattern = regexp.MustCompile(`"pricingInfoOverride":("(?:\\.|[^"\\])*")`)
var priceBillingPattern = regexp.MustCompile(`"publicEndpointBilling":(\{[^{}]*\})`)
var priceTierPattern = regexp.MustCompile(`(?i)\$\s*([0-9]+(?:\.[0-9]+)?)\s*(?:/s\s*)?(?:(?:per second|for|at)\s*){0,2}(\d{3,4}p|[1248]k)\b`)
var grokLiteImagePricePattern = regexp.MustCompile(`(?i)^Priced per second of output video and per input image, by resolution:\s*480p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*720p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*1080p at \$([0-9]+(?:\.[0-9]+)?)/sec\.\s*Each input image costs \$([0-9]+(?:\.[0-9]+)?)\.(?:\s*A ([0-9]+(?:\.[0-9]+)?)-second clip with one input image costs \$([0-9]+(?:\.[0-9]+)?) at 480p,\s*\$([0-9]+(?:\.[0-9]+)?) at 720p,\s*or \$([0-9]+(?:\.[0-9]+)?) at 1080p\.)?$`)
var grokLiteTextPricePattern = regexp.MustCompile(`(?i)^Priced per second of output video, by resolution:\s*480p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*720p at \$([0-9]+(?:\.[0-9]+)?)/sec,\s*1080p at \$([0-9]+(?:\.[0-9]+)?)/sec\.(?:\s*A ([0-9]+(?:\.[0-9]+)?)-second 480p clip costs \$([0-9]+(?:\.[0-9]+)?);\s*720p costs \$([0-9]+(?:\.[0-9]+)?);\s*1080p costs \$([0-9]+(?:\.[0-9]+)?)\.)?$`)
var inputImagePricePattern = regexp.MustCompile(`(?i)(?:input|reference)\s+images?|(?:per|each)\s+image`)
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
		return nil, fmt.Errorf("目前仅支持 Fal 官方价格同步")
	}
	if len(channel.Models) == 0 || len(channel.Models) > 10 {
		return nil, fmt.Errorf("每次请选择 1 到 10 个模型")
	}
	names := uniqueSortedModels(channel.Models)
	values := url.Values{"endpoint_id": names}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.fal.ai/v1/models/pricing?"+values.Encode(), nil)
	req.Header.Set("Authorization", FalAuthorizationHeader(channel.APIKey))
	data, err := readOfficialPriceResponse(req, 1<<20)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Prices  []falUnitPrice `json:"prices"`
		HasMore bool           `json:"has_more"`
	}
	if json.Unmarshal(data, &payload) != nil || payload.HasMore {
		return nil, fmt.Errorf("官方价格返回不完整，请缩小同步范围重试")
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
			body, err := readOfficialPriceResponse(request, 4<<20)
			if err != nil {
				rows[i] = manual
				return
			}
			page, err := parseFalPricePage(body, name)
			if err != nil {
				rows[i] = manual
				return
			}
			defaultResolution := ""
			if entry := cachedMediaContract(channel, name); entry != nil {
				defaultResolution = fmt.Sprint(entry.Description.Bindings["resolution"].Default)
				if defaultResolution == "<nil>" {
					defaultResolution = ""
				}
			}
			capability := channel.ModelCapabilities[name]
			if capability == "" {
				if isVideoModelName(name) {
					capability = "video"
				} else if isImageModelName(name) {
					capability = "image"
				}
			}
			rows[i] = officialPriceProposal(name, capability, defaultResolution, prices[name], page)
		}(i, name)
	}
	workers.Wait()
	result := []OfficialPriceRow{}
	for _, batch := range rows {
		result = append(result, batch...)
	}
	return result, nil
}

func readOfficialPriceResponse(request *http.Request, limit int64) ([]byte, error) {
	response, err := SafeProxyHTTPClient().Do(request)
	if err != nil {
		return nil, fmt.Errorf("官方价格服务暂时无法连接")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("官方价格服务返回 HTTP %d，请检查渠道密钥或稍后重试", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, fmt.Errorf("官方价格资料读取不完整或过大")
	}
	return data, nil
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
	if len(scoped) == 0 {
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
	if api.Price == nil || api.Currency != "USD" || api.Price != nil && (!validOfficialPrice(*api.Price) || page.Price == nil || !validOfficialPrice(*page.Price)) {
		return manual("缺少有效 USD 官方单价，保留原价")
	}
	if math.Abs(*api.Price-*page.Price) > 0.0000001 {
		return manual("官方接口与公开页面基础价不同，需人工核对优惠或账号专属价格")
	}
	if strings.TrimSpace(page.Details) == "" {
		return manual("缺少可核对的官方计费说明，保留原价")
	}
	unit := strings.ToLower(strings.TrimSpace(page.Unit))
	apiUnit := strings.ToLower(strings.TrimSpace(api.Unit))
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
