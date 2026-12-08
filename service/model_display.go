package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

// Translations are keyed by the reviewed original text so changed descriptions
// fall back to the new official copy instead of displaying a stale translation.
//
//go:embed model-descriptions.zh.json
var modelDescriptionZHData []byte
var modelDescriptionZH = func() map[string]string {
	result := map[string]string{}
	if err := json.Unmarshal(modelDescriptionZHData, &result); err != nil {
		panic(err)
	}
	return result
}()

func localizedModelDescription(source string) string {
	if translated := modelDescriptionZH[strings.TrimSpace(source)]; translated != "" {
		return translated
	}
	return source
}

// Only presentation fields from the public catalog reach public settings.
type modelDisplay struct {
	Name                string   `json:"name,omitempty"`
	Description         string   `json:"description,omitempty"`
	ThumbnailURL        string   `json:"thumbnail_url,omitempty"`
	Tags                []string `json:"tags,omitempty"`
	Category            string   `json:"category,omitempty"`
	originalDescription string
}
type modelDisplayEntry struct {
	models  map[string]modelDisplay
	expires time.Time
	loading bool
}

var modelDisplays = struct {
	sync.Mutex
	entries map[string]*modelDisplayEntry
}{entries: map[string]*modelDisplayEntry{}}
var modelDisplaySlots = make(chan struct{}, 2)

// Refresh asynchronously so the public settings endpoint never waits for Fal.
func publishedModelDisplays(channel model.ModelChannel, names []string) map[string]modelDisplay {
	if !IsFalChannel(channel) || len(names) == 0 {
		return nil
	}
	key := strings.Join(names, "\n")
	modelDisplays.Lock()
	defer modelDisplays.Unlock()
	entry := modelDisplays.entries[key]
	if entry == nil {
		entry = &modelDisplayEntry{}
		modelDisplays.entries[key] = entry
	}
	if !entry.loading && time.Now().After(entry.expires) {
		entry.loading = true
		names = append([]string(nil), names...)
		go func() {
			modelDisplaySlots <- struct{}{}
			defer func() { <-modelDisplaySlots }()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			result, err := fetchFalModelDisplays(ctx, names)
			modelDisplays.Lock()
			defer modelDisplays.Unlock()
			entry.loading = false
			entry.expires = time.Now().Add(2 * time.Minute)
			if err == nil {
				entry.models = result
				entry.expires = time.Now().Add(30 * time.Minute)
			}
		}()
	}
	return entry.models
}

func fetchFalModelDisplays(ctx context.Context, names []string) (map[string]modelDisplay, error) {
	result := map[string]modelDisplay{}
	for start := 0; start < len(names); start += 50 {
		end := min(start+50, len(names))
		values := url.Values{"endpoint_id": names[start:end], "limit": {"50"}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.fal.ai/v1/models?"+values.Encode(), nil)
		if err != nil {
			return nil, err
		}
		response, err := SafeProxyHTTPClient().Do(req)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		response.Body.Close()
		if err != nil {
			return nil, err
		}
		if response.StatusCode != http.StatusOK {
			return nil, safeMessageError{message: "模型展示资料暂时无法读取"}
		}
		rows, err := decodeFalModelDisplays(data, names[start:end])
		if err != nil {
			return nil, err
		}
		for id, display := range rows {
			result[id] = display
		}
	}
	return result, nil
}

func decodeFalModelDisplays(data []byte, names []string) (map[string]modelDisplay, error) {
	var payload struct {
		Models []struct {
			EndpointID string `json:"endpoint_id"`
			Metadata   struct {
				DisplayName  string   `json:"display_name"`
				Description  string   `json:"description"`
				ThumbnailURL string   `json:"thumbnail_url"`
				Tags         []string `json:"tags"`
				Category     string   `json:"category"`
			} `json:"metadata"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = true
	}
	result := map[string]modelDisplay{}
	for _, row := range payload.Models {
		if !allowed[row.EndpointID] {
			continue
		}
		m := row.Metadata
		thumbnail := ""
		if u, err := url.Parse(m.ThumbnailURL); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
			thumbnail = u.String()
		}
		result[row.EndpointID] = modelDisplay{
			Name: m.DisplayName, Description: localizedModelDescription(m.Description), ThumbnailURL: thumbnail,
			Tags: m.Tags, Category: m.Category, originalDescription: m.Description,
		}
	}
	return result, nil
}

func mergeModelDisplay(raw json.RawMessage, display modelDisplay) json.RawMessage {
	fields := map[string]any{}
	_ = json.Unmarshal(raw, &fields)
	if fields == nil {
		fields = map[string]any{}
	}
	data, _ := json.Marshal(display)
	extra := map[string]any{}
	_ = json.Unmarshal(data, &extra)
	for key, value := range extra {
		if current, exists := fields[key]; !exists || current == nil || current == "" {
			fields[key] = value
		}
	}
	result, _ := json.Marshal(fields)
	return result
}

func publicModelDisplayMetadata(raw json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields["description_original"] == nil {
		return raw
	}
	delete(fields, "description_original")
	result, _ := json.Marshal(fields)
	return result
}
