package handler

import (
	"encoding/json"
	"net/url"
	"testing"
)

const geminiPricingTestModel = "google/gemini-omni-flash/v1.2/image-to-video"

type geminiSubmittedOptions struct {
	Duration    float64 `json:"duration"`
	Resolution  string  `json:"resolution"`
	ImageURL    string  `json:"image_url"`
	EndImageURL string  `json:"end_image_url"`
}

func TestFalGeminiSubmittedDefaultsAndBillingOverrides(t *testing.T) {
	start, end := "https://example.com/start.png", "https://example.com/end.png"
	for _, test := range []struct {
		name   string
		input  map[string]any
		params url.Values
		want   geminiSubmittedOptions
	}{
		{"default", map[string]any{"first_frame_url": start}, nil, geminiSubmittedOptions{8, "720p", start, ""}},
		{"minimum and 360p", map[string]any{"input_reference[]": []string{start}, "seconds": 3, "resolution_name": "360"}, nil, geminiSubmittedOptions{3, "360p", start, ""}},
		{"maximum and 4K", map[string]any{"first_frame_url": start, "seconds": "15", "resolution_name": "4K"}, nil, geminiSubmittedOptions{15, "4k", start, ""}},
		{"two frame maximum", map[string]any{"first_frame_url": start, "last_frame_url": end, "seconds": "10", "resolution": "1080p"}, nil, geminiSubmittedOptions{10, "1080p", start, end}},
		{"model overrides original quote inputs", map[string]any{"first_frame_url": start, "seconds": "15", "resolution_name": "360"}, url.Values{"duration": {"5"}, "resolution": {"4K"}, "end_image_url": {end}}, geminiSubmittedOptions{5, "4k", start, end}},
		{"json model overrides", map[string]any{"first_frame_url": start, "seconds": "3", "resolution_name": "720"}, url.Values{"params": {`{"duration":12,"resolution":"1080p"}`}}, geminiSubmittedOptions{12, "1080p", start, ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input, _ := json.Marshal(test.input)
			model := geminiPricingTestModel
			if len(test.params) > 0 {
				model += "?" + test.params.Encode()
			}
			data, err := normalizeFalDirectBody(input, "application/json", model, "/videos")
			if err != nil {
				t.Fatal(err)
			}
			var got geminiSubmittedOptions
			// A string duration fails decoding: billing and upstream both need the
			// concrete numeric duration after defaults and model overrides.
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("non-numeric submitted options: %s: %v", data, err)
			}
			if got != test.want {
				t.Fatalf("prepared options %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestFalGeminiRejectsUnbillableSubmittedOptions(t *testing.T) {
	for _, test := range []struct {
		name   string
		input  map[string]any
		params url.Values
	}{
		{"below minimum", map[string]any{"seconds": 2}, nil},
		{"above maximum", map[string]any{"seconds": 16}, nil},
		{"fractional duration", map[string]any{"seconds": 3.5}, nil},
		{"legacy 480p unsupported", map[string]any{"resolution_name": "480p"}, nil},
		{"unknown resolution", map[string]any{"resolution_name": "2k"}, nil},
		{"long two frame video", map[string]any{"seconds": 11, "last_frame_url": "https://example.com/end.png"}, nil},
		{"model duration exceeds maximum", map[string]any{"seconds": 5}, url.Values{"duration": {"16"}}},
		{"model fraction overrides valid duration", map[string]any{"seconds": 5}, url.Values{"duration": {"8.5"}}},
		{"model two frame override exceeds limit", map[string]any{"seconds": 5}, url.Values{"params": {`{"duration":15,"end_image_url":"https://example.com/end.png"}`}}},
		{"model unsupported resolution", map[string]any{"resolution_name": "720p"}, url.Values{"resolution": {"480p"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.input["first_frame_url"] = "https://example.com/start.png"
			input, _ := json.Marshal(test.input)
			model := geminiPricingTestModel
			if len(test.params) > 0 {
				model += "?" + test.params.Encode()
			}
			if data, err := normalizeFalDirectBody(input, "application/json", model, "/videos"); err == nil {
				t.Fatalf("unbillable request prepared: %s", data)
			}
		})
	}
}
