package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestNanoBanana21EditUsesImageContractWithOptionalUnsupportedMedia(t *testing.T) {
	const schema = `{
		"info":{"x-fal-metadata":{"category":"image-to-image"}},
		"paths":{"/google/nano-banana-2.1/edit":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Edit"}}}}}}},
		"components":{"schemas":{"Edit":{"type":"object","required":["prompt"],"properties":{
			"prompt":{"type":"string","minLength":3,"maxLength":50000},
			"image_urls":{"type":"array","items":{"type":"string"}},
			"video_url":{"anyOf":[{"type":"string"},{"type":"null"}]},
			"pdf_url":{"anyOf":[{"type":"string"},{"type":"null"}]},
			"num_images":{"type":"integer","minimum":1,"maximum":4,"default":1},
			"resolution":{"type":"string","enum":["1K","2K","4K"],"default":"1K"},
			"aspect_ratio":{"type":"string","enum":["16:9","auto"],"default":"auto"},
			"output_format":{"type":"string","enum":["png","jpeg","webp"],"default":"png"}
		}}}}}`
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run"}
	previous := safeProxyHTTPClient
	safeProxyHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(schema))}, nil
	})}
	t.Cleanup(func() { safeProxyHTTPClient = previous })
	entry := fetchMediaContract(context.Background(), channel, nanoBanana21Edit)
	if entry.Description.Status != "ready" || entry.Description.Bindings["videos"].Name != "" {
		t.Fatalf("unexpected contract: %+v", entry.Description)
	}
	binding := entry.Description.Bindings["images"]
	if !binding.Required || binding.MaxItems != 14 {
		t.Fatalf("unexpected image binding: %+v", binding)
	}
	key := mediaContractKey(channel, nanoBanana21Edit)
	mediaContracts.Lock()
	cached, hadCached := mediaContracts.Entries[key]
	entry.Expires = time.Now().Add(time.Hour)
	mediaContracts.Entries[key] = entry
	mediaContracts.Unlock()
	t.Cleanup(func() {
		mediaContracts.Lock()
		defer mediaContracts.Unlock()
		if hadCached {
			mediaContracts.Entries[key] = cached
		} else {
			delete(mediaContracts.Entries, key)
		}
	})

	body := map[string]any{"prompt": "调整背景", "image": []string{"https://example.com/1.png", "https://example.com/2.png"}, "quality": "high", "size": "1920x1080", "output_format": "webp", "n": "2"}
	out, err := PrepareMediaContractInput(channel, nanoBanana21Edit, "/images/edits", body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out["resolution"] != "4K" || out["aspect_ratio"] != "16:9" || out["output_format"] != "webp" || contractText(out["num_images"]) != "2" {
		t.Fatalf("unexpected mapped output: %v", out)
	}
	for _, options := range []map[string]any{
		{"video_url": "https://example.com/a.mp4"},
		{"pdf_url": "https://example.com/a.pdf"},
		{"num_images": 5},
		{"image_urls": []string{}},
		{"image_urls": strings.Split(strings.Repeat("https://example.com/1.png ", 15), " ")},
	} {
		if _, err := PrepareMediaContractInput(channel, nanoBanana21Edit, "/images/edits", body, options); err == nil {
			t.Fatalf("unexpected accepted options: %v", options)
		}
	}
	if _, err := PrepareMediaContractInput(channel, nanoBanana21Edit, "/images/generations", body, nil); err == nil {
		t.Fatal("image editor accepted the text-to-image route")
	}
}
