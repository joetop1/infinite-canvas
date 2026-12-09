package service

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

const (
	testImageEdit = "google/nano-banana-3/edit"
	testDense     = "google/nano-banana-3/dense-perception"
	testVideo     = "google/nano-banana-3/video-to-image"
)

func imageInputSchemaFixture(name, category, required, properties, output string) []byte {
	// The documented Nano Banana 3 input and queue result fields needed by each operation.
	return []byte(fmt.Sprintf(`{
	  "info":{"x-fal-metadata":{"category":%q}},
	  "paths":{
	    "/%s":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}},
	    "/%s/requests/{request_id}":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Output"}}}}}}}
	  },
	  "components":{"schemas":{
	    "Input":{"type":"object","required":%s,"properties":{
	      "prompt":{"type":"string","maxLength":50000},
	      "resolution":{"type":"string","enum":["1K","2K","4K","8K"],"default":"1K"},
	      "aspect_ratio":{"anyOf":[{"type":"string","enum":["auto","1:1","16:9"]},{"type":"null"}],"default":"auto"},
	      %s
	    }},
	    "Output":%s,
	    "ImageFile":{"type":"object","required":["url"],"properties":{"url":{"type":"string"}}}
	  }}
	}`, category, name, name, required, properties, output))
}

const imageInputArrayResult = `{"type":"object","required":["images"],"properties":{"images":{"type":"array","items":{"$ref":"#/components/schemas/ImageFile"}}}}`
const imageInputSingleResult = `{"type":"object","required":["image"],"properties":{"image":{"$ref":"#/components/schemas/ImageFile"}}}`
const imageInputVideoResult = `{"type":"object","required":["video"],"properties":{"video":{"$ref":"#/components/schemas/ImageFile"}}}`

func imageInputFixture(t *testing.T, name string, data []byte, policy model.ImageInputPolicy) model.ModelChannel {
	t.Helper()
	legacy, channel := providerContractFixture(t, name, data)
	if legacy.Description.Status != "unadapted" {
		t.Fatalf("unexpected legacy mode for this fixture: %#v", legacy.Description)
	}
	channel.ID, channel.APIKey, channel.Enabled, channel.Models = "fixture-image-input", "fixture-key", true, []string{name}
	channel.ImageInputPolicies = map[string]model.ImageInputPolicy{name: policy}
	key := mediaContractKey(channel, name)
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
	return channel
}

func TestImageInputPolicyEditRemovesOptionalVideoAndEnforcesImageUse(t *testing.T) {
	data := imageInputSchemaFixture(testImageEdit, "image-to-image", `["prompt"]`, `
		"image_urls":{"type":"array","items":{"type":"string"}},
		"video_url":{"anyOf":[{"type":"string"},{"type":"null"}]},
		"pdf_url":{"type":["null","string"]},
		"num_images":{"type":"integer","minimum":1,"maximum":4,"default":1},
		"limit_generations":{"type":"boolean","default":true},
		"output_format":{"type":"string","enum":["png","jpeg","webp"],"default":"png"}
	`, imageInputArrayResult)
	channel := imageInputFixture(t, testImageEdit, data, model.ImageInputPolicy{
		Mode: model.MediaContractModeImageEdit, MaxInputImages: 2, Resolutions: []string{"2k", "4K"}, DefaultResolution: "2K",
	})
	if err := validateImageInputPolicies([]model.ModelChannel{channel}, nil); err == nil {
		t.Fatal("new policy saved before sync")
	}
	desc := loadMediaContract(channel, testImageEdit).Description
	if desc.Mode != model.MediaContractModeImageEdit || desc.Status != "ready" || desc.MaxReferences != 2 ||
		!desc.RequiresReference || !desc.Bindings["images"].Required || desc.Bindings["videos"].Name != "" ||
		!reflect.DeepEqual(desc.Bindings["resolution"].Values, []any{"2K", "4K"}) {
		t.Fatalf("unexpected edit contract: %#v", desc)
	}
	if err := validateImageInputPolicies([]model.ModelChannel{channel}, nil); err != nil {
		t.Fatalf("reviewed policy did not save: %v", err)
	}
	const source = "https://example.com/photo.png"
	input := map[string]any{"prompt": "Change the color", "image": []any{source}, "n": 4, "resolution_name": "4k", "aspect_ratio": "1:1", "output_format": "webp"}
	out, err := PrepareMediaContractInput(channel, testImageEdit, "/images/edits", input, nil)
	want := map[string]any{"prompt": "Change the color", "image_urls": []any{source}, "num_images": 1, "limit_generations": true,
		"resolution": "4K", "aspect_ratio": "1:1", "output_format": "webp"}
	if err != nil || !reflect.DeepEqual(out, want) {
		t.Fatalf("unexpected provider input: %#v, %v", out, err)
	}
	for name, body := range map[string]map[string]any{
		"without a prompt":  {"image": source},
		"without an image":  {"prompt": "Edit"},
		"too many images":   {"prompt": "Edit", "image": []string{source, source, source}},
		"unconfigured tier": {"prompt": "Edit", "image": source, "resolution_name": "8K"},
		"separate video":    {"prompt": "Edit", "image": source, "video_url": "https://example.com/video.mp4"},
		"mask":              {"prompt": "Edit", "image": source, "mask_url": source},
	} {
		t.Run(name, func(t *testing.T) {
			if out, err := PrepareMediaContractInput(channel, testImageEdit, "/images/edits", body, nil); err == nil {
				t.Fatalf("invalid image edit accepted: %#v", out)
			}
		})
	}
}

func TestImageInputPolicyDensePerceptionUsesReviewedTaskList(t *testing.T) {
	data := imageInputSchemaFixture(testDense, "image-to-image", `["image_url","task"]`, `
		"image_url":{"type":"string"},
		"task":{"type":"string","enum":["instance_segmentation","metric_depth","surface_normals"]},
		"target":{"type":"string","maxLength":5000,"default":""}
	`, imageInputSingleResult)
	channel := imageInputFixture(t, testDense, data, model.ImageInputPolicy{
		Mode: model.MediaContractModeDensePerception, MaxInputImages: 1, Resolutions: []string{"2K"}, DefaultResolution: "2K",
		Tasks: []string{"metric_depth", "instance_segmentation"}, DefaultTask: "metric_depth",
	})
	desc := loadMediaContract(channel, testDense).Description
	if desc.Status != "ready" || desc.Mode != model.MediaContractModeDensePerception || desc.Bindings["prompt"].Required ||
		!reflect.DeepEqual(desc.Bindings["task"].Values, []any{"metric_depth", "instance_segmentation"}) {
		t.Fatalf("unexpected dense contract: %#v", desc)
	}
	const source = "https://example.com/photo.png"
	input := map[string]any{"image": source}
	out, err := PrepareMediaContractInput(channel, testDense, "/images/edits", input, nil)
	want := map[string]any{"image_url": source, "task": "metric_depth", "resolution": "2K", "aspect_ratio": "auto"}
	if err != nil || !reflect.DeepEqual(out, want) {
		t.Fatalf("unexpected default dense input: %#v, %v", out, err)
	}
	input["image_target"] = "person"
	if out, err := PrepareMediaContractInput(channel, testDense, "/images/edits", input, nil); err == nil {
		t.Fatalf("a target should require instance segmentation: %#v", out)
	}
	input["image_task"] = "instance_segmentation"
	if out, err := PrepareMediaContractInput(channel, testDense, "/images/edits", input, nil); err != nil || out["target"] != "person" {
		t.Fatalf("valid segmentation target missing: %#v, %v", out, err)
	}
	delete(input, "image_target")
	input["image_task"] = "surface_normals"
	if out, err := PrepareMediaContractInput(channel, testDense, "/images/edits", input, nil); err == nil {
		t.Fatalf("an official but unconfigured task must be rejected: %#v", out)
	}
}

func TestImageInputPolicyVideoToImageVerifiesOutputAndExactSourceBytes(t *testing.T) {
	const videoFields = `"video_url":{"type":"string"},"image_urls":{"type":"array","items":{"type":"string"}},"num_images":{"type":"integer","minimum":1,"maximum":4}`
	data := imageInputSchemaFixture(testVideo, "unknown", `["prompt","video_url"]`, videoFields, imageInputArrayResult)
	policy := model.ImageInputPolicy{Mode: model.MediaContractModeVideoToImage, MaxVideoBytes: 3, Resolutions: []string{"2K"}, DefaultResolution: "2K"}
	channel := imageInputFixture(t, testVideo, data, policy)
	desc := loadMediaContract(channel, testVideo).Description
	if desc.Status != "ready" || desc.Mode != model.MediaContractModeVideoToImage || desc.Capability != "image" ||
		!desc.Bindings["videos"].Required || desc.Bindings["images"].Name != "" || desc.MediaLimits["videos"].MaxBytes != 3 {
		t.Fatalf("unexpected video-to-image contract: %#v", desc)
	}
	const syntheticVideo = "data:video/mp4;base64,YWJj"
	body := map[string]any{"video_url": syntheticVideo, "prompt": "Draw a poster"}
	out, err := PrepareMediaContractInput(channel, testVideo, "/images/edits", body, nil)
	if err != nil || out["video_url"] != syntheticVideo || out["resolution"] != "2K" || out["num_images"] != 1 {
		t.Fatalf("unexpected video body: %#v, %v", out, err)
	}
	for _, video := range []string{"", "https://example.com/video.mp4", "data:image/png;base64,YWJj",
		"data:video/mp4;base64,YWJjZA==", "data:video/mp4;base64,!invalid!"} {
		body["video_url"] = video
		if out, err := PrepareMediaContractInput(channel, testVideo, "/images/edits", body, nil); err == nil {
			t.Fatalf("invalid video %q accepted: %#v", video, out)
		}
	}
	body["video_url"] = syntheticVideo
	if out, err := PrepareMediaContractInput(channel, testVideo, "/images/edits", body, map[string]any{"resolution": "8K"}); err == nil {
		t.Fatalf("URL overrides should be rejected: %#v", out)
	}
	if out, err := PrepareMediaContractInput(channel, testVideo, "/videos", body, nil); err == nil {
		t.Fatalf("video generation should not accept this endpoint: %#v", out)
	}

	t.Run("category override does not accept video output", func(t *testing.T) {
		data := imageInputSchemaFixture(testVideo, "unknown", `["prompt","video_url"]`, videoFields, imageInputVideoResult)
		channel := imageInputFixture(t, testVideo, data, policy)
		desc := fetchMediaContract(context.Background(), channel, testVideo).Description
		if desc.Status != "unadapted" || !strings.Contains(desc.Reason, "图片输出") {
			t.Fatalf("non-image result was accepted: %#v", desc)
		}
	})
}
