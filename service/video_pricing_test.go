package service

import (
	"math"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestActualVideoBillingQuoteSnapshotsPreparedRequestAndFactor(t *testing.T) {
	channel := billingFixtureChannel()
	costs := []model.ModelCost{
		{Model: geminiActualVideoModel, Credits: 12.29, BillingMode: "fal_actual", BillingMultiplier: 1.5},
		{Model: geminiActualVideoModel, Resolution: "4k", Credits: 36.86, BillingMode: "fal_actual", BillingMultiplier: 1.5},
	}
	quote, err := videoBillingQuote(costs, channel, geminiActualVideoModel, "360", 3, []byte(`{"duration":10,"resolution":"4k","image_url":"start","end_image_url":"end"}`))
	if err != nil || quote.Credits != 368.6 || quote.BillingMultiplier != 1.5 || quote.BillingMode != "fal_actual" || quote.BillingChannelFingerprint != FalBillingChannelFingerprint(channel, geminiActualVideoModel) {
		t.Fatalf("quote=%+v err=%v", quote, err)
	}
	for _, body := range []string{
		`{"duration":2,"resolution":"720p","image_url":"start"}`,
		`{"duration":16,"resolution":"720p","image_url":"start"}`,
		`{"duration":3.5,"resolution":"720p","image_url":"start"}`,
		`{"duration":8,"resolution":"480p","image_url":"start"}`,
		`{"duration":8,"resolution":"720p"}`,
		`{"duration":11,"resolution":"720p","image_url":"start","end_image_url":"end"}`,
	} {
		if _, err := videoBillingQuote(costs, channel, geminiActualVideoModel, "720", 8, []byte(body)); err == nil {
			t.Fatalf("invalid prepared payload accepted: %s", body)
		}
	}
	for _, invalid := range []model.ModelChannel{{Protocol: "fal", BaseURL: "https://gateway.example", APIKey: "fixture"}, {Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture", ParameterTranslation: "custom"}} {
		if _, err := videoBillingQuote(costs, invalid, geminiActualVideoModel, "720", 8, nil); err == nil {
			t.Fatal("unsupported actual billing channel accepted")
		}
	}
	if _, err := videoModelCost(costs, channel, geminiActualVideoModel, "720", 8, nil); err == nil {
		t.Fatal("legacy billing path bypassed actual settlement")
	}
	costs[1].BillingMultiplier = 2
	if _, err := actualVideoBillingMultiplier(costs, geminiActualVideoModel); err == nil {
		t.Fatal("conflicting factors accepted")
	}
	for _, factor := range []float64{0, -1, 1001, math.NaN(), math.Inf(1)} {
		if _, err := actualVideoBillingMultiplier([]model.ModelCost{{Model: geminiActualVideoModel, BillingMode: "fal_actual", BillingMultiplier: factor}}, geminiActualVideoModel); err == nil {
			t.Fatalf("invalid factor accepted: %v", factor)
		}
	}
	if _, err := actualVideoBillingMultiplier([]model.ModelCost{{Model: "other", BillingMode: "fal_actual", BillingMultiplier: 1.5}}, "other"); err == nil {
		t.Fatal("unreviewed endpoint accepted")
	}
}

func TestVideoCompositePricingUsesSubmittedInput(t *testing.T) {
	name := "xai/grok-imagine-video/v1.5/lite/image-to-video"
	costs := []model.ModelCost{
		{Model: name, Credits: 4.5, InputImageCredits: 1.5},
		{Model: name, Resolution: "480", Credits: 3, InputImageCredits: 1.5},
		{Model: name, Resolution: "720p", Credits: 4.5, InputImageCredits: 1.5},
		{Model: name, Resolution: "1080", Credits: 21, InputImageCredits: 1.5},
	}
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run"}
	for _, test := range []struct {
		body string
		want float64
	}{
		{`{"duration":5,"resolution":"480p","image_url":"https://example.com/start.png"}`, 16.5},
		{`{"duration":5,"resolution":"720p","image_url":"https://example.com/start.png"}`, 24},
		{`{"duration":5,"resolution":"1080p","image_url":"https://example.com/start.png"}`, 106.5},
		{`{"duration":6,"resolution":"720p","image_url":"https://example.com/start.png"}`, 28.5},
	} {
		// The original request's duration/resolution are deliberately different:
		// model defaults or overrides must be billed exactly as prepared upstream.
		got, err := videoModelCost(costs, channel, name, "480", 1, []byte(test.body))
		if err != nil || got != test.want {
			t.Fatalf("cost %v, want %v, error %v", got, test.want, err)
		}
	}
	for _, body := range []string{
		`{"duration":5,"resolution":"720p"}`,
		`{"duration":0,"resolution":"720p","image_url":"start"}`,
		`{"duration":5.5,"resolution":"720p","image_url":"start"}`,
		`{"duration":5,"resolution":"4k","image_url":"start"}`,
		`{"duration":5,"resolution":"720p","image_url":"start","end_image_url":"end"}`,
		`{"duration":5,"resolution":"720p","image_url":"start","keyframes":[{"image_url":"mid"}]}`,
	} {
		if _, err := videoModelCost(costs, channel, name, "720", 5, []byte(body)); err == nil {
			t.Fatalf("unbillable request accepted: %s", body)
		}
	}
	for _, channel := range []model.ModelChannel{{Protocol: "openai"}, {Protocol: "fal", ParameterTranslation: "custom"}} {
		if _, err := videoModelCost(costs, channel, name, "720", 5, nil); err == nil {
			t.Fatal("unsupported composite channel accepted")
		}
		// A legacy default without an image fee must not bypass a synced tier's fee.
		if _, err := videoModelCost(costs[1:], channel, name, "", 5, nil); err == nil {
			t.Fatal("unsupported channel bypassed fee using unsynced default")
		}
	}
}

func TestVideoPricingPreservesSimpleAndZeroPrices(t *testing.T) {
	name := "xai/grok-imagine-video/v1.5/lite/text-to-video"
	costs := []model.ModelCost{{Model: name, Resolution: "720", Credits: 4.5}, {Model: "old", Credits: 3}, {Model: "old", Credits: 4}, {Model: "old", Resolution: "720", Credits: 0}}
	got, err := videoModelCost(costs, model.ModelChannel{Protocol: "fal"}, name, "480", 1, []byte(`{"duration":5,"resolution":"720p"}`))
	if err != nil || got != 22.5 {
		t.Fatalf("text-to-video cost %v error %v", got, err)
	}
	for _, test := range []struct {
		resolution string
		want       float64
	}{{"1080p", 20}, {"720p", 0}} {
		got, err = videoModelCost(costs, model.ModelChannel{Protocol: "fal"}, "old", test.resolution, 5, nil)
		if err != nil || got != test.want {
			t.Fatalf("legacy price %v error %v", got, err)
		}
	}
	costs = append(costs, model.ModelCost{Model: "unknown", Credits: 3, InputImageCredits: 1.5})
	if _, err := videoModelCost(costs, model.ModelChannel{Protocol: "fal"}, "unknown", "", 5, nil); err == nil {
		t.Fatal("unknown image billing accepted")
	}
}

func TestActualVideoBillingSettingsRejectZeroReserveWithSafeDetail(t *testing.T) {
	for _, resolution := range []string{"", "1080"} {
		err := validateActualVideoModelCosts([]model.ModelCost{{Model: geminiActualVideoModel, Resolution: resolution, BillingMode: "fal_actual", BillingMultiplier: 1.5, Credits: 0}})
		safe, ok := err.(interface{ SafeMessage() string })
		if !ok || !strings.Contains(safe.SafeMessage(), geminiActualVideoModel) || !strings.Contains(safe.SafeMessage(), "预扣秒价必须大于 0") {
			t.Fatalf("missing safe actionable validation: %v", err)
		}
		if resolution == "" {
			resolution = "默认价"
		}
		if !strings.Contains(safe.SafeMessage(), "（"+resolution+"）") {
			t.Fatal("missing price tier")
		}
	}
	if err := validateActualVideoModelCosts([]model.ModelCost{{Model: "free-legacy", Credits: 0}, {Model: geminiActualVideoModel, Resolution: "720", Credits: 12.29, BillingMode: "fal_actual", BillingMultiplier: 1.5}}); err != nil {
		t.Fatal(err)
	}
	err := validateActualVideoModelCosts([]model.ModelCost{{Model: geminiActualVideoModel, Credits: 12.29, BillingMode: "fal_actual", BillingMultiplier: 1.5}, {Model: geminiActualVideoModel, Resolution: "720", Credits: 12.29, BillingMode: "fal_actual", BillingMultiplier: 2}})
	if _, ok := err.(interface{ SafeMessage() string }); !ok {
		t.Fatal("conflicting factors need a safe validation message")
	}
}

func TestGeminiFamilyActualQuotesUseReviewedReserveBasis(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	channel := billingFixtureChannel()
	for _, tc := range []struct {
		mode, body string
		want       float64
	}{
		{"edit", `{"prompt":"edit","resolution":"720p","video_url":"https://example.com/v"}`, 184.35},
		{"upscale", `{"resolution":"1080p","video_url":"https://example.com/v"}`, 184.35},
		{"extend", `{"prompt":"continue","duration":8,"resolution":"720p","video_url":"https://example.com/v"}`, 98.32},
		{"reference-to-video", `{"prompt":"scene","duration":3,"resolution":"720p","aspect_ratio":"16:9","image_urls":["https://example.com/i"]}`, 36.87},
	} {
		name := prefix + tc.mode
		costs := []model.ModelCost{{Model: name, Resolution: "720", Credits: 12.29, BillingMode: "fal_actual", BillingMultiplier: 1.5}, {Model: name, Resolution: "1080", Credits: 12.29, BillingMode: "fal_actual", BillingMultiplier: 1.5}}
		quote, err := videoBillingQuote(costs, channel, name, "360", 1, []byte(tc.body))
		if err != nil || quote.Credits != tc.want || quote.BillingMode != "fal_actual" || quote.BillingMultiplier != 1.5 || quote.BillingChannelFingerprint != FalBillingChannelFingerprint(channel, name) {
			t.Fatalf("%s quote=%+v err=%v", tc.mode, quote, err)
		}
		if err := validateActualVideoModelCosts(costs); err != nil {
			t.Fatal(err)
		}
		if _, err := videoBillingQuote(nil, channel, name, "720", 8, []byte(tc.body)); err == nil {
			t.Fatal("missing sync configuration allowed a free request")
		}
		if _, err := videoModelCost(costs, channel, name, "720", 8, nil); err == nil {
			t.Fatal("legacy path bypassed full bill settlement")
		}
	}
}

func TestGeminiFamilyBillingRejectsQueryIdentity(t *testing.T) {
	name := "google/gemini-omni-flash/v1.2/edit?custom=1"
	if err := validateActualVideoModelCosts([]model.ModelCost{{Model: name, Credits: 12.29, BillingMode: "fal_actual", BillingMultiplier: 1.5}}); err == nil {
		t.Fatal("billing identity with unmatchable provider suffix accepted")
	}
}
