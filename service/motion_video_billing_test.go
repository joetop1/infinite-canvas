package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

const dreamActorV2 = "fal-ai/bytedance/dreamactor/v2"

func TestMotionFlatPriceAndPrecharge(t *testing.T) {
	policy := testMotionPolicy()
	channel := model.ModelChannel{ID: "motion", Enabled: true, Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "test",
		StrictContracts: true, Models: []string{dreamActorV2}, VideoPolicies: map[string]model.VideoModelPolicy{dreamActorV2: policy}}
	price := .05
	api := falUnitPrice{EndpointID: dreamActorV2, Unit: "seconds", Price: &price, Currency: "USD"}
	page := falPricePage{Endpoint: dreamActorV2, Unit: "seconds", Price: &price}
	if path := os.Getenv("CANVAS_DREAMACTOR_PRICE_PAGE"); path != "" {
		capture, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		page, err = parseFalPricePage(capture, dreamActorV2)
		if err != nil {
			t.Fatal(err)
		}
	}
	contract := model.MediaContract{Status: "ready", Capability: "video", Mode: model.VideoPolicyModeMotionTransfer}
	cacheOfficialPriceContract(t, channel, dreamActorV2, contract, time.Now().Add(time.Hour))
	rows := officialPriceProposalForChannel(channel, dreamActorV2, api, page)
	if len(rows) != 1 || !rows[0].CanApply || rows[0].USD == nil || *rows[0].USD != .05 || rows[0].BillingRule != model.BillingRuleFalActual ||
		rows[0].PrechargeBasis != policy.PrechargeBasis || rows[0].Resolution != "" {
		t.Fatalf("expected a flat price from the reviewed motion policy, got %#v", rows)
	}
	old := model.ModelCost{Model: "existing/video", Credits: 17, BillingRule: model.BillingRulePerSecond}
	dormant := model.ModelCost{Model: dreamActorV2, Resolution: "720", Credits: 12}
	active := model.ModelCost{Model: dreamActorV2, Credits: *rows[0].USD * 100 * 1.5, BillingRule: rows[0].BillingRule,
		BillingMode: rows[0].BillingMode, BillingMultiplier: 1.5}
	costs := []model.ModelCost{old, dormant, active}
	if got := activeMotionVideoPrices(costs, []model.ModelChannel{channel}); !reflect.DeepEqual(got, []model.ModelCost{old, active}) {
		t.Fatalf("motion price validation changed another model or left an active tier: %#v", got)
	}
	for _, example := range []struct {
		basis           string
		offset, credits float64
	}{
		{model.VideoPolicyPrechargeDriverDuration, 0, 75},
		{model.VideoPolicyPrechargeEstimatedOutput, -1, 67.5},
	} {
		policy.PrechargeBasis, policy.OutputDurationOffsetSeconds = example.basis, example.offset
		channel.VideoPolicies[dreamActorV2] = policy
		quote, err := motionVideoBillingQuote(costs, channel, dreamActorV2, 10)
		if err != nil || quote.Credits != example.credits || quote.BillingMode != model.BillingRuleFalActual || quote.BillingMultiplier != 1.5 ||
			quote.BillingChannelFingerprint != FalBillingChannelFingerprint(channel, dreamActorV2) {
			t.Fatalf("unexpected motion billing quote: %#v, %v", quote, err)
		}
	}
	if _, err := motionVideoBillingQuote(costs, channel, dreamActorV2, 30.5); err == nil {
		t.Fatal("video outside the configured duration was accepted")
	}
	if _, err := videoBillingQuote(costs, channel, dreamActorV2, "", 10, nil); err == nil {
		t.Fatal("client duration bypassed the motion preflight")
	}
	page.Details, page.ScopedDetails = "Your request will cost $0.05 per second. Additional charges apply.", true
	if verifiedFalFlatSecondPrice(dreamActorV2, api, page) {
		t.Fatal("conditional price was accepted as flat")
	}
}

func TestDreamActorAdminSyncSaveAndRefresh(t *testing.T) {
	const child = "CANVAS_DREAMACTOR_SYNC_TEST_CHILD"
	if os.Getenv(child) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDreamActorAdminSyncSaveAndRefresh$", "-test.v")
		command.Env = append(os.Environ(), child+"=1")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated settings verification: %v\n%s", err, output)
		}
		t.Log(string(output))
		return
	}
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: filepath.Join(t.TempDir(), "settings.sqlite")}
	readCapture := func(key, fallback string) string {
		if path := os.Getenv(key); path != "" {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		return fallback
	}
	schema := readCapture("CANVAS_DREAMACTOR_OPENAPI", `{"info":{"x-fal-metadata":{"category":"video-to-video"}},"paths":{"/fal-ai/bytedance/dreamactor/v2":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}}},"components":{"schemas":{"Input":{"type":"object","required":["image_url","video_url"],"properties":{"image_url":{"type":"string"},"video_url":{"type":"string"}}}}}}`)
	page := readCapture("CANVAS_DREAMACTOR_PRICE_PAGE", `self.__next_f.push([1,"{\"publicEndpointBilling\":{\"endpoint\":\"fal-ai/bytedance/dreamactor/v2\",\"billing_unit\":\"seconds\",\"price\":0.05}}"]);`)
	apiPrice := readCapture("CANVAS_DREAMACTOR_PRICE_API", `{"prices":[{"endpoint_id":"fal-ai/bytedance/dreamactor/v2","unit":"seconds","unit_price":0.05,"currency":"USD"}],"has_more":false}`)
	response := func(body string) *http.Response {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
	}
	safeProxyHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/openapi/queue/openapi.json":
			return response(schema), nil
		case "/models/" + dreamActorV2:
			return response(page), nil
		case "/v1/models/pricing":
			return response(apiPrice), nil
		default:
			return nil, fmt.Errorf("unexpected provider path %s", request.URL.Path)
		}
	})}
	falBillingHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/v1/models/billing-events" {
			return nil, fmt.Errorf("unexpected billing path %s", request.URL.Path)
		}
		return response(`{"billing_events":[],"has_more":false,"next_cursor":null}`), nil
	})}
	var original []model.ModelCost
	if err := json.Unmarshal([]byte(readCapture("CANVAS_EXISTING_VIDEO_PRICES", `[{"model":"old/video","credits":5,"billingRule":"per_second"}]`)), &original); err != nil {
		t.Fatal(err)
	}
	policy := testMotionPolicy()
	policy.PrechargeBasis, policy.OutputDurationOffsetSeconds = model.VideoPolicyPrechargeDriverDuration, 0
	channel := model.ModelChannel{ID: "fal-verification", Name: "Fal", Enabled: true, Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture",
		StrictContracts: true, Models: []string{dreamActorV2}, VideoPolicies: map[string]model.VideoModelPolicy{dreamActorV2: policy}}
	settings := model.Settings{Private: model.PrivateSetting{Channels: []model.ModelChannel{channel}}}
	settings.Public.ModelChannel.AvailableModels = []string{dreamActorV2}
	settings.Public.ModelChannel.ModelCosts = original
	if _, err := repository.SaveSettings(settings, now()); err != nil {
		t.Fatal(err)
	}
	catalog, err := AdminMediaContracts(nil, channel)
	if err != nil || catalog.ModelCapabilities[dreamActorV2] != "video" {
		t.Fatalf("model did not sync: %+v, %v", catalog, err)
	}
	channel.ModelCapabilities, channel.ModelMetadata = catalog.ModelCapabilities, catalog.ModelMetadata
	settings.Private.Channels[0] = channel
	rows, err := AdminChannelPrices(context.Background(), nil, channel)
	if err != nil || len(rows) != 1 || !rows[0].CanApply || rows[0].USD == nil || *rows[0].USD != .05 {
		t.Fatalf("official price did not sync: %+v, %v", rows, err)
	}
	settings.Public.ModelChannel.ModelCosts = append(append([]model.ModelCost(nil), original...), model.ModelCost{
		Model: dreamActorV2, Credits: *rows[0].USD * 100 * 1.5,
		BillingRule: rows[0].BillingRule, BillingMode: rows[0].BillingMode, BillingMultiplier: 1.5,
	})
	if _, err := SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	refreshed, err := AdminSettings()
	if err != nil {
		t.Fatal(err)
	}
	costs := refreshed.Public.ModelChannel.ModelCosts
	if len(costs) != len(original)+1 || !reflect.DeepEqual(costs[:len(original)], original) {
		t.Fatal("existing prices or billing methods changed on save")
	}
	if !reflect.DeepEqual(refreshed.Private.Channels[0].VideoPolicies[dreamActorV2], policy) ||
		costs[len(original)].Credits != 7.5 || costs[len(original)].BillingMode != model.BillingRuleFalActual || costs[len(original)].BillingMultiplier != 1.5 {
		t.Fatalf("motion policy or price did not survive refresh: %+v", costs[len(original)])
	}
	character, driver := "https://example.com/portrait.png", "https://example.com/driver.mp4"
	prepared, err := PrepareMediaContractInput(channel, dreamActorV2, "/videos", map[string]any{
		"input_reference[]": []string{character}, "video_reference[]": []string{driver},
	}, nil)
	if err != nil || prepared["image_url"] != character || prepared["video_url"] != driver || prepared["prompt"] != nil {
		t.Fatalf("saved template failed to prepare the official inputs: %+v, %v", prepared, err)
	}
	if quote, err := PrepareMotionVideoBilling(context.Background(), channel, dreamActorV2, 10); err != nil || quote.Credits != 75 {
		t.Fatalf("saved price did not reach billing: %+v, %v", quote, err)
	}
	t.Logf("DreamActor policy and 7.50 points/second refreshed successfully; %d original rows matched", len(original))
}
