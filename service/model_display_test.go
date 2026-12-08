package service

import (
	"encoding/json"
	"testing"
)

func TestFalModelDisplayOnlyPublishesRequestedPresentationFields(t *testing.T) {
	data := []byte(`{"models":[{"endpoint_id":"demo/image","metadata":{"display_name":"Demo","description":"Official description","thumbnail_url":"https://example.com/cover.jpg","category":"text-to-image","tags":["fast"],"api_key":"private","is_favorited":true}},{"endpoint_id":"other","metadata":{"display_name":"Not enabled"}}]}`)
	rows, err := decodeFalModelDisplays(data, []string{"demo/image"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows["demo/image"].ThumbnailURL != "https://example.com/cover.jpg" {
		t.Fatalf("unexpected rows: %#v", rows)
	}
	raw := mergeModelDisplay(json.RawMessage(`{"name":"Custom name","generation_contract":{"status":"unadapted"}}`), rows["demo/image"])
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result["name"] != "Custom name" || result["description"] != "Official description" || result["generation_contract"] == nil {
		t.Fatalf("metadata lost: %s", raw)
	}
	if result["api_key"] != nil || result["is_favorited"] != nil {
		t.Fatal("non-presentation data leaked")
	}
}

func TestFalModelDisplayRejectsUnsafeThumbnailAndMalformedResponse(t *testing.T) {
	for _, thumbnail := range []string{"javascript:alert(1)", "https://secret@example.com/a.jpg", "data:image/png;base64,abc", "http://example.com/a.jpg"} {
		data, _ := json.Marshal(map[string]any{"models": []any{map[string]any{"endpoint_id": "demo", "metadata": map[string]any{"thumbnail_url": thumbnail}}}})
		rows, err := decodeFalModelDisplays(data, []string{"demo"})
		if err != nil || rows["demo"].ThumbnailURL != "" {
			t.Fatalf("unsafe thumbnail accepted: %s", thumbnail)
		}
	}
	if _, err := decodeFalModelDisplays([]byte(`{"models":`), []string{"demo"}); err == nil {
		t.Fatal("malformed response accepted")
	}
}

func TestModelDisplayChineseDescriptionsFollowReviewedSource(t *testing.T) {
	for source, translated := range modelDescriptionZH {
		if source == "" || translated == "" || localizedModelDescription(source) != translated {
			t.Fatal("invalid reviewed translation")
		}
		data, _ := json.Marshal(map[string]any{"models": []any{map[string]any{"endpoint_id": "demo", "metadata": map[string]any{"description": source}}}})
		rows, err := decodeFalModelDisplays(data, []string{"demo"})
		if err != nil || rows["demo"].Description != translated {
			t.Fatal("catalog did not use Chinese description")
		}
	}
	if localizedModelDescription("New official description") != "New official description" {
		t.Fatal("unreviewed copy must retain its original")
	}
}

func TestModelDisplayPublishesTranslationWithoutOriginalDraft(t *testing.T) {
	raw := json.RawMessage(`{"description":"已审核的中文简介","description_original":"original draft","generation_contract":{"status":"ready"}}`)
	published := publicModelDisplayMetadata(raw)
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(published, &metadata); err != nil {
		t.Fatal(err)
	}
	if string(metadata["description"]) != `"已审核的中文简介"` || metadata["description_original"] != nil || metadata["generation_contract"] == nil {
		t.Fatalf("unexpected published metadata: %s", published)
	}
}
