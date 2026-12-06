package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

type billingRoundTripper func(*http.Request) (*http.Response, error)

func (f billingRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func billingResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}
func billingFixtureChannel() model.ModelChannel {
	return model.ModelChannel{ID: "fal-test", Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture-not-a-secret"}
}
func installBillingClient(t *testing.T, transport billingRoundTripper) {
	t.Helper()
	old := falBillingHTTPClient
	falBillingHTTPClient = &http.Client{Transport: transport}
	falBillingAccessCache.Lock()
	falBillingAccessCache.items = map[string]falBillingAccessEntry{}
	falBillingAccessCache.Unlock()
	t.Cleanup(func() {
		falBillingHTTPClient = old
		falBillingAccessCache.Lock()
		falBillingAccessCache.items = map[string]falBillingAccessEntry{}
		falBillingAccessCache.Unlock()
	})
}

func TestFalBillingAccessUsesRandomFilteredRequestAndCaches(t *testing.T) {
	calls := 0
	installBillingClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		wantAuthorization := "Key fixture-not-a-secret"
		if calls == 2 {
			wantAuthorization = "Key changed-key"
		}
		if r.URL.Host != "api.fal.ai" || r.URL.Path != "/v1/models/billing-events" || r.URL.Query().Get("request_id") == "" || r.URL.Query().Get("source") != "billed" || r.Header.Get("Authorization") != wantAuthorization {
			t.Fatalf("unsafe billing request: %s", r.URL)
		}
		return billingResponse(200, `{"billing_events":[],"has_more":false,"next_cursor":null}`), nil
	})
	channel := billingFixtureChannel()
	if err := EnsureFalBillingAccess(context.Background(), channel); err != nil {
		t.Fatal(err)
	}
	if err := EnsureFalBillingAccess(context.Background(), channel); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("permission probes=%d", calls)
	}
	channel.APIKey = "changed-key"
	if err := EnsureFalBillingAccess(context.Background(), channel); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("new credential reused permission cache")
	}
}

func TestFalBillingRefusesGatewaysAndHidesProviderErrors(t *testing.T) {
	calls := 0
	installBillingClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		return billingResponse(403, `{"detail":"provider-secret-should-never-escape"}`), nil
	})
	for _, base := range []string{"http://queue.fal.run", "https://gateway.example.com", "https://queue.fal.run.evil.example", "https://user@queue.fal.run", "https://queue.fal.run?forward=other"} {
		ch := billingFixtureChannel()
		ch.BaseURL = base
		if err := EnsureFalBillingAccess(context.Background(), ch); err == nil {
			t.Fatalf("gateway accepted: %s", base)
		}
	}
	if calls != 0 {
		t.Fatal("credentials sent to unapproved billing origin")
	}
	err := EnsureFalBillingAccess(context.Background(), billingFixtureChannel())
	if err == nil || strings.Contains(err.Error(), "provider-secret") {
		t.Fatalf("unsafe permission error %v", err)
	}
}

func TestFalBillingRequiresOneCompleteMatchingBill(t *testing.T) {
	for _, test := range []struct {
		body  string
		want  int64
		valid bool
	}{
		{`[{"request_id":"request","endpoint_id":"model","cost_estimate_nano_usd":820000000,"cost_total":0.82}]`, 820000000, true},
		{`[{"request_id":"request","endpoint_id":"model","cost_estimate_nano_usd":0,"cost_total":0}]`, 0, true},
		{`[{"request_id":"request","endpoint_id":"model","cost_total":0.123456789}]`, 123456789, true},
		{`[]`, 0, false},
		{`[{"request_id":"other","endpoint_id":"model","cost_total":1}]`, 0, false},
		{`[{"request_id":"request","endpoint_id":"other","cost_total":1}]`, 0, false},
		{`[{"request_id":"request","endpoint_id":"model","cost_total":1,"currency":"EUR"}]`, 0, false},
		{`[{"request_id":"request","endpoint_id":"model"}]`, 0, false},
		{`[{"request_id":"request","endpoint_id":"model","cost_total":-1}]`, 0, false},
		{`[{"request_id":"request","endpoint_id":"model","cost_estimate_nano_usd":1,"cost_total":1}]`, 0, false},
		{`[{"request_id":"request","endpoint_id":"model","cost_total":1},{"request_id":"request","endpoint_id":"model","cost_total":2}]`, 0, false},
	} {
		var events []falBillingEvent
		if err := json.Unmarshal([]byte(test.body), &events); err != nil {
			t.Fatal(err)
		}
		got, err := falBillingCost(events, "request", "model")
		if (err == nil) != test.valid || err == nil && got != test.want {
			t.Fatalf("bill %s: cost=%d, err=%v", test.body, got, err)
		}
	}
}

func TestFalBillingRejectsIncompletePagesAndSnapshotsMultiplier(t *testing.T) {
	for _, body := range []string{`{"billing_events":[]}`, `{"billing_events":[],"has_more":true,"next_cursor":"more"}`, `{"billing_events":[],"has_more":false,"next_cursor":"more"}`} {
		installBillingClient(t, func(*http.Request) (*http.Response, error) { return billingResponse(200, body), nil })
		if _, err := readFalBillingEvents(context.Background(), billingFixtureChannel(), "request", "model", time.Now().UTC().Format(time.RFC3339)); err == nil {
			t.Fatalf("incomplete billing feed accepted: %s", body)
		}
	}
	for _, test := range []struct {
		nano         int64
		factor, want float64
	}{{820000000, 1.5, 123}, {820000000, 2, 164}, {1, 1.5, 0}, {33333, 1.5, .00}, {33334, 1.5, .01}} {
		got, err := falBillingCredits(test.nano, test.factor)
		if err != nil || got != test.want {
			t.Fatalf("billing conversion=%v, expected=%v, err=%v", got, test.want, err)
		}
	}
	ch := billingFixtureChannel()
	fingerprint := FalBillingChannelFingerprint(ch, "model")
	if fingerprint == FalBillingChannelFingerprint(ch, "other") {
		t.Fatal("model identity absent from billing snapshot")
	}
	ch.APIKey = "new-account-key"
	if fingerprint == FalBillingChannelFingerprint(ch, "model") {
		t.Fatal("credential identity absent from billing snapshot")
	}
}

func TestFalBillingResponseExposesOnlyPublicSettlementFields(t *testing.T) {
	response := VideoTaskResponse(model.VideoTask{BillingMode: "fal_actual", BillingMultiplier: 1.5, BillingStatus: "settled", BillingFinalCredits: 0, BillingChannelFingerprint: "private-fingerprint", BillingError: "private-diagnostic", BillingCostNanoUSD: 123})
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "private-") || strings.Contains(string(data), "billingCostNanoUSD") {
		t.Fatal("private billing fields escaped")
	}
	if value, ok := response["billingFinalCredits"]; !ok || value != float64(0) {
		t.Fatal("explicit zero final bill omitted")
	}
}
