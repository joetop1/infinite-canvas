package service

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestSeedTranslationMapsOfficialSchemaWithoutGenerationControls(t *testing.T) {
	data, err := os.ReadFile("testdata/seed-audio-1.5-video-translation.json")
	if err != nil {
		t.Fatal(err)
	}
	entry, channel := providerContractFixture(t, seedAudioVideoTranslation, data)
	channel.StrictContracts = false
	if entry.Description.Status != "ready" || !entry.Description.RequiresReference ||
		entry.Description.ReferenceMinSeconds != 4 || entry.Description.ReferenceMaxSeconds != 360 ||
		len(entry.Description.Bindings["target_language"].Values) != 30 {
		t.Fatalf("Seed Audio contract not ready: %#v", entry.Description)
	}
	const source = "https://example.com/source.mov"
	body := map[string]any{"model": seedAudioVideoTranslation, "video_reference[]": []any{source}, "target_language": "pt-BR"}
	got, err := PrepareMediaContractInput(channel, seedAudioVideoTranslation, "/videos", body, nil)
	want := map[string]any{"video_url": source, "target_language": "pt-BR"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected provider input: %v (%v)", got, err)
	}
	for _, test := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"unsupported language", func(body map[string]any) { body["target_language"] = "xx" }},
		{"missing language", func(body map[string]any) { delete(body, "target_language") }},
		{"two videos", func(body map[string]any) { body["video_reference[]"] = []any{source, source} }},
		{"client supplied duration", func(body map[string]any) { body["seconds"] = 4 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			bad := map[string]any{"video_reference[]": []any{source}, "target_language": "en"}
			test.edit(bad)
			if _, err := PrepareMediaContractInput(channel, seedAudioVideoTranslation, "/videos", bad, nil); err == nil {
				t.Fatal("accepted invalid translation request")
			}
		})
	}
	if _, err := PrepareMediaContractInput(channel, seedAudioVideoTranslation+"?target_language=fr", "/videos", body, map[string]any{"target_language": "fr"}); err == nil {
		t.Fatal("accepted a model query override")
	}
}

func TestSeedTranslationSourceMetadataBounds(t *testing.T) {
	for _, test := range []struct {
		name, metadata string
		want           float64
	}{
		{"exact duration", `{"format":{"duration":"61.23","tags":{"major_brand":"qt  "}},"streams":[{"width":720,"height":1280,"avg_frame_rate":"30000/1001"}]}`, 61.23},
		{"minimum duration", `{"format":{"duration":"4"},"streams":[{"width":640,"height":360,"avg_frame_rate":"12/1"}]}`, 4},
		{"maximum duration", `{"format":{"duration":"360"},"streams":[{"width":1920,"height":1080,"avg_frame_rate":"60/1"}]}`, 360},
		{"long source", `{"format":{"duration":"360.000001"},"streams":[{"width":640,"height":360,"avg_frame_rate":"30/1"}]}`, 0},
		{"unknown duration", `{"format":{"duration":"NaN"},"streams":[{"width":640,"height":360,"avg_frame_rate":"30/1"}]}`, 0},
		{"unknown frame rate", `{"format":{"duration":"60"},"streams":[{"width":640,"height":360,"avg_frame_rate":"0/0"}]}`, 0},
		{"excessive dimensions", `{"format":{"duration":"60"},"streams":[{"width":3840,"height":2160,"avg_frame_rate":"30/1"}]}`, 0},
		{"unsupported aspect ratio", `{"format":{"duration":"60"},"streams":[{"width":3840,"height":480,"avg_frame_rate":"30/1"}]}`, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var result seedAudioVideoProbe
			if err := json.Unmarshal([]byte(test.metadata), &result); err != nil {
				t.Fatal(err)
			}
			duration, _, err := validateSeedAudioTranslationVideo(result)
			if duration != test.want || (err == nil) != (test.want > 0) {
				t.Fatalf("duration %v, error %v, want %v", duration, err, test.want)
			}
		})
	}
}

func TestSeedTranslationCancellationRetainsAcceptedRequest(t *testing.T) {
	input := VideoGenerationInput{
		Model: seedAudioVideoTranslation, BillingRule: model.BillingRuleFalActualSourceVideo,
		BillingMode: model.BillingRuleFalActual, BillingChannelFingerprint: "verified-channel",
	}
	if !canRetainCancelledFalSubmission(input, VideoSubmission{Accepted: true, UpstreamTaskID: "official-request"}, nil) {
		t.Fatal("accepted request lost its settlement reference")
	}
	if !canFinalizeCancelledFalRejection(input, VideoSubmission{Rejected: true}, nil) {
		t.Fatal("a known unsent submission could not refund the reserve")
	}
}
