package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestVideoPolicyMediaLimits(t *testing.T) {
	contract := model.MediaContract{Capability: "video", Bindings: map[string]model.MediaContractField{
		"duration":    {Name: "duration", Values: []any{"auto", "4", "30"}},
		"resolution":  {Name: "resolution", Values: []any{"480p", "720p"}},
		"ratio":       {Name: "aspect_ratio", Default: "auto"},
		"images":      {Name: "image_url", MaxItems: 1},
		"first_frame": {Name: "image_url"},
		"last_frame":  {Name: "end_image_url"},
		"videos":      {Name: "video_urls", MaxItems: 5},
	}}
	policy := model.VideoModelPolicy{
		AutoOutputSeconds: 30, VideoInputMultiplier: 0.614,
		Images: &model.VideoPolicyMediaLimits{MaxItems: 1, MaxBytes: 30 << 20},
		Videos: &model.VideoPolicyMediaLimits{MaxItems: 5, MinSeconds: 1.8, MaxSeconds: 30.2, TotalSeconds: 30.2, MaxBytes: 200 << 20},
	}
	if err := applyVideoPolicyToContract(&contract, policy); err != nil {
		t.Fatal(err)
	}
	if contract.AutoOutputSeconds != 30 || contract.MediaLimits["videos"].TotalSeconds != 30.2 || contract.Bindings["ratio"].Name != "" {
		t.Fatalf("unexpected public configuration: %#v", contract)
	}
	input := map[string]any{"image_url": "first", "video_urls": []any{"duplicate", "duplicate"}}
	if err := validateVideoPolicyInput(contract, policy, input); err != nil {
		t.Fatal(err)
	}
	input["end_image_url"] = "last"
	if err := validateVideoPolicyInput(contract, policy, input); err == nil {
		t.Fatal("expected distinct image fields to share the aggregate count limit")
	}
	delete(input, "end_image_url")
	probes := 0
	err := verifyVideoPolicyMedia(context.Background(), contract, policy, input, func(_ context.Context, role, _ string, _ int64) (float64, error) {
		if role == "videos" {
			probes++
			return 16, nil
		}
		return 0, nil
	})
	if err == nil || !strings.Contains(err.Error(), "总时长") || probes != 1 {
		t.Fatalf("expected duplicate references to be read once and counted twice, probes=%d err=%v", probes, err)
	}
	policy.AutoOutputSeconds = 29
	if err := applyVideoPolicyToContract(&contract, policy); err == nil {
		t.Fatal("expected lower automatic reserve to fail reviewed provider duration bounds")
	}
}

func TestVideoPolicyChecksLocalUploadByteLength(t *testing.T) {
	const image = "data:image/png;base64,YWJjZA=="
	if _, err := probeVideoPolicyMedia(context.Background(), "images", image, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := probeVideoPolicyMedia(context.Background(), "images", image, 3); err == nil {
		t.Fatal("expected decoded upload bytes to exceed configured limit")
	}
	if _, err := probeVideoPolicyMedia(context.Background(), "images", "data:text/html;base64,YWJjZA==", 4); err == nil {
		t.Fatal("expected mismatched media type to fail")
	}
}

func TestVideoPolicyDraftMediaContractCacheKey(t *testing.T) {
	const name = "bytedance/seedance-2.5/flash/reference-to-video"
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture", StrictContracts: true}
	base := mediaContractKey(channel, name)
	policy := model.VideoModelPolicy{
		AutoOutputSeconds: 30,
		OfficialPricing:   model.VideoPolicyOfficialPricing{Kind: model.VideoPriceMappingFalToken, Resolutions: []string{"480p", "720p"}},
	}
	channel.VideoPolicies = map[string]model.VideoModelPolicy{name: policy}
	first := mediaContractKey(channel, name)
	policy.AutoOutputSeconds = 31
	channel.VideoPolicies[name] = policy
	if first == base || mediaContractKey(channel, name) == first || mediaContractKey(channel, name+"/other") != "fal:"+name+"/other" {
		t.Fatal("editing a draft affected unrelated cache keys or reused the prior policy key")
	}
}

func TestVideoPolicySeedanceFlashPreparedInputs(t *testing.T) {
	const prefix = "bytedance/seedance-2.5/flash/"
	const image = "https://example.com/image.png"
	const video = "https://example.com/video.mp4"
	const audio = "https://example.com/audio.wav"
	policy := model.VideoModelPolicy{
		AutoOutputSeconds: 30,
		OfficialPricing:   model.VideoPolicyOfficialPricing{Kind: model.VideoPriceMappingFalToken, Resolutions: []string{"480p", "720p"}},
	}
	for _, mode := range []string{"text-to-video", "image-to-video", "reference-to-video"} {
		t.Run(mode, func(t *testing.T) {
			name := prefix + mode
			configured := policy
			fields := `"aspect_ratio":{"type":"string","enum":["auto","16:9"],"default":"auto"}`
			required := `"prompt"`
			input := map[string]any{"prompt": "Compose a clip.", "resolution_name": "480p", "size": "16:9"}
			if mode == "image-to-video" {
				fields = `"aspect_ratio":{"type":"string","default":"auto"},"image_url":{"type":"string"},"end_image_url":{"type":"string"}`
				required = `"image_url"`
				configured.Images = &model.VideoPolicyMediaLimits{MaxItems: 2, MaxBytes: 30 << 20}
				input["first_frame_url"], input["last_frame_url"] = image, image
			}
			if mode == "reference-to-video" {
				fields += `,"image_urls":{"type":"array","items":{"type":"string"}},"video_urls":{"type":"array","items":{"type":"string"}},"audio_urls":{"type":"array","items":{"type":"string"}},"task":{"type":"string","enum":["auto","reference","editing","extension"],"default":"reference"}`
				configured.Images = &model.VideoPolicyMediaLimits{MaxItems: 10, MaxBytes: 30 << 20}
				configured.Videos = &model.VideoPolicyMediaLimits{MaxItems: 5, MinSeconds: 1.8, MaxSeconds: 30.2, TotalSeconds: 30.2, MaxBytes: 200 << 20}
				configured.Audios = &model.VideoPolicyMediaLimits{MaxItems: 5, MinSeconds: 1.8, MaxSeconds: 30.2, TotalSeconds: 30.2, MaxBytes: 15 << 20}
				configured.VideoInputMultiplier = 0.614
				input["input_reference[]"], input["video_reference[]"], input["audio_reference[]"] = []string{image}, []string{video}, []string{audio}
			}
			document := fmt.Sprintf(`{
			  "info":{"x-fal-metadata":{"category":%q}},
			  "paths":{%q:{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}}},
			  "components":{"schemas":{"Input":{"type":"object","required":[%s],"properties":{
			    "prompt":{"type":"string"},"duration":{"type":"string","enum":["auto","4","30"],"default":"auto"},
			    "resolution":{"type":"string","enum":["480p","720p"],"default":"720p"},"generate_audio":{"type":"boolean","default":true},%s
			  }}}}
			}`, mode, "/"+name, required, fields)
			previous := safeProxyHTTPClient
			safeProxyHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.Query().Get("endpoint_id") != name {
					return nil, fmt.Errorf("unexpected schema endpoint: %s", request.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(document))}, nil
			})}
			channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture", StrictContracts: true, VideoPolicies: map[string]model.VideoModelPolicy{name: configured}}
			t.Cleanup(func() {
				safeProxyHTTPClient = previous
				mediaContracts.Lock()
				defer mediaContracts.Unlock()
				delete(mediaContracts.Entries, mediaContractKey(channel, name))
			})
			out, err := PrepareMediaContractInput(channel, name, "/videos", input, nil)
			if err != nil || out["resolution"] != "480p" || out["duration"] != "auto" {
				t.Fatalf("unexpected prepared request %v: %v", out, err)
			}
			if mode == "image-to-video" && (out["image_url"] != image || out["end_image_url"] != image || out["aspect_ratio"] != "auto") {
				t.Fatalf("unexpected prepared frames or aspect ratio: %v", out)
			}
			if mode == "reference-to-video" && (out["task"] != "reference" || len(contractReferences(out["video_urls"])) != 1 || len(contractReferences(out["audio_urls"])) != 1) {
				t.Fatalf("unexpected prepared references: %v", out)
			}
		})
	}
}
