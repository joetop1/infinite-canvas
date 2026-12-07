package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

type geminiContractFixtureTransport func(*http.Request) (*http.Response, error)

func (fn geminiContractFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func geminiFixtureContract(t *testing.T, mode, name string) (*mediaContractEntry, model.ModelChannel) {
	t.Helper()
	const prefix = "google/gemini-omni-flash/v1.2/"
	data, err := os.ReadFile("testdata/gemini-1.2-" + mode + ".json")
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(prefix+mode), []byte(name))
	return providerContractFixture(t, name, data)
}

func providerContractFixture(t *testing.T, name string, data []byte) (*mediaContractEntry, model.ModelChannel) {
	t.Helper()
	previous := safeProxyHTTPClient
	safeProxyHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Host != "fal.ai" || request.URL.Query().Get("endpoint_id") != name {
			t.Fatalf("unexpected schema request: %s %s", request.Method, request.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
	})}
	t.Cleanup(func() { safeProxyHTTPClient = previous })
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", StrictContracts: true}
	entry := fetchMediaContract(context.Background(), channel, name)
	if entry.Description.Status == "ready" {
		key := mediaContractKey(channel, name)
		mediaContracts.Lock()
		before, existed := mediaContracts.Entries[key]
		entry.Expires = time.Now().Add(time.Hour)
		mediaContracts.Entries[key] = entry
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
	}
	return entry, channel
}

func TestGeminiFamilyOfficialSchemasReadyAndMapInputs(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	const video = "https://example.com/source.mp4"
	for _, mode := range []string{"edit", "extend", "reference-to-video", "upscale"} {
		t.Run(mode, func(t *testing.T) {
			entry, channel := geminiFixtureContract(t, mode, prefix+mode)
			if entry.Description.Status != "ready" || !entry.Description.RequiresReference {
				t.Fatalf("not adapted from official schema: %#v", entry.Description)
			}
			body := map[string]any{"prompt": "Continue the scene.", "video_reference[]": []string{video}}
			switch mode {
			case "edit":
				body["seconds"], body["resolution_name"] = "15", "360"
			case "extend":
				if entry.Description.ReferenceMaxSeconds != 0 {
					t.Fatal("extend source must not have an invented duration ceiling")
				}
			case "reference-to-video":
				body["prompt"] = "Use <IMAGE_REF_1> in <VIDEO_REF_0>."
				body["input_reference[]"] = []string{"https://example.com/a.png", "https://example.com/b.png"}
				body["seconds"], body["size"] = "15", "9:16"
			case "upscale":
				delete(body, "prompt")
				body["seconds"], body["resolution_name"] = "15", "4K"
			}
			out, err := PrepareMediaContractInput(channel, prefix+mode, "/videos", body, nil)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "reference-to-video" {
				images := contractReferences(out["image_urls"])
				videos := contractReferences(out["reference_video_urls"])
				if len(images) != 2 || len(videos) != 1 || images[0] != "https://example.com/a.png" || images[1] != "https://example.com/b.png" || videos[0] != video || contractText(out["duration"]) != "15" || out["aspect_ratio"] != "9:16" {
					t.Fatalf("reference semantics changed: %#v", out)
				}
			} else if out["video_url"] != video {
				t.Fatalf("source video not mapped: %#v", out)
			}
			if mode == "edit" || mode == "upscale" {
				if _, exists := out["duration"]; exists {
					t.Fatal("source-duration operation submitted generated duration")
				}
			}
			if mode == "edit" && out["resolution"] != "360p" || mode == "extend" && (out["resolution"] != "720p" || contractText(out["duration"]) != "8") || mode == "upscale" && out["resolution"] != "4k" {
				t.Fatalf("defaults or resolution mapping lost: %#v", out)
			}
			if mode == "upscale" {
				if _, exists := out["prompt"]; exists {
					t.Fatal("upscale submitted a nonexistent prompt field")
				}
			}
		})
	}
}

func TestGeminiFamilyRejectsInvalidMaterialAndOverrides(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	for _, test := range []struct {
		label, mode string
		body        map[string]any
		options     map[string]any
	}{
		{"missing source", "edit", map[string]any{"prompt": "edit"}, nil},
		{"two source videos", "edit", map[string]any{"prompt": "edit", "video_reference[]": []string{"one", "two"}}, nil},
		{"missing continuation instruction", "extend", map[string]any{"video_reference[]": []string{"video"}}, nil},
		{"continuation too long after override", "extend", map[string]any{"prompt": "continue", "video_reference[]": []string{"video"}}, map[string]any{"duration": 11}},
		{"upscale has no prompt parameter", "upscale", map[string]any{"prompt": "enhance", "video_reference[]": []string{"video"}}, nil},
		{"upscale rejects 360p", "upscale", map[string]any{"video_reference[]": []string{"video"}}, map[string]any{"resolution": "360p"}},
		{"reference requires material", "reference-to-video", map[string]any{"prompt": "scene"}, nil},
		{"reference rejects end frame", "reference-to-video", map[string]any{"prompt": "scene", "input_reference[]": []string{"image"}, "last_frame_url": "end"}, nil},
		{"reference rejects audio", "reference-to-video", map[string]any{"prompt": "scene", "input_reference[]": []string{"image"}, "audio_reference[]": []string{"audio"}}, nil},
		{"reference placeholder has no matching image", "reference-to-video", map[string]any{"prompt": "Use <IMAGE_REF_1>", "input_reference[]": []string{"image"}}, nil},
		{"reference placeholder has no matching video", "reference-to-video", map[string]any{"prompt": "Use <VIDEO_REF_0>", "input_reference[]": []string{"image"}}, nil},
		{"reference image override exceeds ten", "reference-to-video", map[string]any{"prompt": "scene", "input_reference[]": []string{"image"}}, map[string]any{"image_urls": []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}}},
		{"reference video override exceeds three", "reference-to-video", map[string]any{"prompt": "scene", "input_reference[]": []string{"image"}}, map[string]any{"reference_video_urls": []string{"1", "2", "3", "4"}}},
		{"edit cannot inject duration", "edit", map[string]any{"prompt": "scene", "video_reference[]": []string{"video"}}, map[string]any{"duration": 8}},
	} {
		t.Run(test.label, func(t *testing.T) {
			entry, channel := geminiFixtureContract(t, test.mode, prefix+test.mode)
			if entry.Description.Status != "ready" {
				t.Fatalf("fixture did not adapt: %s", entry.Description.Reason)
			}
			if out, err := PrepareMediaContractInput(channel, prefix+test.mode, "/videos", test.body, test.options); err == nil {
				t.Fatalf("invalid family request accepted: %#v", out)
			}
		})
	}
}

func TestGeminiFamilyReviewDoesNotOpenUnknownEndpoints(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	for _, mode := range []string{"edit", "upscale"} {
		t.Run(mode, func(t *testing.T) {
			entry, _ := geminiFixtureContract(t, mode, prefix+mode+"-unknown")
			if entry.Description.Status == "ready" {
				t.Fatal("unreviewed endpoint bypassed strict policy")
			}
			if mode == "edit" && !strings.Contains(entry.Description.Reason, "业务限制") || mode == "upscale" && !strings.Contains(entry.Description.Reason, "提示词") {
				t.Fatalf("wrong fail-closed reason: %s", entry.Description.Reason)
			}
		})
	}
}
