package service

import (
	"fmt"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

const seedream55 = "bytedance/seedream/v5.5/"

func seedreamImageBillingFixture(t *testing.T, endpoint, rule string, policy model.ImagePricingPolicy) (RequestBilling, model.ModelChannel) {
	t.Helper()
	name := seedream55 + endpoint
	fields := `"image_size":{"default":"auto_2K","anyOf":[{"type":"object","required":["width","height"],"properties":{"width":{"type":"integer"},"height":{"type":"integer"}}},{"type":"string","enum":["auto_1K","auto_1.5K","auto_2K","square_hd"]}]},"num_images":{"type":"integer","minimum":1,"maximum":6,"default":1}`
	if endpoint == "edit" {
		fields += `,"image_urls":{"type":"array","items":{"type":"string"},"maxItems":10}`
	}
	if endpoint == "layerize" {
		fields = `"image_size":{"type":"string","enum":["auto","auto_1K","auto_1.5K","auto_2K"],"default":"auto"},"image_url":{"type":"string"},"max_images":{"type":"integer","minimum":1,"maximum":100,"default":30}`
	}
	data := fmt.Sprintf(`{"info":{"x-fal-metadata":{"category":"text-to-image"}},"paths":{"/%s":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}}},"components":{"schemas":{"Input":{"type":"object","properties":{"prompt":{"type":"string"},"sync_mode":{"type":"boolean"},%s}}}}}`, name, fields)
	entry, channel := providerContractFixture(t, name, []byte(data))
	if entry.Description.Status != "ready" {
		t.Fatalf("spec: %+v", entry.Description)
	}
	costs := []model.ModelCost{{Model: name, BillingRule: rule, ImagePricing: &policy}}
	return RequestBilling{name: name, costs: costs, Rule: rule}, channel
}

func seedreamGenPricing() model.ImagePricingPolicy {
	return model.ImagePricingPolicy{Tiers: []model.ImagePricingTier{
		{MaxPixels: 2_601_123, Credits: 4.5, Sizes: []string{"auto_1K", "auto_1.5K"}},
		{MaxPixels: 4_624_220, Credits: 7.875, Sizes: []string{"auto_2K"}},
		{MaxPixels: 8_294_400, Credits: 17.775},
	}}
}

func TestSeedream55ImagePixelPricing(t *testing.T) {
	billing, channel := seedreamImageBillingFixture(t, "text-to-image", model.BillingRuleImagePixels, seedreamGenPricing())
	for _, example := range []struct {
		size      string
		requested int
		returned  int
		reserve   float64
		final     float64
	}{
		{"1024x1024", 1, 1, 4.50, 4.50},
		{"2048x2048", 2, 1, 15.75, 7.88},
		{"3840x2160", 2, 2, 35.55, 35.55},
		{"auto", 1, 1, 7.88, 7.88},
	} {
		payload, err := PrepareMediaContractInput(channel, billing.name, "/images/generations", map[string]any{"prompt": "test", "size": example.size, "n": example.requested}, nil)
		if err != nil {
			t.Fatal(err)
		}
		quote, err := billing.ImagePolicyQuote(channel, payload)
		if err != nil || quote.Reserve != example.reserve {
			t.Fatalf("%s reserve=%v err=%v", example.size, quote.Reserve, err)
		}
		if final, err := quote.FinalCredits(example.returned); err != nil || final != example.final {
			t.Fatalf("%s final=%v err=%v", example.size, final, err)
		}
	}
	for _, pixels := range []struct {
		area int
		rate float64
	}{{2_601_123, 4.5}, {2_601_124, 7.875}, {4_624_220, 7.875}, {4_624_221, 17.775}, {8_294_400, 17.775}} {
		rate, err := imagePricingRate(seedreamGenPricing().Tiers, map[string]any{"width": pixels.area, "height": 1})
		if err != nil || rate != pixels.rate {
			t.Fatalf("area=%d rate=%v err=%v", pixels.area, rate, err)
		}
	}
	for _, size := range []any{"auto", "square_hd", map[string]any{"width": 3841, "height": 2160}} {
		if _, err := billing.ImagePolicyQuote(channel, map[string]any{"image_size": size}); err == nil {
			t.Fatalf("accepted unpriced size %v", size)
		}
	}
}

func TestSeedream55EditAddsReferencesToEachOutput(t *testing.T) {
	policy := seedreamGenPricing()
	policy.InputImageCredits = 1.8
	billing, channel := seedreamImageBillingFixture(t, "edit", model.BillingRuleImagePixelsWithReferences, policy)
	payload := map[string]any{"image_size": "auto_2K", "num_images": 2, "image_urls": []any{"https://example.test/1.png", "https://example.test/2.png"}}
	quote, err := billing.ImagePolicyQuote(channel, payload)
	if err != nil || quote.Reserve != 22.95 {
		t.Fatalf("reserve=%v err=%v", quote.Reserve, err)
	}
	if final, err := quote.FinalCredits(1); err != nil || final != 11.48 {
		t.Fatalf("final=%v err=%v", final, err)
	}
	delete(payload, "image_urls")
	if _, err := billing.ImagePolicyQuote(channel, payload); err == nil {
		t.Fatal("edit accepted no references")
	}
}

func TestSeedream55LayerizeSettlesReturnedBaseAndLayers(t *testing.T) {
	policy := model.ImagePricingPolicy{
		Tiers: []model.ImagePricingTier{
			{MaxPixels: 2_610_000, Credits: 4.5, Sizes: []string{"auto_1K", "auto_1.5K"}},
			{MaxPixels: 8_294_400, Credits: 6.075, Sizes: []string{"auto_2K"}},
		},
		InputImageCredits: 1.8, MaxOutputImages: 3, DefaultSize: "auto_2K",
	}
	billing, channel := seedreamImageBillingFixture(t, "layerize", model.BillingRuleImageResultCount, policy)
	payload := map[string]any{"image_size": "auto", "max_images": 30, "image_url": "https://example.test/source.png"}
	quote, err := billing.ImagePolicyQuote(channel, payload)
	if err != nil || quote.Reserve != 20.03 || payload["max_images"] != float64(3) || payload["image_size"] != "auto_2K" {
		t.Fatalf("reserve=%v payload=%v err=%v", quote.Reserve, payload, err)
	}
	// Settings changed during generation cannot change the in-flight quote.
	policy.Tiers[1].Credits = 12
	if final, err := quote.FinalCredits(2); err != nil || final != 13.95 {
		t.Fatalf("final=%v err=%v", final, err)
	}
	for _, count := range []int{0, 4} {
		if _, err := quote.FinalCredits(count); err == nil {
			t.Fatalf("unexpected settlement for %d images", count)
		}
	}
	if _, err := billing.ImagePolicyQuote(channel, map[string]any{"image_url": "https://example.test/source.png", "sync_mode": true}); err == nil {
		t.Fatal("sync_mode accepted")
	}
}

func TestImageBillingPolicyValidationAndLegacyPriceIsolation(t *testing.T) {
	policy := seedreamGenPricing()
	const name = seedream55 + "text-to-image"
	const legacy = "legacy/image"
	costs := []model.ModelCost{
		{Model: legacy, Credits: 2, BillingRule: model.BillingRulePerImage},
		{Model: legacy, Resolution: "2k", Credits: 3, BillingRule: model.BillingRulePerImage},
		{Model: name, Credits: 7.88, BillingRule: model.BillingRuleImagePixels, ImagePricing: &policy},
		{Model: name, Resolution: "4k", Credits: 0, BillingRule: model.BillingRuleImagePixels},
	}
	if err := validateModelBillingRules(costs); err != nil {
		t.Fatal(err)
	}
	if err := validateImagePricingChannels(costs, []model.ModelChannel{{Protocol: "fal", Enabled: true, Models: []string{name}}}); err == nil {
		t.Fatal("enabled unreviewed channel was accepted")
	}
	billing := RequestBilling{name: legacy, costs: costs, Rule: model.BillingRulePerImage}
	if got, err := billing.ImageCredits(model.ModelChannel{}, map[string]any{"n": 2, "size": "2K"}); err != nil || got != 6 {
		t.Fatalf("legacy credits=%v err=%v", got, err)
	}
	policy.Tiers[1].Sizes = append(policy.Tiers[1].Sizes, "AUTO_1K")
	if err := validateModelBillingRules(costs); err == nil {
		t.Fatal("ambiguous official size accepted")
	}
}
