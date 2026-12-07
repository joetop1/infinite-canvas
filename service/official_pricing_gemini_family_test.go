package service

import (
	"encoding/json"
	"strings"
	"testing"
)

const geminiFamilyEditDetails = "Billing is calculated per second of the edited output video, by resolution. For **360p**, your request will cost **$0.0273** per second; for **720p**, **$0.0819** per second; for **1080p**, **$0.1229** per second; and for **4K**, **$0.2457** per second. Editing a **10-second** clip at **720p** costs about **$0.82**, or about **$1.23** at **1080p**. You will also be charged for input tokens at a rate of **$1.50** per million tokens (tokens of text / image / video)."
const geminiFamilyExtendDetails = "Billing is calculated per second of newly generated video, by resolution; the input video is not billed. For **360p**, your request will cost **$0.0273** per second; for **720p**, **$0.0819** per second; for **1080p**, **$0.1229** per second; and for **4K**, **$0.2457** per second. Extending a video by **8 seconds** at **720p** costs about **$0.66**, or about **$0.98** at **1080p**. You will also be charged for input tokens at a rate of **$1.50** per million tokens (tokens of text / image / video)."
const geminiFamilyReferenceToVideoDetails = "Billing is calculated per second of output video, by resolution. For **360p**, your request will cost **$0.0273** per second; for **720p**, **$0.0819** per second; for **1080p**, **$0.1229** per second; and for **4K**, **$0.2457** per second. Native output audio is included. Input text, reference images, and reference videos contribute billable input tokens; text and thought output tokens are also charged in addition to video generation. A **10-second 720p** clip costs about **$0.82** for video generation, and the same clip at **1080p** costs about **$1.23**, **plus token charges**."
const geminiFamilyUpscaleDetails = "Billing is calculated per second of upscaled output video, based on the source and target resolution. Upscaling **360p to 720p** or **720p to 1080p** costs about **$0.041** per second; **360p to 1080p** costs **$0.0819** per second; and **720p or 1080p to 4K** costs **$0.1638** per second. The target resolution must be higher than the source. Upscaling a **10-second 720p** clip to **1080p** costs about **$0.41**, or about **$1.64** to **4K**."

type geminiFamilyPriceFixture struct {
	mode, details, defaultResolution string
	expected                         map[string]float64
	inputTokens                      bool
}

func geminiFamilyPriceFixtures() []geminiFamilyPriceFixture {
	return []geminiFamilyPriceFixture{
		{"edit", geminiFamilyEditDetails, "720p", map[string]float64{"": .0819, "360": .0273, "720": .0819, "1080": .1229, "4k": .2457}, true},
		{"extend", geminiFamilyExtendDetails, "720p", map[string]float64{"": .0819, "360": .0273, "720": .0819, "1080": .1229, "4k": .2457}, true},
		{"reference-to-video", geminiFamilyReferenceToVideoDetails, "720p", map[string]float64{"": .0819, "360": .0273, "720": .0819, "1080": .1229, "4k": .2457}, false},
		{"upscale", geminiFamilyUpscaleDetails, "1080p", map[string]float64{"": .0819, "720": .041, "1080": .0819, "4k": .1638}, false},
	}
}
func geminiFamilyPriceRows(f geminiFamilyPriceFixture, details, defaultResolution string) []OfficialPriceRow {
	name := "google/gemini-omni-flash/v1.2/" + f.mode
	return officialPriceProposal(name, "video", defaultResolution, falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}, falPricePage{Details: details, Unit: "seconds", Price: pricePointer(.0273)})
}

func TestOfficialPricesGeminiFamilyReserveVideoAndSettleFullBill(t *testing.T) {
	for _, f := range geminiFamilyPriceFixtures() {
		t.Run(f.mode, func(t *testing.T) {
			rows := geminiFamilyPriceRows(f, f.details, f.defaultResolution)
			if len(rows) != len(f.expected) {
				t.Fatalf("missing reviewed tiers: %#v", rows)
			}
			for _, row := range rows {
				want, ok := f.expected[row.Resolution]
				if !ok || !row.CanApply || row.BillingMode != "fal_actual" || row.USD == nil || *row.USD != want || row.Unit != "seconds" {
					t.Fatalf("bad estimate: %#v", row)
				}
				if row.InputImageUSD != nil {
					t.Fatalf("invented a fixed image charge or free-image promise: %#v", row)
				}
				if f.inputTokens && (row.InputTokenUSDPerMillion == nil || *row.InputTokenUSDPerMillion != 1.5) || !f.inputTokens && row.InputTokenUSDPerMillion != nil {
					t.Fatalf("lost or invented input Token price: %#v", row)
				}
				if !strings.Contains(row.Details, "官方完整账单") || !strings.Contains(row.Details, f.details) {
					t.Fatalf("final-bill semantics or complete source missing: %#v", row)
				}
				if f.mode == "upscale" && (!strings.Contains(row.Details, "最大组合秒价") || !strings.Contains(row.Details, "15秒") || !strings.Contains(row.Details, "未核实360p→4k")) {
					t.Fatalf("upscale estimate presented as an exact source-independent price: %#v", row)
				}
				if f.mode == "reference-to-video" && (!strings.Contains(row.Details, "思考输出Token") || !strings.Contains(row.Details, "未确认各Token单价")) {
					t.Fatal("reference output Token charges omitted")
				}
			}
			unknown := geminiFamilyPriceRows(f, f.details, "")
			if unknown[0].CanApply || unknown[0].USD != nil || !unknown[1].CanApply {
				t.Fatal("unknown source default silently overwritten")
			}
		})
	}
}

func TestOfficialPricesGeminiFamilyRejectUnreviewedOrIncompleteTerms(t *testing.T) {
	for _, f := range geminiFamilyPriceFixtures() {
		t.Run(f.mode, func(t *testing.T) {
			changed := []string{f.details + " Additional processing fees apply.", "Setup costs $0.10. " + f.details, strings.Replace(f.details, "per second", "per request", 1), strings.Replace(f.details, "**$0.0819**", "**$0**", 1)}
			switch f.mode {
			case "edit", "extend":
				changed = append(changed, strings.Replace(f.details, "(tokens of text / image / video).", "(text tokens only).", 1), strings.Replace(f.details, "**$1.50** per million tokens", "**$0** per million tokens", 1), strings.Replace(f.details, "; and for **4K**, **$0.2457** per second", "", 1))
			case "reference-to-video":
				changed = append(changed, strings.Replace(f.details, "; text and thought output tokens are also charged in addition to video generation.", ".", 1), strings.Replace(f.details, "Native output audio is included.", "Native output audio costs $0.01 per second.", 1), strings.Replace(f.details, "**plus token charges**.", "plus $1.50 per million input tokens.", 1))
			case "upscale":
				changed = append(changed, strings.Replace(f.details, "**720p or 1080p to 4K**", "**360p, 720p or 1080p to 4K**", 1), f.details+" Upscaling 360p to 4K costs $0.1638 per second.", strings.Replace(f.details, "**360p to 720p** or **720p to 1080p**", "**360p to 720p**", 1), strings.Replace(f.details, "higher than the source", "equal to or higher than the source", 1))
			}
			for _, details := range changed {
				if details == f.details {
					t.Fatal("test did not change the billing terms")
				}
				rows := geminiFamilyPriceRows(f, details, f.defaultResolution)
				if len(rows) != 1 || rows[0].CanApply || rows[0].BillingMode != "" {
					t.Fatalf("unreviewed billing accepted: %s", details)
				}
			}
		})
	}
}

func TestOfficialPricesGeminiFamilyValidateExamplesAndUpdatedNumbers(t *testing.T) {
	for _, f := range geminiFamilyPriceFixtures() {
		t.Run(f.mode, func(t *testing.T) {
			wrong := strings.Replace(f.details, "**$0.82**", "**$0.72**", 1)
			if f.mode == "extend" {
				wrong = strings.Replace(f.details, "**$0.66**", "**$0.56**", 1)
			}
			if f.mode == "upscale" {
				wrong = strings.Replace(f.details, "**$0.41**", "**$0.31**", 1)
			}
			if rows := geminiFamilyPriceRows(f, wrong, f.defaultResolution); rows[0].CanApply {
				t.Fatal("inconsistent official example accepted")
			}
			if f.inputTokens {
				updated := strings.Replace(f.details, "**$1.50** per million tokens", "**$1.75** per million tokens", 1)
				rows := geminiFamilyPriceRows(f, updated, f.defaultResolution)
				if !rows[0].CanApply || rows[0].InputTokenUSDPerMillion == nil || *rows[0].InputTokenUSDPerMillion != 1.75 {
					t.Fatal("normal input Token price update was locked")
				}
			}
		})
	}
	edit := geminiFamilyPriceFixtures()[0]
	updated := strings.ReplaceAll(edit.details, "**$0.0819**", "**$0.10**")
	updated = strings.ReplaceAll(updated, "**$0.82**", "**$1.00**")
	if rows := geminiFamilyPriceRows(edit, updated, "720p"); !rows[0].CanApply || *rows[0].USD != .10 {
		t.Fatal("complete, consistent video rate update was locked")
	}
	// Base metadata is .0273, whereas these reviewed source-target rates are .041,
	// .0819, and .1638; no source-target price may be derived from the base metadata.
	upscale := geminiFamilyPriceFixtures()[3]
	updated = strings.ReplaceAll(upscale.details, "**$0.041**", "**$0.10**")
	updated = strings.ReplaceAll(updated, "**$0.41**", "**$1.00**")
	rows := geminiFamilyPriceRows(upscale, updated, "1080p")
	if !rows[0].CanApply || *rows[0].USD != .10 {
		t.Fatal("1080p reserve must use the maximum of both reviewed source alternatives")
	}
}

func TestOfficialPricesGeminiFamilyAreExactEndpointAndUnitScoped(t *testing.T) {
	for _, f := range geminiFamilyPriceFixtures() {
		t.Run(f.mode, func(t *testing.T) {
			name := "google/gemini-omni-flash/v1.2/" + f.mode
			for _, candidate := range []string{name + "?custom=1", name + "/extra", "other/" + f.mode} {
				rows := officialPriceProposal(candidate, "video", f.defaultResolution, falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}, falPricePage{Details: f.details, Unit: "seconds", Price: pricePointer(.0273)})
				if rows[0].CanApply || rows[0].BillingMode != "" {
					t.Fatalf("unreviewed endpoint enabled: %s", candidate)
				}
			}
			for _, unit := range []string{"units", "tokens", "requests", "megapixels"} {
				rows := officialPriceProposal(name, "video", f.defaultResolution, falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: unit}, falPricePage{Details: f.details, Unit: unit, Price: pricePointer(.0273)})
				if rows[0].CanApply {
					t.Fatalf("unreviewed unit accepted: %s", unit)
				}
			}
			rows := officialPriceProposal(name, "video", f.defaultResolution, falUnitPrice{Price: pricePointer(.03), Currency: "USD", Unit: "seconds"}, falPricePage{Details: f.details, Unit: "seconds", Price: pricePointer(.0273)})
			if rows[0].CanApply {
				t.Fatal("different API and page bases accepted")
			}
		})
	}
}

func TestOfficialPriceGeminiFamilyPageKeepsSiblingDescriptionsSeparate(t *testing.T) {
	fixtures := geminiFamilyPriceFixtures()
	for _, f := range fixtures {
		name := "google/gemini-omni-flash/v1.2/" + f.mode
		models := []map[string]any{}
		for _, sibling := range fixtures {
			id := "google/gemini-omni-flash/v1.2/" + sibling.mode
			models = append(models, map[string]any{"id": id, "modelUrl": "https://fal.run/" + id, "pricingInfoOverride": sibling.details})
		}
		payload, _ := json.Marshal(map[string]any{"models": models, "publicEndpointBilling": map[string]any{"endpoint": name, "billing_unit": "seconds", "price": .0273}})
		frame, _ := json.Marshal([]any{1, "data:" + string(payload)})
		page, err := parseFalPricePage([]byte("self.__next_f.push("+string(frame)+");"), name)
		if err != nil || page.Details != f.details {
			t.Fatalf("sibling fee mixed into %s: %#v %v", f.mode, page, err)
		}
		rows := officialPriceProposal(name, "video", f.defaultResolution, falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}, page)
		if !rows[0].CanApply || rows[0].BillingMode != "fal_actual" {
			t.Fatalf("actual page could not produce a reviewed estimate: %#v", rows)
		}
	}
}

func TestOfficialPricesGeminiFamilyWithoutConfiguredCapability(t *testing.T) {
	for _, fixture := range geminiFamilyPriceFixtures() {
		t.Run(fixture.mode, func(t *testing.T) {
			name := "google/gemini-omni-flash/v1.2/" + fixture.mode
			api := falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}
			page := falPricePage{Details: fixture.details, Unit: "seconds", Price: pricePointer(.0273)}
			rows := officialPriceProposal(name, "", "", api, page)
			if len(rows) != len(fixture.expected) || rows[0].CanApply {
				t.Fatalf("expected explicitly priced tiers and an unconfirmed default: %#v", rows)
			}
			for _, row := range rows[1:] {
				want, ok := fixture.expected[row.Resolution]
				if !ok || !row.CanApply || row.BillingMode != "fal_actual" || row.USD == nil || *row.USD != want {
					t.Fatalf("unexpected pricing tier without an explicit capability: %#v", row)
				}
			}
			rows = officialPriceProposal(name, "image", "", api, page)
			if len(rows) != 1 || rows[0].CanApply {
				t.Fatalf("conflicting capability must require review: %#v", rows)
			}
		})
	}
}
