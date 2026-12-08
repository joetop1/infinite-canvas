package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestModelDescriptionTextChannelUsesConfiguredTextModel(t *testing.T) {
	fal := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "test", Enabled: true, Models: []string{"fal-ai/bytedance/dreamactor/v2"}}
	textChannel := model.ModelChannel{
		Protocol: "openai", BaseURL: "https://example.test/v1", APIKey: "test", Enabled: true,
		Models: []string{"motion-model", "text-one", "text-two"}, ModelCapabilities: map[string]string{"motion-model": "video"},
	}
	var settings model.Settings
	settings.Private.Channels = []model.ModelChannel{fal, textChannel}
	settings.Public.ModelChannel.DefaultTextModel = " text-two "
	if channel, name := modelDescriptionTextChannel(settings); name != "text-two" || channel.BaseURL != textChannel.BaseURL {
		t.Fatalf("expected configured text model on compatible channel, got %q", name)
	}
	settings.Public.ModelChannel.DefaultTextModel = "motion-model"
	if _, name := modelDescriptionTextChannel(settings); name != "text-one" {
		t.Fatalf("expected another text model, got %q", name)
	}
	settings.Private.Channels[1].Enabled = false
	if _, name := modelDescriptionTextChannel(settings); name != "" {
		t.Fatalf("unexpected model selected from unavailable text channels: %q", name)
	}
}

func TestTranslateModelDescriptionReturnsChinesePreview(t *testing.T) {
	const original = "Moves a character using a driving video of up to 30 seconds."
	const translated = "使用最长 30 秒的驱动视频给角色添加动作。"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string              `json:"model"`
			Messages []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("invalid request: %v", err)
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test" ||
			body.Model != "text-model" || len(body.Messages) != 2 || body.Messages[1]["content"] != original || body.Messages[1]["role"] != "user" {
			t.Errorf("unexpected translation request: %s %+v", r.URL.Path, body)
		}
		response := fmt.Sprintf(`{"choices":[{"message":{"content":%q}}]}`, translated)
		_, _ = w.Write([]byte(response))
	}))
	defer upstream.Close()
	channel := model.ModelChannel{Protocol: "openai", APIKey: "test", BaseURL: upstream.URL}
	got, err := translateModelDescription(context.Background(), channel, "text-model", original)
	if err != nil || got != translated {
		t.Fatalf("unexpected preview %q, error %v", got, err)
	}
}

func TestAdminTranslateModelDescriptionUsesReviewedCopy(t *testing.T) {
	for original, reviewed := range modelDescriptionZH {
		result, err := AdminTranslateModelDescription(context.Background(), "fal", "sample", original)
		if err != nil || result.Original != strings.TrimSpace(original) || result.Description != reviewed {
			t.Fatalf("reviewed translation not returned: %+v, %v", result, err)
		}
		break
	}
}
