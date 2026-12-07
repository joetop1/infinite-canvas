package service

import (
	"errors"
	"math"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

const seedTranslationBillingEndpoint = "bytedance/seed-audio-1.5/video-translation"
const seedTranslationBillingDetails = "Video translation costs **$0.90 per minute**. A **1-minute** video costs **$0.90**."

func TestSeedTranslationOfficialMinutePrice(t *testing.T) {
	price := .9
	api := falUnitPrice{EndpointID: seedTranslationBillingEndpoint, Unit: "minute", Price: &price, Currency: "USD"}
	page := falPricePage{Endpoint: seedTranslationBillingEndpoint, Unit: "minutes", Price: &price, Details: seedTranslationBillingDetails}
	rows := officialPriceProposal(seedTranslationBillingEndpoint, "video", "", api, page)
	if len(rows) != 1 {
		t.Fatalf("want one default price, got %#v", rows)
	}
	row := rows[0]
	if !row.CanApply || row.USD == nil || math.Abs(*row.USD-.015) > .0000001 || row.Unit != "seconds" || row.Resolution != "" ||
		row.BillingRule != model.BillingRuleFalActualSourceVideo || row.BillingMode != model.BillingRuleFalActual {
		t.Fatalf("unexpected quote: %#v", row)
	}
	if officialPriceBillingAccess(rows, errors.New("denied"))[0].CanApply {
		t.Fatal("source-duration pricing ignored billing permissions")
	}

	for _, tc := range []struct {
		name  string
		model string
		edit  func(*falUnitPrice, *falPricePage)
	}{
		{name: "wrong API unit", edit: func(api *falUnitPrice, _ *falPricePage) { api.Unit = "seconds" }},
		{name: "wrong page unit", edit: func(_ *falUnitPrice, page *falPricePage) { page.Unit = "seconds" }},
		{name: "different API price", edit: func(api *falUnitPrice, _ *falPricePage) { other := .8; api.Price = &other }},
		{name: "different example", edit: func(_ *falUnitPrice, page *falPricePage) {
			page.Details = "Video translation costs $0.90 per minute. A 1-minute video costs $0.95."
		}},
		{name: "unverified extra fees", edit: func(_ *falUnitPrice, page *falPricePage) { page.Details += " Additional fees may apply." }},
		{name: "unreviewed model", model: "bytedance/seed-audio-1.5/other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, p := api, page
			name := seedTranslationBillingEndpoint
			if tc.model != "" {
				name = tc.model
			}
			if tc.edit != nil {
				tc.edit(&a, &p)
			}
			quote := officialPriceProposal(name, "video", "", a, p)
			if len(quote) != 1 || quote[0].CanApply {
				t.Fatalf("unverified price could be applied: %#v", quote)
			}
		})
	}
}

func TestSeedTranslationSourceVideoBillingQuote(t *testing.T) {
	channel := model.ModelChannel{ID: "fal-channel", Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fake"}
	price := model.ModelCost{
		Model: seedTranslationBillingEndpoint, Credits: 2.25, BillingRule: model.BillingRuleFalActualSourceVideo,
		BillingMode: model.BillingRuleFalActual, BillingMultiplier: 1.5,
	}
	legacyTier := price
	legacyTier.Resolution, legacyTier.Credits = "720", 0
	costs := []model.ModelCost{legacyTier, price}
	if err := validateModelBillingRules(costs); err != nil {
		t.Fatal(err)
	}
	if err := validateActualVideoModelCosts(costs); err != nil {
		t.Fatal(err)
	}
	for duration, want := range map[float64]float64{12.125: 27.28, 60: 135} {
		quote, err := sourceVideoBillingQuote(costs, channel, seedTranslationBillingEndpoint, duration)
		if err != nil || quote.Credits != want || quote.BillingRule != model.BillingRuleFalActualSourceVideo ||
			quote.BillingMode != model.BillingRuleFalActual || quote.BillingMultiplier != 1.5 ||
			quote.BillingChannelFingerprint != FalBillingChannelFingerprint(channel, seedTranslationBillingEndpoint) {
			t.Fatalf("unexpected source-duration quote: %#v, %v", quote, err)
		}
	}
	if _, err := videoBillingQuote(costs, channel, seedTranslationBillingEndpoint, "", 6, []byte(`{"duration":6}`)); err == nil {
		t.Fatal("unverified client duration bypassed the source billing path")
	}
	if _, err := videoModelCost(nil, channel, seedTranslationBillingEndpoint, "", 6, nil); err == nil {
		t.Fatal("unconfigured Seed translation was allowed through legacy billing")
	}
	if _, err := sourceVideoBillingQuote([]model.ModelCost{legacyTier}, channel, seedTranslationBillingEndpoint, 12); err == nil {
		t.Fatal("missing default price was accepted")
	}
	for _, invalid := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if _, err := sourceVideoBillingQuote(costs, channel, seedTranslationBillingEndpoint, invalid); err == nil {
			t.Errorf("invalid duration was accepted: %v", invalid)
		}
	}
	price.Model = "other-video"
	if err := validateModelBillingRules([]model.ModelCost{price}); err == nil {
		t.Fatal("new rule accepted an unreviewed endpoint")
	}
}
