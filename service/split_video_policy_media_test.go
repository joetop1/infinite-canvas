package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestSplitVideoPolicyContracts(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		mode     string
		hasVideo bool
		hasMedia bool
		duration bool
	}{
		{"reference-to-video", model.VideoPolicyModeReferenceVideo, false, true, true},
		{"edit-video", model.VideoPolicyModeEditVideo, true, true, false},
		{"extend-video", model.VideoPolicyModeExtendVideo, true, false, true},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			name := "alibaba/happy-wan/prime/" + tc.endpoint
			limit := &model.VideoPolicyMediaLimits{MaxItems: 9, MaxBytes: 100_000_000, MinSeconds: 2, MaxSeconds: 45, TotalSeconds: 45}
			policy := model.VideoModelPolicy{Mode: tc.mode, Videos: limit, VideoTotalSeconds: 45,
				OfficialPricing: model.VideoPolicyOfficialPricing{Kind: model.VideoPriceMappingFalSplitSeconds, Resolutions: []string{"480", "720"}}}
			category, required := "image-to-video", []string{"prompt"}
			properties := []string{`"prompt":{"type":"string","minLength":1}`, `"audio":{"type":"boolean","default":true}`,
				`"resolution":{"type":"string","enum":["480p","720p","1080p"],"default":"1080p"}`,
				`"reference_video_urls":{"type":"array","items":{"type":"string"},"maxItems":9}`}
			if tc.hasVideo {
				source := *limit
				source.MaxItems = 1
				policy.SourceVideo = &source
				category = "video-to-video"
				required = append(required, "video_url")
				properties = append(properties, `"video_url":{"type":"string"}`)
			}
			if tc.hasMedia {
				policy.Images = &model.VideoPolicyMediaLimits{MaxItems: 5, MaxBytes: 15_000_000}
				policy.Audios = &model.VideoPolicyMediaLimits{MaxItems: 3, MaxBytes: 15_000_000, MinSeconds: 2, MaxSeconds: 45, TotalSeconds: 45}
				properties = append(properties, `"reference_image_urls":{"type":"array","items":{"type":"string"},"maxItems":50}`,
					`"reference_audio_urls":{"type":"array","items":{"type":"string"},"maxItems":10}`)
			}
			if tc.duration {
				policy.AutoOutputSeconds = 45
				properties = append(properties, `"duration":{"default":5,"anyOf":[{"type":"integer","minimum":2,"maximum":45},{"type":"null"}]}`)
			}
			requiredJSON, _ := json.Marshal(required)
			document := fmt.Sprintf(`{
				"info":{"x-fal-metadata":{"category":%q}},
				"paths":{
				  "/%s":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}},
				  "/%s/requests/{request_id}":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Output"}}}}}}}
				},
				"components":{"schemas":{
				  "Input":{"type":"object","properties":{%s},"required":%s},
				  "Output":{"type":"object","required":["video"],"properties":{"video":{"$ref":"#/components/schemas/VideoFile"}}},
				  "VideoFile":{"type":"object","required":["url"],"properties":{"url":{"type":"string"}}}
				}}
			}`, category, name, name, strings.Join(properties, ","), requiredJSON)
			if dir := os.Getenv("CANVAS_SPLIT_VIDEO_SCHEMA_DIR"); dir != "" {
				raw, err := os.ReadFile(filepath.Join(dir, tc.endpoint+".json"))
				if err != nil {
					t.Fatal(err)
				}
				document = string(raw)
			}
			previous := safeProxyHTTPClient
			safeProxyHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.Query().Get("endpoint_id") != name {
					return nil, fmt.Errorf("unexpected request: %s", request.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(document))}, nil
			})}
			channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture", StrictContracts: true,
				Models: []string{name}, VideoPolicies: map[string]model.VideoModelPolicy{name: policy}}
			legacy := channel
			legacy.VideoPolicies = nil
			t.Cleanup(func() {
				safeProxyHTTPClient = previous
				mediaContracts.Lock()
				defer mediaContracts.Unlock()
				delete(mediaContracts.Entries, mediaContractKey(channel, name))
				delete(mediaContracts.Entries, mediaContractKey(legacy, name))
			})
			if entry := loadMediaContract(legacy, name); entry.Description.Status == "ready" {
				t.Fatal("an unreviewed model was enabled without configuring a template")
			}
			entry := loadMediaContract(channel, name)
			if entry.Description.Status != "ready" || entry.Description.Mode != tc.mode || entry.Description.VideoTotalSeconds != 45 {
				t.Fatalf("model did not sync: %+v", entry.Description)
			}
			bindings := entry.Description.Bindings
			if bindings["audio"].Type != "boolean" || bindings["audio"].Name != "audio" ||
				bindings["videos"].Name != "reference_video_urls" || bindings["source_video"].Required != tc.hasVideo ||
				(bindings["audios"].Name != "") != tc.hasMedia {
				t.Fatalf("incorrect bindings: %+v", bindings)
			}
			const source = "https://media.example/source.mp4"
			const reference = "https://media.example/reference.mp4"
			body := map[string]any{"prompt": "Use the visual style of the reference.", "video_reference[]": []string{reference}, "video_generate_audio": false}
			if tc.hasVideo {
				body["source_video"] = source
			}
			if tc.duration {
				body["seconds"] = "45"
			} else {
				body["seconds"] = "5" // Generic callers can provide a requested duration. Edit always follows source.
			}
			prepared, err := PrepareMediaContractInput(channel, name, "/videos", body, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := prepared["video_url"]; tc.hasVideo && got != source || !tc.hasVideo && got != nil {
				t.Fatalf("wrong source video: %v", got)
			}
			ref, _ := prepared["reference_video_urls"].([]any)
			if !reflect.DeepEqual(ref, []any{reference}) || prepared["audio"] != false || prepared["resolution"] != "480p" {
				t.Fatalf("wrong references, audio or fallback resolution: %+v", prepared)
			}
			if tc.duration {
				if prepared["duration"] != json.Number("45") {
					t.Fatalf("expected max supported duration: %+v", prepared)
				}
				body["seconds"] = "auto"
				auto, err := PrepareMediaContractInput(channel, name, "/videos", body, nil)
				if value, exists := auto["duration"]; err != nil || !exists || value != nil {
					t.Fatalf("expected explicit null duration with configured bound: %+v, %v", auto, err)
				}
				body["seconds"] = "46"
				if _, err := PrepareMediaContractInput(channel, name, "/videos", body, nil); err == nil {
					t.Fatal("duration over provider bound was accepted")
				}
			} else if _, exists := prepared["duration"]; exists {
				t.Fatal("edit sent a custom output duration")
			}
			body["seconds"], body["resolution_name"] = "", "1080p"
			if _, err := PrepareMediaContractInput(channel, name, "/videos", body, nil); err == nil {
				t.Fatal("unconfigured resolution was accepted")
			}
			delete(body, "resolution_name")
			delete(body, "source_video")
			delete(body, "video_reference[]")
			if _, err := PrepareMediaContractInput(channel, name, "/videos", body, nil); err == nil {
				t.Fatal("missing required media was accepted")
			}
		})
	}
}

func TestSplitVideoPolicyMeasuresAndStagesSameFiles(t *testing.T) {
	limits := &model.VideoPolicyMediaLimits{MaxItems: 2, MaxBytes: 100, MinSeconds: 2, MaxSeconds: 45, TotalSeconds: 45}
	policy := model.VideoModelPolicy{Mode: model.VideoPolicyModeExtendVideo, Videos: limits, SourceVideo: limits, VideoTotalSeconds: 45}
	contract := model.MediaContract{Bindings: map[string]model.MediaContractField{
		"source_video": {Name: "video_url", Type: "string"},
		"videos":       {Name: "reference_video_urls", Type: "array"},
	}}
	durations := map[string]float64{"source": 30, "reference": 10}
	snapshot := func(_ context.Context, role, field, value string, _ model.VideoPolicyMediaLimits) (motionSourceFile, error) {
		if role != "videos" {
			t.Fatal("tested videos must be snapshotted")
		}
		file, err := os.CreateTemp(t.TempDir(), "snapshot-*")
		if err != nil {
			t.Fatal(err)
		}
		size, err := io.WriteString(file, value)
		if err != nil {
			t.Fatal(err)
		}
		return motionSourceFile{field: field, file: file, size: int64(size),
			info: motionMediaInfo{format: "mp4", width: 640, height: 480, seconds: durations[value], fps: 24}}, nil
	}
	makeMedia := func() *SplitVideoPolicyMedia {
		return &SplitVideoPolicyMedia{sourceField: "video_url", referenceField: "reference_video_urls",
			input: map[string]any{"video_url": "source", "reference_video_urls": []string{"reference"}}}
	}
	media := makeMedia()
	videoProbeSlots <- struct{}{}
	media.hasSlot = true
	defer media.Close()
	ctx := context.Background()
	if err := media.verify(ctx, policy, contract, snapshot, nil); err != nil {
		t.Fatal(err)
	}
	if media.SourceSeconds != 30 || media.InputVideoSeconds != 40 {
		t.Fatalf("wrong measured input duration: %+v", media)
	}
	// Changing the original reference after validation cannot alter the staged bytes.
	media.input["video_url"] = "changed"
	media.input["reference_video_urls"] = []string{"changed"}
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture"}
	staged, err := media.stage(ctx, channel, func(_ context.Context, _ model.ModelChannel, file *os.File, size int64, filename, mime string) (string, error) {
		data := make([]byte, size)
		if _, err := file.ReadAt(data, 0); err != nil {
			t.Fatal(err)
		}
		if filename != "verified-video.mp4" || mime != "video/mp4" {
			t.Fatalf("incorrect video content type: %s %s", filename, mime)
		}
		return "https://media.example/" + string(data), nil
	})
	if err != nil || string(staged) != `{"reference_video_urls":["https://media.example/reference"],"video_url":"https://media.example/source"}` {
		t.Fatalf("incorrect staged request: %s, %v", staged, err)
	}
	paths := []string{media.files[0].file.Name(), media.files[1].file.Name()}
	media.Close()
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary staged file was not cleaned: %s, %v", path, err)
		}
	}

	excess := makeMedia()
	defer excess.Close()
	durations["source"] = 40
	err = excess.verify(ctx, policy, contract, snapshot, nil)
	if err == nil || !strings.Contains(err.Error(), "合计") {
		t.Fatalf("source and references exceeding the combined time limit were accepted: %v", err)
	}
}

func TestSplitVideoPolicyFPSIsOptIn(t *testing.T) {
	info := motionMediaInfo{format: "mp4", width: 640, height: 480, seconds: 5, fps: 23}
	limits := model.VideoPolicyMediaLimits{MaxSeconds: 45, TotalSeconds: 45}
	if err := validateMotionMedia(info, "videos", limits); err != nil {
		t.Fatalf("legacy limits should not require a frame-rate range: %v", err)
	}
	limits.MinFPS, limits.MaxFPS = 24, 60
	if err := validateMotionMedia(info, "videos", limits); err == nil {
		t.Fatal("source below configured frame rate was accepted")
	}
	info.fps = 60
	if err := validateMotionMedia(info, "videos", limits); err != nil {
		t.Fatalf("source at configured upper frame rate was rejected: %v", err)
	}
}
