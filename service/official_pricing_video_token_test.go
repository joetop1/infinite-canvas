package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

const flashVideoPriceDetails = "For 480p, your request will cost roughly $0.1345 per second of generated video, and for 720p, you will be charged roughly $0.3024 per second of generated video. Your request will cost $0.014 per 1,000 tokens. The number of tokens is roughly given by (height of output video * width of output video * (input video duration + output video duration) * 24) / 1024."
const flashVideoReferencePriceDetails = " If video inputs are provided the price is multiplied by 0.614. With video inputs and 720p resolution, the price is roughly $0.1857 per second of generated video. With video references, you will be charged for both input and output videos."

func videoTokenPriceFixture(name, details string) (falUnitPrice, falPricePage) {
	price := 0.014
	return falUnitPrice{EndpointID: name, Currency: "USD", Unit: "1000 tokens", Price: &price},
		falPricePage{Details: details, ScopedDetails: true, Endpoint: name, Unit: "1000 tokens", Price: &price}
}

func videoTokenPricingChannel(name string, reference bool) model.ModelChannel {
	policy := model.VideoModelPolicy{AutoOutputSeconds: 30, OfficialPricing: model.VideoPolicyOfficialPricing{
		Kind: model.VideoPriceMappingFalToken, Resolutions: []string{"480p", "720p"},
	}}
	if reference {
		policy.VideoInputMultiplier = 0.614
		policy.Videos = &model.VideoPolicyMediaLimits{MaxItems: 5, MaxBytes: 200 << 20, MinSeconds: 1.8, MaxSeconds: 30.2, TotalSeconds: 30.2}
	}
	return model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "test", StrictContracts: true,
		Models: []string{name}, VideoPolicies: map[string]model.VideoModelPolicy{name: policy}}
}

func videoTokenPriceContract(outputs ...any) model.MediaContract {
	return model.MediaContract{Status: "ready", Capability: "video", Bindings: map[string]model.MediaContractField{
		"resolution": {Name: "resolution", Default: "720p", Values: outputs},
	}}
}

func TestOfficialVideoTokenPricingUsesReviewedEndpointAndExactTier(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reference bool
	}{
		{"bytedance/seedance-2.5/flash/text-to-video", false},
		{"bytedance/seedance-2.5/flash/image-to-video", false},
		{"bytedance/seedance-2.5/flash/reference-to-video", true},
		{"another-provider/another-video-endpoint", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := videoTokenPricingChannel(tc.name, tc.reference)
			details := flashVideoPriceDetails
			if tc.reference {
				details += flashVideoReferencePriceDetails
			}
			api, pageData := videoTokenPriceFixture(tc.name, details)
			// Exercise the real page decoder with another endpoint in the same stream.
			models := []map[string]any{
				{"id": "another/model", "modelUrl": "https://fal.run/another/model", "pricingInfoOverride": "Other terms"},
				{"id": tc.name, "modelUrl": "https://fal.run/" + tc.name, "pricingInfoOverride": details},
			}
			chunk, err := json.Marshal(map[string]any{"models": models, "publicEndpointBilling": pageData})
			if err != nil {
				t.Fatal(err)
			}
			frame, err := json.Marshal([]any{1, string(chunk)})
			if err != nil {
				t.Fatal(err)
			}
			page, err := parseFalPricePage([]byte("self.__next_f.push("+string(frame)+")"), tc.name)
			if err != nil || !page.ScopedDetails || page.Details != details {
				t.Fatalf("failed to isolate exact endpoint's official pricing: %#v %v", page, err)
			}
			cacheOfficialPriceContract(t, channel, tc.name, videoTokenPriceContract("480p", "720p"), time.Now().Add(time.Hour))
			rows := officialPriceProposalForChannel(channel, tc.name, api, page)
			expected := map[string]float64{"480": 0.1345, "720": 0.3024}
			if len(rows) != len(expected) {
				t.Fatalf("expected only the configured output tiers, got %#v", rows)
			}
			for _, row := range rows {
				price, ok := expected[row.Resolution]
				if !ok || row.Model != tc.name || !row.CanApply || row.USD == nil || *row.USD != price ||
					row.BillingRule != model.BillingRuleFalActual || row.BillingMode != model.BillingRuleFalActual ||
					row.Unit != "seconds" || row.InputImageUSD != nil || row.InputTokenUSDPerMillion != nil {
					t.Fatalf("invalid actual-cost estimate: %#v", row)
				}
			}
			if locked := officialPriceBillingAccess(rows, errors.New("test no billing access")); locked[0].CanApply || locked[1].CanApply {
				t.Fatalf("estimates bypassed billing access verification: %#v", locked)
			}
		})
	}
}

func TestOfficialVideoTokenPricingRejectsUnverifiedPriceMapping(t *testing.T) {
	const name = "bytedance/seedance-2.5/flash/reference-to-video"
	for _, tc := range []struct {
		label  string
		change func(*model.ModelChannel, *model.MediaContract, *falUnitPrice, *falPricePage)
	}{
		{"no policy", func(channel *model.ModelChannel, _ *model.MediaContract, _ *falUnitPrice, _ *falPricePage) {
			channel.VideoPolicies = nil
		}},
		{"other channel", func(channel *model.ModelChannel, _ *model.MediaContract, _ *falUnitPrice, _ *falPricePage) {
			channel.BaseURL = "https://example.com"
		}},
		{"missing reviewed output", func(_ *model.ModelChannel, contract *model.MediaContract, _ *falUnitPrice, _ *falPricePage) {
			*contract = videoTokenPriceContract("720p")
		}},
		{"unreviewed contract", func(_ *model.ModelChannel, contract *model.MediaContract, _ *falUnitPrice, _ *falPricePage) {
			contract.Status = "unadapted"
		}},
		{"not endpoint scoped", func(_ *model.ModelChannel, _ *model.MediaContract, _ *falUnitPrice, page *falPricePage) {
			page.ScopedDetails = false
		}},
		{"wrong API unit", func(_ *model.ModelChannel, _ *model.MediaContract, api *falUnitPrice, _ *falPricePage) {
			api.Unit = "seconds"
		}},
		{"wrong API rate", func(_ *model.ModelChannel, _ *model.MediaContract, api *falUnitPrice, _ *falPricePage) {
			api.Price = pricePointer(.012)
		}},
		{"unrecognized charge", func(_ *model.ModelChannel, _ *model.MediaContract, _ *falUnitPrice, page *falPricePage) {
			page.Details += " Extra charges apply."
		}},
		{"reference factor changed", func(_ *model.ModelChannel, _ *model.MediaContract, _ *falUnitPrice, page *falPricePage) {
			page.Details = strings.Replace(page.Details, "0.614", "0.700", 1)
		}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			channel := videoTokenPricingChannel(name, true)
			contract := videoTokenPriceContract("480p", "720p")
			api, page := videoTokenPriceFixture(name, flashVideoPriceDetails+flashVideoReferencePriceDetails)
			tc.change(&channel, &contract, &api, &page)
			cacheOfficialPriceContract(t, channel, name, contract, time.Now().Add(time.Hour))
			rows := officialPriceProposalForChannel(channel, name, api, page)
			if len(rows) != 1 || rows[0].CanApply || rows[0].USD != nil {
				t.Fatalf("unverified estimates accepted: %#v", rows)
			}
		})
	}
}
