package service

import (
	"encoding/json"
	"math"
	"testing"
)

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
