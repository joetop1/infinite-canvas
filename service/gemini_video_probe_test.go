package service

import (
	"context"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestGeminiFamilyProbeEnforcesActualSourceLimits(t *testing.T) {
	const prefix = "google/gemini-omni-flash/v1.2/"
	cases := []struct {
		mode, target  string
		duration      float64
		width, height int
		wantErr       bool
	}{
		{"edit", "720p", 15, 1280, 720, false}, {"edit", "720p", 15.001, 1280, 720, true}, {"edit", "720p", .5, 1280, 720, false},
		{"extend", "720p", 90, 1280, 720, false}, {"reference-to-video", "720p", 16, 1280, 720, true},
		{"upscale", "720p", 10, 640, 360, false}, {"upscale", "1080p", 10, 360, 640, false}, {"upscale", "1080p", 10, 1280, 720, false},
		{"upscale", "4k", 10, 1280, 720, false}, {"upscale", "4k", 10, 1920, 1080, false},
		{"upscale", "4k", 10, 640, 360, true}, {"upscale", "720p", 10, 1280, 720, true}, {"upscale", "1080p", 10, 900, 720, true},
		{"edit", "720p", math.NaN(), 1280, 720, true}, {"edit", "720p", 0, 1280, 720, true},
	}
	for _, tc := range cases {
		input := map[string]any{"prompt": "scene", "resolution": tc.target, "video_url": "https://example.com/source"}
		if tc.mode == "upscale" {
			delete(input, "prompt")
		}
		if tc.mode == "extend" {
			input["duration"] = 8
		}
		if tc.mode == "reference-to-video" {
			delete(input, "video_url")
			input["aspect_ratio"] = "16:9"
			input["reference_video_urls"] = []string{"https://example.com/source"}
			input["duration"] = 8
		}
		err := validateGeminiVideoInputsWithProbe(context.Background(), prefix+tc.mode, input, func(context.Context, string) (geminiVideoMetadata, error) {
			return geminiVideoMetadata{tc.duration, tc.width, tc.height}, nil
		})
		if (err != nil) != tc.wantErr {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestGeminiProbeChecksEveryReferenceAndDeduplicates(t *testing.T) {
	count := 0
	input := map[string]any{"prompt": "scene", "resolution": "720p", "duration": 8, "aspect_ratio": "16:9", "reference_video_urls": []string{"https://example.com/1", "https://example.com/2", "https://example.com/1"}}
	err := validateGeminiVideoInputsWithProbe(context.Background(), "google/gemini-omni-flash/v1.2/reference-to-video", input, func(context.Context, string) (geminiVideoMetadata, error) {
		count++
		return geminiVideoMetadata{10, 1280, 720}, nil
	})
	if err != nil || count != 2 {
		t.Fatalf("probe count=%d err=%v", count, err)
	}
}

func TestGeminiVideoDownloadIsBoundedAndCleansTemporaryFile(t *testing.T) {
	for _, tc := range []struct {
		size     int
		declared int64
		status   int
		wantErr  bool
	}{{4, 4, 200, false}, {5, -1, 200, true}, {4, 5, 200, true}, {0, 0, 200, true}, {4, 4, 206, true}} {
		client := &http.Client{Transport: geminiContractFixtureTransport(func(r *http.Request) (*http.Response, error) {
			if len(r.Header) != 0 {
				t.Fatal("media download must not receive auth headers")
			}
			return &http.Response{StatusCode: tc.status, ContentLength: tc.declared, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(strings.Repeat("v", tc.size)))}, nil
		})}
		path, cleanup, err := downloadVideoForProbe(context.Background(), client, "https://example.com/video", 4)
		if (err != nil) != tc.wantErr {
			t.Fatalf("%+v err=%v", tc, err)
		}
		if err == nil {
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
			cleanup()
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("temporary video remains")
			}
		}
	}
	for _, value := range []string{"file:///etc/passwd", "data:video/mp4;base64,AAA", "https://user:secret@example.com/source"} {
		if _, _, err := downloadVideoForProbe(context.Background(), &http.Client{}, value, 4); err == nil {
			t.Fatal("unsafe URL accepted")
		}
	}
	// The production client must reject localhost before making any connection.
	if _, _, err := downloadVideoForProbe(context.Background(), SafeProxyHTTPClient(), "http://127.0.0.1/video", 4); err == nil {
		t.Fatal("local network URL accepted")
	}
}
