package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFalPriceRetryDelay(t *testing.T) {
	now := time.Date(2026, time.December, 8, 4, 0, 0, 0, time.UTC)
	fallback := 3 * time.Second
	for _, test := range []struct {
		value string
		want  time.Duration
	}{
		{"", fallback},
		{"invalid", fallback},
		{" 5 ", 5 * time.Second},
		{"9999999999999999999999", time.Duration(math.MaxInt64)},
		{now.Add(7 * time.Second).Format(http.TimeFormat), 7 * time.Second},
		{now.Add(-time.Second).Format(http.TimeFormat), 0},
	} {
		if got := falPriceRetryDelay(test.value, now, fallback); got != test.want {
			t.Errorf("Retry-After %q: got %s, want %s", test.value, got, test.want)
		}
	}
}

func TestOfficialPriceResponseRetriesOnlyRateLimitedPricingAPI(t *testing.T) {
	for _, test := range []struct {
		name        string
		status      int
		retry       bool
		retryAfter  string
		succeed     bool
		cancel      bool
		wantCalls   int
		wantMessage string
	}{
		{name: "recovers", status: 429, retry: true, retryAfter: "0", succeed: true, wantCalls: 2},
		{name: "exhausted", status: 429, retry: true, retryAfter: "0", wantCalls: 3, wantMessage: "HTTP 429"},
		{name: "outside budget", status: 429, retry: true, retryAfter: "3600", wantCalls: 1, wantMessage: "HTTP 429"},
		{name: "cancelled", status: 429, retry: true, cancel: true, wantCalls: 1, wantMessage: "HTTP 429"},
		{name: "price page", status: 429, retryAfter: "0", wantCalls: 1, wantMessage: "HTTP 429"},
		{name: "forbidden", status: 403, retry: true, wantCalls: 1, wantMessage: "渠道密钥和权限"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			calls := 0
			previous := safeProxyHTTPClient
			t.Cleanup(func() { safeProxyHTTPClient = previous })
			safeProxyHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(request *http.Request) (*http.Response, error) {
				calls++
				status := test.status
				body := "untrusted upstream details"
				if test.succeed && calls > 1 {
					status, body = http.StatusOK, "prices"
				}
				if test.cancel {
					cancel()
				}
				return &http.Response{
					StatusCode: status,
					Header:     http.Header{"Retry-After": []string{test.retryAfter}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			})}
			request, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.fal.ai/v1/models/pricing", nil)
			data, err := readOfficialPriceResponse(request, 128, test.retry)
			if calls != test.wantCalls {
				t.Fatalf("got %d attempts, want %d", calls, test.wantCalls)
			}
			if test.succeed {
				if err != nil || string(data) != "prices" {
					t.Fatalf("retry did not recover: %q, %v", data, err)
				}
				return
			}
			var failure safeMessageError
			if !errors.As(err, &failure) || !strings.Contains(failure.SafeMessage(), test.wantMessage) ||
				strings.Contains(failure.SafeMessage(), "untrusted upstream details") {
				t.Fatalf("unexpected safe message: %v", err)
			}
		})
	}
}

func pricePointer(value float64) *float64 { return &value }
func TestOfficialPriceWanTiersIgnoreFiveSecondExample(t *testing.T) {
	name := "alibaba/wan-3.0/reference-to-video"
	page := falPricePage{Details: "For every second of video you generate, you will be charged **$0.05** **480p**, **$0.10** **720p**, or **$0.20** **1080p**. For example, a **5s** video at **720p** will cost **$0.50**.", Unit: "seconds", Price: pricePointer(.05)}
	rows := officialPriceProposal(name, "video", "1080p", falUnitPrice{Price: pricePointer(.05), Currency: "USD", Unit: "video"}, page)
	if len(rows) != 4 || !rows[0].CanApply || *rows[0].USD != .20 {
		t.Fatalf("bad default %#v", rows)
	}
	expected := map[string]float64{"480": .05, "720": .1, "1080": .2}
	for _, row := range rows[1:] {
		if row.USD == nil || *row.USD != expected[row.Resolution] || !row.CanApply {
			t.Fatalf("bad tier %#v", row)
		}
	}
	unknown := officialPriceProposal(name, "video", "", falUnitPrice{Price: pricePointer(.05), Currency: "USD", Unit: "seconds"}, page)
	if unknown[0].CanApply || unknown[0].USD != nil || !unknown[1].CanApply {
		t.Fatal("unknown default must remain untouched")
	}
}

const geminiActualDetails = "Billing is calculated per second of output video, by resolution. For **360p**, your request will cost **$0.0273** per second; for **720p**, **$0.0819** per second; for **1080p**, **$0.1229** per second; and for **4K**, **$0.2457** per second. Native audio is included, and the input images are not billed. A **10-second 720p** clip costs about **$0.82**, and the same clip at **1080p** costs about **$1.23**. You will also be charged for input tokens at a rate of **$1.50** per million tokens (tokens of text / image / video)."

func TestOfficialPriceGeminiActualEstimateIncludesTokenTerms(t *testing.T) {
	name := "google/gemini-omni-flash/v1.2/image-to-video"
	api := falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}
	page := falPricePage{Details: geminiActualDetails, Unit: "seconds", Price: pricePointer(.0273)}
	rows := officialPriceProposal(name, "video", "720p", api, page)
	if len(rows) != 5 {
		t.Fatalf("missing Gemini tiers: %#v", rows)
	}
	expected := map[string]float64{"": .0819, "360": .0273, "720": .0819, "1080": .1229, "4k": .2457}
	for _, row := range rows {
		if !row.CanApply || row.BillingMode != "fal_actual" || row.Unit != "seconds" || row.USD == nil || *row.USD != expected[row.Resolution] {
			t.Fatalf("bad actual-cost estimate: %#v", row)
		}
		if row.InputImageUSD == nil || *row.InputImageUSD != 0 || row.InputTokenUSDPerMillion == nil || *row.InputTokenUSDPerMillion != 1.5 {
			t.Fatalf("billing components lost: %#v", row)
		}
	}
	encoded, _ := json.Marshal(rows[0])
	if !strings.Contains(string(encoded), `"inputImageUsd":0`) {
		t.Fatal("explicit no fixed image fee lost")
	}
	unknown := officialPriceProposal(name, "video", "", api, page)
	if unknown[0].CanApply || !unknown[1].CanApply {
		t.Fatal("unknown default should not replace default estimate")
	}
	for _, row := range officialPriceBillingAccess(rows, errors.New("permission denied")) {
		if row.CanApply || !strings.Contains(row.Reason, "账单读取权限") {
			t.Fatalf("partially enabled without billing access: %#v", row)
		}
	}
	accepted := officialPriceBillingAccess(officialPriceProposal(name, "video", "720p", api, page), nil)
	if !accepted[0].CanApply {
		t.Fatal("verified billing access rejected")
	}
}

func TestOfficialPriceGeminiActualRejectsUnknownTermsOrUnits(t *testing.T) {
	name := "google/gemini-omni-flash/v1.2/image-to-video"
	for _, details := range []string{
		strings.Replace(geminiActualDetails, "Native audio is included", "Native audio costs $0.01 per second", 1),
		strings.Replace(geminiActualDetails, "the input images are not billed", "each input image costs $0.01", 1),
		strings.Replace(geminiActualDetails, "**$0.82**", "**$0.72**", 1),
		strings.Replace(geminiActualDetails, "(tokens of text / image / video).", "(text tokens only).", 1),
		strings.Replace(geminiActualDetails, "; and for **4K**, **$0.2457** per second", "", 1),
		geminiActualDetails + " Additional processing fees apply.",
	} {
		rows := officialPriceProposal(name, "video", "720p", falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}, falPricePage{Details: details, Unit: "seconds", Price: pricePointer(.0273)})
		if len(rows) != 1 || rows[0].CanApply || rows[0].BillingMode != "" {
			t.Fatalf("uncertain actual billing accepted: %s", details)
		}
	}
	for _, unit := range []string{"units", "tokens", "requests"} {
		rows := officialPriceProposal(name, "video", "720p", falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: unit}, falPricePage{Details: geminiActualDetails, Unit: unit, Price: pricePointer(.0273)})
		if rows[0].CanApply {
			t.Fatalf("unknown Gemini billing unit accepted: %s", unit)
		}
	}
	rows := officialPriceProposal("google/gemini-omni-flash/v1.2/text-to-video", "video", "720p", falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}, falPricePage{Details: geminiActualDetails, Unit: "seconds", Price: pricePointer(.0273)})
	if rows[0].CanApply {
		t.Fatal("unreviewed endpoint enabled actual-cost settlement")
	}
}
func TestOfficialPricesRejectConditionalOrUncertainBilling(t *testing.T) {
	for _, details := range []string{"$0.10 per second, with audio $0.20", "$0.05 per second plus additional tokens", "35% promotional discount $0.05 at 720p", "$0.05 at 720p and $0.10 at 720p", "Price depends on resolution at 720p", "", "4K outputs cost double", "Billed per megapixel $0.025/MP"} {
		rows := officialPriceProposal("demo", "video", "", falUnitPrice{Price: pricePointer(.05), Currency: "USD", Unit: "seconds"}, falPricePage{Details: details, Unit: "seconds", Price: pricePointer(.05)})
		if len(rows) != 1 || rows[0].CanApply {
			t.Fatalf("unsafe price accepted: %s", details)
		}
	}
	rows := officialPriceProposal("demo", "image", "", falUnitPrice{Price: pricePointer(.15), Currency: "EUR", Unit: "image"}, falPricePage{Details: "$0.15 per image", Unit: "image", Price: pricePointer(.15)})
	if rows[0].CanApply {
		t.Fatal("non USD price accepted")
	}
	rows = officialPriceProposal("demo", "image", "", falUnitPrice{Price: pricePointer(.10), Currency: "USD", Unit: "image"}, falPricePage{Details: "$0.15 per image", Unit: "image", Price: pricePointer(.15)})
	if rows[0].CanApply {
		t.Fatal("discounted account price mixed with retail tiers")
	}
}
func TestOfficialPriceFlatImageAndExplicitZero(t *testing.T) {
	for _, price := range []float64{0, .15} {
		rows := officialPriceProposal("demo", "image", "", falUnitPrice{Price: pricePointer(price), Currency: "USD", Unit: "image"}, falPricePage{Details: "Fixed price per image", Unit: "image", Price: pricePointer(price)})
		if !rows[0].CanApply || *rows[0].USD != price {
			t.Fatal("flat image price lost")
		}
	}
	for _, value := range []float64{0, -1, 1001, math.NaN(), math.Inf(1)} {
		if validPricingMultiplier(value) {
			t.Fatal("invalid multiplier accepted")
		}
	}
	if !validPricingMultiplier(1.5) || !validPricingMultiplier(2) {
		t.Fatal("custom multiplier rejected")
	}
}
func TestOfficialPricePageDecodesDataWithoutExecutingScripts(t *testing.T) {
	chunk := `data:{"pricingInfoOverride":"For every second: $0.05 at 480p","publicEndpointBilling":{"endpoint":"demo","billing_unit":"seconds","price":0.05}}`
	frame, _ := json.Marshal([]any{1, chunk})
	page, err := parseFalPricePage([]byte("<script>self.__next_f.push("+string(frame)+")</script>"), "demo")
	if err != nil || page.Price == nil || *page.Price != .05 || page.Unit != "seconds" || page.Details == "" {
		t.Fatalf("parse failed %#v %v", page, err)
	}
	if _, err := parseFalPricePage([]byte("<script>self.__next_f.push("+string(frame)+")</script>"), "other"); err == nil {
		t.Fatal("other model pricing accepted")
	}
}

const grokLiteImageDetails = "Priced per second of output video and per input image, by resolution: **480p** at **$0.02**/sec, **720p** at **$0.03**/sec, **1080p** at **$0.14**/sec. Each input image costs **$0.01**. A 5-second clip with one input image costs **$0.11** at 480p, **$0.16** at 720p, or **$0.71** at 1080p."
const grokLiteTextDetails = "Priced per second of output video, by resolution: **480p** at **$0.02**/sec, **720p** at **$0.03**/sec, **1080p** at **$0.14**/sec. A 5-second 480p clip costs **$0.10**; 720p costs **$0.15**; 1080p costs **$0.70**."

func TestOfficialPriceGrokLiteVideoAndImageStayTogether(t *testing.T) {
	for _, image := range []bool{true, false} {
		name, details := "xai/grok-imagine-video/v1.5/lite/text-to-video", grokLiteTextDetails
		if image {
			name, details = "xai/grok-imagine-video/v1.5/lite/image-to-video", grokLiteImageDetails
		}
		api := falUnitPrice{Price: pricePointer(.01), Currency: "USD", Unit: "units"}
		page := falPricePage{Details: details, Unit: "units", Price: pricePointer(.01)}
		rows := officialPriceProposal(name, "video", "720p", api, page)
		if len(rows) != 4 || !rows[0].CanApply || rows[0].USD == nil || *rows[0].USD != .03 {
			t.Fatalf("bad Grok default: %#v", rows)
		}
		expected := map[string]float64{"": .03, "480": .02, "720": .03, "1080": .14}
		for _, row := range rows {
			if !row.CanApply || row.USD == nil || *row.USD != expected[row.Resolution] || row.Unit != "seconds" {
				t.Fatalf("bad Grok tier: %#v", row)
			}
			if image && (row.InputImageUSD == nil || *row.InputImageUSD != .01) || !image && row.InputImageUSD != nil {
				t.Fatalf("input image component lost or invented: %#v", row)
			}
		}
		unknown := officialPriceProposal(name, "video", "", api, page)
		if unknown[0].CanApply || !unknown[1].CanApply {
			t.Fatal("unknown default must leave only explicit tiers applicable")
		}
	}
}

func TestOfficialPriceGrokLiteRejectsIncompleteOrChangedFees(t *testing.T) {
	name := "xai/grok-imagine-video/v1.5/lite/image-to-video"
	for _, details := range []string{
		strings.Replace(grokLiteImageDetails, "Each input image costs **$0.01**.", "", 1),
		strings.Replace(grokLiteImageDetails, "Each input image costs **$0.01**.", "Each input image costs **$0.01**. Each input image costs **$0.02**.", 1),
		strings.Replace(grokLiteImageDetails, "**$0.11** at 480p", "**$0.10** at 480p", 1),
		strings.Replace(grokLiteImageDetails, "**1080p** at **$0.14**/sec.", "", 1),
		grokLiteImageDetails + " Audio costs extra.",
		grokLiteTextDetails,
	} {
		rows := officialPriceProposal(name, "video", "720p", falUnitPrice{Price: pricePointer(.01), Currency: "USD", Unit: "units"}, falPricePage{Details: details, Unit: "units", Price: pricePointer(.01)})
		if len(rows) != 1 || rows[0].CanApply {
			t.Fatalf("uncertain Grok fee accepted: %s", details)
		}
	}
	rows := officialPriceProposal("other/image-to-video", "video", "720p", falUnitPrice{Price: pricePointer(.02), Currency: "USD", Unit: "seconds"}, falPricePage{Details: grokLiteImageDetails, Unit: "seconds", Price: pricePointer(.02)})
	if rows[0].CanApply {
		t.Fatal("unreviewed combination model accepted")
	}
	rows = officialPriceProposal(name, "video", "720p", falUnitPrice{Price: pricePointer(.02), Currency: "USD", Unit: "units"}, falPricePage{Details: grokLiteImageDetails, Unit: "units", Price: pricePointer(.02)})
	if rows[0].CanApply {
		t.Fatal("fractional billing units accepted")
	}
}

func TestOfficialPricePageSelectsExactVariantAcrossFrames(t *testing.T) {
	imageName, textName := "xai/grok-imagine-video/v1.5/lite/image-to-video", "xai/grok-imagine-video/v1.5/lite/text-to-video"
	for _, name := range []string{imageName, textName} {
		payload := struct {
			Models  []map[string]any `json:"models"`
			Billing map[string]any   `json:"publicEndpointBilling"`
		}{
			Models: []map[string]any{
				{"id": imageName, "modelUrl": "https://fal.run/" + imageName, "pricingInfoOverride": grokLiteImageDetails},
				{"id": textName, "modelUrl": "https://fal.run/" + textName, "pricingInfoOverride": grokLiteTextDetails},
			},
			Billing: map[string]any{"endpoint": name, "billing_unit": "units", "price": .01},
		}
		data, _ := json.Marshal(payload)
		chunk := "1:T5,hello2:" + string(data)
		// A model object can be split across RSC push frames; joining precedes JSON decoding.
		cut := strings.Index(chunk, "pricingInfoOverride") - 3
		first, _ := json.Marshal([]any{1, chunk[:cut]})
		last, _ := json.Marshal([]any{1, chunk[cut:]})
		page, err := parseFalPricePage([]byte("self.__next_f.push("+string(first)+");self.__next_f.push("+string(last)+");"), name)
		want := grokLiteTextDetails
		if name == imageName {
			want = grokLiteImageDetails
		}
		if err != nil || page.Details != want || page.Unit != "units" || page.Price == nil || *page.Price != .01 {
			t.Fatalf("variant mix-up: %#v %v", page, err)
		}
	}
}
