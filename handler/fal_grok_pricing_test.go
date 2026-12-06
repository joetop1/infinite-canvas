package handler

import (
	"encoding/json"
	"testing"
)

func TestFalGrokLiteSubmittedBillingDefaultsAndOverrides(t *testing.T) {
	for _, endpoint := range []string{"image-to-video", "text-to-video"} {
		for _, test := range []struct {
			suffix, input, resolution string
			duration                  float64
		}{
			{"", `{"prompt":"scene","input_reference[]":["https://example.com/start.png"]}`, "720p", 6},
			{"", `{"prompt":"scene","seconds":"5","resolution_name":"480"}`, "480p", 5},
			{"?duration=8&resolution=1080p", `{"prompt":"scene","seconds":"5","resolution_name":"480"}`, "1080p", 8},
		} {
			data, err := normalizeFalDirectBody([]byte(test.input), "application/json", "xai/grok-imagine-video/v1.5/lite/"+endpoint+test.suffix, "/videos")
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]any
			if err := json.Unmarshal(data, &payload); err != nil {
				t.Fatal(err)
			}
			if payload["duration"] != test.duration || payload["resolution"] != test.resolution {
				t.Fatalf("unbillable submitted options: %s", data)
			}
		}
	}
}
