package service

import (
	"context"
	"reflect"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

const nanoUpsampleEndpoint = "google/nano-banana-3/upsample"

// Based on the input contract documented by Fal for Nano Banana 3 Upsample.
const nanoUpsampleOpenAPI = `{
  "info":{"x-fal-metadata":{"category":"image-to-image"}},
  "paths":{"/google/nano-banana-3/upsample":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/UpsampleInput"}}}}}}},
  "components":{"schemas":{"UpsampleInput":{
    "type":"object","required":["image_urls"],
    "properties":{
      "image_urls":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":14},
      "resolution":{"type":"string","enum":["2K","4K","8K"],"default":"2K"},
      "output_format":{"type":"string","enum":["jpeg","png","webp"],"default":"png"},
      "safety_tolerance":{"type":"string","enum":["1","2","3","4","5","6"],"default":"4"},
      "sync_mode":{"type":"boolean"}
    }
  }}}
}`

func nanoUpsamplePolicyFixture(t *testing.T, policy model.ImageUpscalePolicy) (*mediaContractEntry, model.ModelChannel) {
	t.Helper()
	legacy, channel := providerContractFixture(t, nanoUpsampleEndpoint, []byte(nanoUpsampleOpenAPI))
	if legacy.Description.Status != "unadapted" || legacy.Description.Mode != "" {
		t.Fatalf("promptless model was enabled without a policy: %#v", legacy.Description)
	}
	channel.ID = "fixture-fal-upsample"
	channel.APIKey = "fixture-key"
	channel.Enabled = true
	channel.Models = []string{nanoUpsampleEndpoint}
	channel.ImageUpscalePolicies = map[string]model.ImageUpscalePolicy{nanoUpsampleEndpoint: policy}
	key := mediaContractKey(channel, nanoUpsampleEndpoint)
	mediaContracts.Lock()
	before, existed := mediaContracts.Entries[key]
	delete(mediaContracts.Entries, key)
	mediaContracts.Unlock()
	t.Cleanup(func() {
		mediaContracts.Lock()
		defer mediaContracts.Unlock()
		if existed {
			mediaContracts.Entries[key] = before
		} else {
			delete(mediaContracts.Entries, key)
		}
	})
	return loadMediaContract(channel, nanoUpsampleEndpoint), channel
}

func TestImageUpscaleConfiguredContractMapsOnlyApprovedInputs(t *testing.T) {
	policy := model.ImageUpscalePolicy{MaxInputImages: 2, Resolutions: []string{"2K", "4k"}, DefaultResolution: "4k"}
	entry, channel := nanoUpsamplePolicyFixture(t, policy)
	description := entry.Description
	if description.Status != "ready" || description.Mode != model.MediaContractModeImageUpscale || !description.RequiresReference ||
		description.MaxReferences != 2 || description.Bindings["resolution"].Default != "4K" ||
		!reflect.DeepEqual(description.Bindings["resolution"].Values, []any{"2K", "4K"}) {
		t.Fatalf("unexpected description: %#v", description)
	}
	sources := []string{"https://example.com/a.png", "https://example.com/b.png"}
	body := map[string]any{"image": sources, "prompt": "ignored", "output_format": "webp", "n": 10}
	out, err := PrepareMediaContractInput(channel, nanoUpsampleEndpoint, "/images/edits", body, nil)
	if err != nil || !reflect.DeepEqual(out, map[string]any{"image_urls": []any{sources[0], sources[1]}, "resolution": "4K", "output_format": "webp", "safety_tolerance": "4"}) {
		t.Fatalf("unexpected provider body: %#v, %v", out, err)
	}
	body["resolution_name"] = "2k"
	out, err = PrepareMediaContractInput(channel, nanoUpsampleEndpoint, "/images/edits", body, nil)
	if err != nil || out["resolution"] != "2K" {
		t.Fatalf("approved explicit tier not mapped: %#v, %v", out, err)
	}

	for _, test := range []struct {
		name, path string
		body       map[string]any
		overrides  map[string]any
	}{
		{"unselected official resolution", "/images/edits", map[string]any{"image": sources, "resolution_name": "8K"}, nil},
		{"missing input", "/images/edits", map[string]any{}, nil},
		{"above configured count", "/images/edits", map[string]any{"image": append(sources, "https://example.com/c.png")}, nil},
		{"wrong endpoint", "/images/generations", map[string]any{"image": sources}, nil},
		{"overridden tier", "/images/edits", map[string]any{"image": sources}, map[string]any{"resolution": "8K"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if result, err := PrepareMediaContractInput(channel, nanoUpsampleEndpoint, test.path, test.body, test.overrides); err == nil {
				t.Fatalf("unsupported request accepted: %#v", result)
			}
		})
	}
	tooMany := model.ImageUpscalePolicy{MaxInputImages: 15, Resolutions: []string{"2K"}, DefaultResolution: "2K"}
	channel.ImageUpscalePolicies[nanoUpsampleEndpoint] = tooMany
	if entry := fetchMediaContract(context.Background(), channel, nanoUpsampleEndpoint); entry.Description.Status != "unadapted" {
		t.Fatalf("policy beyond official count was accepted: %#v", entry.Description)
	}
}

func TestImageUpscaleQuoteUsesSelectedTierAndReturnedCount(t *testing.T) {
	_, channel := nanoUpsamplePolicyFixture(t, model.ImageUpscalePolicy{MaxInputImages: 2, Resolutions: []string{"2K", "4K"}, DefaultResolution: "2K"})
	billing := RequestBilling{name: nanoUpsampleEndpoint, Rule: model.BillingRulePerImage, costs: []model.ModelCost{
		{Model: nanoUpsampleEndpoint, Credits: 7.5, BillingRule: model.BillingRulePerImage},
		{Model: nanoUpsampleEndpoint, Resolution: "4K", Credits: 12, BillingRule: model.BillingRulePerImage},
	}}
	providerPayload := map[string]any{"image_urls": []string{"https://example.com/a.png", "https://example.com/b.png"}, "resolution": "4K"}
	quote, err := billing.ImagePolicyQuote(channel, providerPayload)
	if err != nil || quote.Reserve != 24 {
		t.Fatalf("expected two outputs at the 4K rate: %#v, %v", quote, err)
	}
	if final, err := quote.FinalCredits(1); err != nil || final != 12 {
		t.Fatalf("expected one returned output to cost 12: %v, %v", final, err)
	}
	if err := billing.ValidateImageUpscaleBilling(channel); err == nil {
		t.Fatal("all configured tiers must have a price before saving")
	}
	providerPayload["resolution"] = "2K"
	if quote, err := billing.ImagePolicyQuote(channel, providerPayload); err == nil {
		t.Fatalf("missing tier must not use the default price: %#v", quote)
	}
	fixed := RequestBilling{name: nanoUpsampleEndpoint, Rule: model.BillingRulePerRequest, costs: []model.ModelCost{
		{Model: nanoUpsampleEndpoint, Credits: 9.19, BillingRule: model.BillingRulePerRequest},
	}}
	if err := fixed.ValidateImageUpscaleBilling(channel); err == nil {
		t.Fatal("multi-image upscale must not use fixed per-request price")
	}
	channel.ImageUpscalePolicies[nanoUpsampleEndpoint] = model.ImageUpscalePolicy{MaxInputImages: 1, Resolutions: []string{"2K"}, DefaultResolution: "2K"}
	if err := fixed.ValidateImageUpscaleBilling(channel); err != nil || fixed.Rate("") != 9.19 {
		t.Fatalf("single-image 2K request price should stay 9.19: %v", err)
	}
}
