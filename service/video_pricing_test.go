package service

import (
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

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
