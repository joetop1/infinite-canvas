package service

import (
	"context"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestGeminiFamilyNonStrictAccessStillValidatesPreparedInput(t *testing.T) {
	const name = "google/gemini-omni-flash/v1.2/extend"
	entry, channel := geminiFixtureContract(t, "extend", name)
	if entry.Description.Status != "ready" {
		t.Fatal(entry.Description.Reason)
	}
	channel.StrictContracts = false
	if err := CheckMediaContractAccess(context.Background(), channel, name, []byte(`{"prompt":"continue","video_url":"https://example.com/video.mp4","resolution":"720p","duration":11}`)); err == nil {
		t.Fatal("non-strict Gemini skipped actual-input validation")
	}
	if err := CheckMediaContractAccess(context.Background(), model.ModelChannel{Protocol: "fal"}, "unknown/model", []byte(`not JSON`)); err != nil {
		t.Fatal("unrelated non-strict behavior changed")
	}
}
