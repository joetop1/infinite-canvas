package service

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestGeminiFamilyStagesExactFieldsAndDeduplicatesStoredMedia(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	const site = "https://canvas.example/api/files/"
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "test-key"}
	for _, mode := range []string{"edit", "extend", "reference-to-video", "upscale"} {
		t.Run(mode, func(t *testing.T) {
			input := map[string]any{"video_url": site + "video/content", "resolution": "720p"}
			wantCalls := []string{"video"}
			if mode == "reference-to-video" {
				input = map[string]any{"image_urls": []string{site + "image-a/content", site + "image-b/content", site + "image-a/content"}, "reference_video_urls": []string{site + "video/content", site + "video/content"}, "prompt": "scene"}
				wantCalls = []string{"image-a", "image-b", "video"}
			}
			body, _ := json.Marshal(input)
			calls := []string{}
			upload := func(_ context.Context, got model.ModelChannel, id string) (string, error) {
				if got.APIKey != "test-key" || got.BaseURL != channel.BaseURL {
					t.Fatal("staging channel changed")
				}
				calls = append(calls, id)
				return "https://cdn.example/" + id, nil
			}
			data, err := stageFalEditMedia(context.Background(), channel, prefix+mode, []string{"canvas.example"}, body, upload)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(calls, wantCalls) {
				t.Fatalf("uploads %v, want %v", calls, wantCalls)
			}
			var got map[string]any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if mode == "reference-to-video" {
				if !reflect.DeepEqual(got["image_urls"], []any{"https://cdn.example/image-a", "https://cdn.example/image-b", "https://cdn.example/image-a"}) || !reflect.DeepEqual(got["reference_video_urls"], []any{"https://cdn.example/video", "https://cdn.example/video"}) {
					t.Fatalf("reference order or duplicates changed: %#v", got)
				}
			} else if got["video_url"] != "https://cdn.example/video" {
				t.Fatalf("source video not staged: %#v", got)
			}
		})
	}
}

func TestGeminiFamilyStagingLeavesExternalAndUnreviewedInputsUntouched(t *testing.T) {
	const modelName = "google/gemini-omni-flash/v1.2/edit"
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run"}
	upload := func(context.Context, model.ModelChannel, string) (string, error) {
		t.Fatal("unexpected stored-media upload")
		return "", nil
	}
	external := []byte(`{"video_url":"https://remote.example/source.mp4","prompt":"edit","resolution":"720p"}`)
	data, err := stageFalEditMedia(context.Background(), channel, modelName, []string{"canvas.example"}, external, upload)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	if got["video_url"] != "https://remote.example/source.mp4" {
		t.Fatal("external URL rewritten")
	}
	for _, name := range []string{modelName + "/unknown", "google/gemini-omni-flash/v1.2/image-to-video"} {
		body := []byte(`{"video_url":"https://canvas.example/api/files/video/content"}`)
		data, err := stageFalEditMedia(context.Background(), channel, name, []string{"canvas.example"}, body, upload)
		if err != nil || string(data) != string(body) {
			t.Fatalf("unreviewed endpoint broadened: %s %v", data, err)
		}
	}
	channel.Protocol = "openai"
	data, err = stageFalEditMedia(context.Background(), channel, modelName, []string{"canvas.example"}, external, upload)
	if err != nil || string(data) != string(external) {
		t.Fatal("non-Fal staging broadened")
	}
}

func TestGeminiFamilyStagingRejectsGatewaysAndMalformedFields(t *testing.T) {
	const name = "google/gemini-omni-flash/v1.2/extend"
	upload := func(context.Context, model.ModelChannel, string) (string, error) {
		t.Fatal("gateway received stored media")
		return "", nil
	}
	for _, base := range []string{"https://gateway.example", "http://queue.fal.run", "https://queue.fal.run.evil.example"} {
		_, err := stageFalEditMedia(context.Background(), model.ModelChannel{Protocol: "fal", BaseURL: base}, name, []string{"canvas.example"}, []byte(`{"video_url":"https://canvas.example/api/files/video/content"}`), upload)
		if err == nil || !strings.Contains(err.Error(), "Fal 官方") {
			t.Fatalf("unsafe staging gateway accepted: %s %v", base, err)
		}
	}
	for _, test := range []struct{ name, body string }{{name, `{"video_url":["https://remote.example/source.mp4"]}`}, {"google/gemini-omni-flash/v1.2/reference-to-video", `{"image_urls":"https://remote.example/a.png"}`}} {
		_, err := stageFalEditMedia(context.Background(), model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run"}, test.name, nil, []byte(test.body), upload)
		if err == nil {
			t.Fatal("malformed staging field accepted")
		}
	}
}
