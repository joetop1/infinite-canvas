package handler

import (
	"encoding/json"
	"net/url"
	"reflect"
	"testing"
)

func TestFalGeminiFamilyMapsCanonicalInputsAndFinalOverrides(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	const video = "https://example.com/video.mp4"
	for _, test := range []struct {
		mode   string
		body   map[string]any
		params url.Values
		want   map[string]any
	}{
		{"edit", map[string]any{"prompt": "anime", "video_reference[]": []string{video}, "seconds": "11", "resolution_name": "360"}, nil, map[string]any{"prompt": "anime", "video_url": video, "resolution": "360p"}},
		{"extend", map[string]any{"prompt": "continue", "video_reference[]": []string{video}}, nil, map[string]any{"prompt": "continue", "video_url": video, "resolution": "720p", "duration": float64(8)}},
		{"upscale", map[string]any{"video_reference[]": []string{video}, "seconds": "15"}, nil, map[string]any{"video_url": video, "resolution": "1080p"}},
		{"reference-to-video", map[string]any{"prompt": "Use <IMAGE_REF_1> in <VIDEO_REF_0>", "input_reference[]": []string{"https://example.com/a.png", "https://example.com/b.png"}, "video_reference[]": []string{video}, "size": "9:16"}, nil, map[string]any{"prompt": "Use <IMAGE_REF_1> in <VIDEO_REF_0>", "image_urls": []any{"https://example.com/a.png", "https://example.com/b.png"}, "reference_video_urls": []any{video}, "aspect_ratio": "9:16", "resolution": "720p", "duration": float64(8)}},
		{"extend", map[string]any{"prompt": "continue", "video_reference[]": []string{video}, "seconds": "3", "resolution_name": "360"}, url.Values{"duration": {"10"}, "resolution": {"4K"}}, map[string]any{"prompt": "continue", "video_url": video, "resolution": "4k", "duration": float64(10)}},
		{"reference-to-video", map[string]any{"prompt": "scene", "input_reference[]": []string{"https://example.com/a.png"}, "seconds": "3"}, url.Values{"params": {`{"duration":15,"resolution":"1080p","aspect_ratio":"9:16"}`}}, map[string]any{"prompt": "scene", "image_urls": []any{"https://example.com/a.png"}, "aspect_ratio": "9:16", "resolution": "1080p", "duration": float64(15)}},
	} {
		t.Run(test.mode+test.params.Encode(), func(t *testing.T) {
			body, _ := json.Marshal(test.body)
			name := prefix + test.mode
			if len(test.params) > 0 {
				name += "?" + test.params.Encode()
			}
			data, err := normalizeFalDirectBody(body, "application/json", name, "/videos")
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("payload %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestFalGeminiFamilyRejectsDroppedMediaAndInvalidFinalParameters(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	const video = "https://example.com/video.mp4"
	for _, test := range []struct {
		label, mode string
		body        map[string]any
		params      url.Values
	}{
		{"two sources cannot become one", "edit", map[string]any{"prompt": "edit", "video_reference[]": []string{video, video}}, url.Values{"video_url": {video}}},
		{"unsupported image cannot be dropped", "edit", map[string]any{"prompt": "edit", "video_reference[]": []string{video}, "input_reference[]": []string{"https://example.com/a.png"}}, nil},
		{"unsupported audio cannot be dropped", "extend", map[string]any{"prompt": "continue", "video_reference[]": []string{video}, "audio_reference[]": []string{"file:///local.wav"}}, nil},
		{"unsupported first frame cannot be dropped", "reference-to-video", map[string]any{"prompt": "scene", "first_frame_url": "https://example.com/a.png"}, nil},
		{"invalid list item cannot be dropped", "reference-to-video", map[string]any{"prompt": "scene", "video_reference[]": []any{video, map[string]any{"url": video}}}, nil},
		{"upscale cannot ignore prompt", "upscale", map[string]any{"prompt": "edit the content", "video_reference[]": []string{video}}, nil},
		{"edit cannot set duration", "edit", map[string]any{"prompt": "edit", "video_reference[]": []string{video}}, url.Values{"duration": {"8"}}},
		{"upscale cannot set duration", "upscale", map[string]any{"video_reference[]": []string{video}}, url.Values{"duration": {"8"}}},
		{"extend over ten after override", "extend", map[string]any{"prompt": "continue", "video_reference[]": []string{video}, "seconds": "8"}, url.Values{"duration": {"11"}}},
		{"reference over fifteen after override", "reference-to-video", map[string]any{"prompt": "scene", "input_reference[]": []string{"https://example.com/a.png"}}, url.Values{"duration": {"16"}}},
		{"upscale unsupported resolution override", "upscale", map[string]any{"video_reference[]": []string{video}}, url.Values{"resolution": {"360p"}}},
		{"unreviewed parameter cannot pass", "extend", map[string]any{"prompt": "continue", "video_reference[]": []string{video}}, url.Values{"audio_url": {"https://example.com/audio.wav"}}},
		{"reference field renaming rejected", "reference-to-video", map[string]any{"prompt": "scene", "input_reference[]": []string{"https://example.com/a.png"}}, url.Values{"image_field": {"custom_image"}}},
	} {
		t.Run(test.label, func(t *testing.T) {
			body, _ := json.Marshal(test.body)
			name := prefix + test.mode
			if len(test.params) > 0 {
				name += "?" + test.params.Encode()
			}
			if data, err := normalizeFalDirectBody(body, "application/json", name, "/videos"); err == nil {
				t.Fatalf("unsafe request prepared: %s", data)
			}
		})
	}
}

func TestDirectGeminiFamilyPlanUsesSameMappingWithoutReadingLocalMedia(t *testing.T) {
	blockProtocolNetwork(t)
	const prefix = "google/gemini-omni-flash/v1.2/"
	const marker = "https://direct-reference.invalid/run/video/0"
	for _, mode := range []string{"edit", "extend", "reference-to-video", "upscale"} {
		t.Run(mode, func(t *testing.T) {
			body := map[string]any{"video_reference[]": []any{marker}, "resolution_name": "720p"}
			if mode != "upscale" {
				body["prompt"] = "scene"
			}
			plan, err := prepareDirectAIRequest(directAIRequestInput{Channel: directAIChannelInput{Protocol: "fal", BaseURL: "https://queue.fal.run"}, Model: prefix + mode, Endpoint: "/videos", Body: body})
			if err != nil {
				t.Fatal(err)
			}
			if plan.Provider != "fal" || plan.URL != "https://queue.fal.run/"+prefix+mode {
				t.Fatalf("wrong direct queue route: %#v", plan)
			}
			payload := testDirectRecord(t, plan.Body)
			if mode == "reference-to-video" {
				if !reflect.DeepEqual(payload["reference_video_urls"], []any{marker}) {
					t.Fatalf("reference plan lost marker: %#v", payload)
				}
			} else if payload["video_url"] != marker {
				t.Fatalf("source plan lost marker: %#v", payload)
			}
			if mode == "upscale" {
				if _, ok := payload["prompt"]; ok {
					t.Fatal("upscale plan injected prompt")
				}
			}
		})
	}
}
