package service

import (
	"context"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestCancelledGeminiOnlyKnownRejectionsCanRefund(t *testing.T) {
	input := VideoGenerationInput{Model: "google/gemini-omni-flash/v1.2/edit", BillingMode: "fal_actual"}
	if !canFinalizeCancelledFalRejection(input, VideoSubmission{Rejected: true}, nil) {
		t.Fatal("known pre-submit rejection cannot finalize cancelled reserve")
	}
	for _, result := range []VideoSubmission{
		{}, {Accepted: true}, {Accepted: true, UpstreamTaskID: "accepted"}, {Rejected: true, UpstreamTaskID: "accepted"}, {Rejected: true, UpstreamVideoID: "video"}, {Rejected: true, Accepted: true}, {Rejected: true, ContentAvailable: true}, {Rejected: true, VideoURL: "https://example.com/result.mp4"},
	} {
		if canFinalizeCancelledFalRejection(input, result, nil) {
			t.Fatalf("accepted or uncertain result may refund: %+v", result)
		}
	}
	if canFinalizeCancelledFalRejection(input, VideoSubmission{Rejected: true}, context.DeadlineExceeded) {
		t.Fatal("network uncertainty may refund cancelled task")
	}
	for _, name := range []string{"google/gemini-omni-flash/v1.2/image-to-video", "google/gemini-omni-flash/v1.2/edit?custom=1", "other/edit"} {
		input.Model = name
		if canFinalizeCancelledFalRejection(input, VideoSubmission{Rejected: true}, nil) {
			t.Fatalf("legacy or unreviewed cancellation semantics changed: %s", name)
		}
	}
	input.Model = "google/gemini-omni-flash/v1.2/edit"
	input.BillingMode = ""
	if canFinalizeCancelledFalRejection(input, VideoSubmission{Rejected: true}, nil) {
		t.Fatal("legacy billing mode may refund through new finalizer")
	}
}

func TestCancelledGeminiRetainsOnlyKnownAcceptedRequestIDs(t *testing.T) {
	input := VideoGenerationInput{Model: "google/gemini-omni-flash/v1.2/edit", BillingMode: "fal_actual"}
	if !canRetainCancelledFalSubmission(input, VideoSubmission{Accepted: true, UpstreamTaskID: "provider-request"}, nil) {
		t.Fatal("accepted provider ID not retained after cancellation")
	}
	for _, result := range []VideoSubmission{{}, {Accepted: true}, {Accepted: true, UpstreamVideoID: "video-only"}, {Accepted: true, Rejected: true, UpstreamTaskID: "contradictory"}, {Rejected: true, UpstreamTaskID: "rejected"}, {UpstreamTaskID: "not-accepted"}} {
		if canRetainCancelledFalSubmission(input, result, nil) {
			t.Fatalf("uncertain result treated as accepted: %+v", result)
		}
	}
	if canRetainCancelledFalSubmission(input, VideoSubmission{Accepted: true, UpstreamTaskID: "request"}, context.DeadlineExceeded) {
		t.Fatal("network error became accepted cancellation")
	}
	input.Model = "google/gemini-omni-flash/v1.2/image-to-video"
	if canRetainCancelledFalSubmission(input, VideoSubmission{Accepted: true, UpstreamTaskID: "request"}, nil) {
		t.Fatal("legacy cancellation semantics changed")
	}
}

func TestCancelledExplicitFalBillingRequiresQuoteIdentity(t *testing.T) {
	input := VideoGenerationInput{
		Model: "fal-ai/new-video-model", BillingMode: model.BillingRuleFalActual,
		BillingRule: model.BillingRuleFalActual, BillingChannelFingerprint: "verified-channel",
	}
	accepted := VideoSubmission{Accepted: true, UpstreamTaskID: "official-request"}
	rejected := VideoSubmission{Rejected: true}
	if !canRetainCancelledFalSubmission(input, accepted, nil) || !canFinalizeCancelledFalRejection(input, rejected, nil) {
		t.Fatal("explicit Fal jobs must preserve an accepted request or refund a known rejection")
	}
	if canFinalizeCancelledFalRejection(input, rejected, context.DeadlineExceeded) {
		t.Fatal("uncertain requests must not be refunded")
	}
	input.BillingChannelFingerprint = ""
	if canRetainCancelledFalSubmission(input, accepted, nil) || canFinalizeCancelledFalRejection(input, rejected, nil) {
		t.Fatal("an unverified channel must not qualify for explicit billing recovery")
	}
}
