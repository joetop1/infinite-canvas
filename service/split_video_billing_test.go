package service

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestSplitVideoSettingsAndSettlement(t *testing.T) {
	const child = "CANVAS_SPLIT_VIDEO_SETTLEMENT_TEST_CHILD"
	if os.Getenv(child) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSplitVideoSettingsAndSettlement$", "-test.v")
		command.Env = append(os.Environ(), child+"=1")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("isolated split-video verification: %v\n%s", err, output)
		} else {
			t.Log(string(output))
		}
		return
	}

	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: filepath.Join(t.TempDir(), "settings.sqlite")}
	cases := []struct {
		suffix, mode, example     string
		source, inputs, output    float64
		reserve, billUSD, charged float64
	}{
		{"reference-to-video", model.VideoPolicyModeReferenceVideo, "A 5-second output with 5 seconds of reference video costs $1.12 at 720p.", 0, 5, 5, 168, .56, 84},
		{"edit-video", model.VideoPolicyModeEditVideo, "Editing a 10-second source into a 10-second output costs $4.48 at 1080p, without additional reference video.", 6, 8, 6, 226.8, .756, 113.4},
		{"extend-video", model.VideoPolicyModeExtendVideo, "Extending a 10-second source by 5 seconds costs $3.08 at 1080p, without additional reference video.", 10, 13, 4, 247.8, .826, 123.9},
	}
	const prefix = "alibaba/happy-wan/prime/"
	const rates = "Generated video costs **$0.068/sec** at **480p**, **$0.14/sec** at **720p**, and **$0.28/sec** at **1080p**. Input video is billed at the output resolution at **$0.0408/sec** for **480p**, **$0.084/sec** for **720p**, and **$0.168/sec** for **1080p**. "
	const promotion = "\n\n**Limited-time offer:** Get **50% off** this endpoint until **December 14, 2026 at 00:00 UTC**."
	videoLimits := model.VideoPolicyMediaLimits{MaxItems: 9, MaxBytes: 100000000, MinSeconds: 2, MaxSeconds: 45, TotalSeconds: 45, MinFPS: 24, MaxFPS: 60}
	sourceLimits := videoLimits
	sourceLimits.MaxItems = 1
	channel := billingFixtureChannel()
	channel.Enabled, channel.StrictContracts = true, true
	channel.VideoPolicies = map[string]model.VideoModelPolicy{}
	schemas, pages, invoices := map[string]string{}, map[string]string{}, map[string]string{}
	var basePrices []falUnitPrice
	baseRate := .05
	for _, c := range cases {
		name := prefix + c.suffix
		policy := model.VideoModelPolicy{
			Mode: c.mode, VideoTotalSeconds: 45, Videos: &videoLimits,
			OfficialPricing: model.VideoPolicyOfficialPricing{Kind: model.VideoPriceMappingFalSplitSeconds, Resolutions: []string{"480p", "720p", "1080p"}},
		}
		if c.source > 0 {
			policy.SourceVideo = &sourceLimits
		}
		if c.mode != model.VideoPolicyModeExtendVideo {
			policy.Images = &model.VideoPolicyMediaLimits{MaxItems: 10, MaxBytes: 10 << 20}
			policy.Audios = &model.VideoPolicyMediaLimits{MaxItems: 10, MaxBytes: 15000000, MinSeconds: 2, MaxSeconds: 45, TotalSeconds: 45}
		}
		channel.Models = append(channel.Models, name)
		channel.VideoPolicies[name] = policy
		schemas[name] = readSplitVideoFixture(t, c.suffix+".json", splitVideoSchemaFixture(name, policy))
		details, _ := json.Marshal(rates + c.example + promotion)
		frame, _ := json.Marshal([]any{1, fmt.Sprintf(
			`{"id":%q,"modelUrl":%q,"pricingInfoOverride":%s}{"publicEndpointBilling":{"endpoint":%q,"billing_unit":"seconds","price":0.05}}`,
			name, "https://fal.run/"+name, details, name)})
		pages[name] = readSplitVideoFixture(t, c.suffix+".html", "self.__next_f.push("+string(frame)+");")
		basePrices = append(basePrices, falUnitPrice{EndpointID: name, Price: &baseRate, Unit: "seconds", Currency: "USD"})
		invoices[c.suffix] = fmt.Sprintf(`[{"request_id":%q,"endpoint_id":%q,"cost_total":%v}]`, c.suffix, name, c.billUSD)
	}
	pricingBody, _ := json.Marshal(map[string]any{"prices": basePrices, "has_more": false})
	safeProxyHTTPClient = &http.Client{Transport: billingRoundTripper(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/openapi/queue/openapi.json":
			return billingResponse(200, schemas[r.URL.Query().Get("endpoint_id")]), nil
		case "/v1/models/pricing":
			return billingResponse(200, string(pricingBody)), nil
		}
		if page := pages[strings.TrimPrefix(r.URL.Path, "/models/")]; page != "" {
			return billingResponse(200, page), nil
		}
		return nil, fmt.Errorf("unexpected provider path %s", r.URL.Path)
	})}
	installBillingClient(t, func(r *http.Request) (*http.Response, error) {
		events := invoices[r.URL.Query().Get("request_id")]
		if events == "" {
			events = "[]"
		}
		return billingResponse(200, fmt.Sprintf(`{"billing_events":%s,"has_more":false,"next_cursor":null}`, events)), nil
	})

	settings := model.Settings{Private: model.PrivateSetting{Channels: []model.ModelChannel{channel}}}
	var original []model.ModelCost
	if err := json.Unmarshal([]byte(readSplitVideoFixture(t, "existing-prices.json",
		`[{"model":"old/video","credits":5,"billingRule":"per_second"},{"model":"old/image","credits":3,"billingRule":"per_image"}]`)), &original); err != nil {
		t.Fatal(err)
	}
	settings.Public.ModelChannel.ModelCosts = original
	if _, err := repository.SaveSettings(settings, now()); err != nil {
		t.Fatal(err)
	}
	catalog, err := AdminMediaContracts(nil, channel)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range channel.Models {
		if entry := cachedMediaContract(channel, name); entry == nil || entry.Description.Status != "ready" {
			t.Fatalf("sync %s: %+v (%s)", name, entry, catalog.ModelMetadata[name])
		}
	}
	channel.ModelCapabilities, channel.ModelMetadata = catalog.ModelCapabilities, catalog.ModelMetadata
	settings.Private.Channels[0] = channel
	rows, err := AdminChannelPrices(context.Background(), nil, channel)
	if err != nil || len(rows) != 9 {
		t.Fatalf("official split prices: %+v, %v", rows, err)
	}
	costs := append([]model.ModelCost(nil), original...)
	for _, row := range rows {
		if !row.CanApply || row.USD == nil || row.InputVideoUSDPerSecond == nil {
			t.Fatalf("incomplete official price: %+v", row)
		}
		costs = append(costs, model.ModelCost{
			Model: row.Model, Resolution: row.Resolution, Credits: normalizeCredits(*row.USD * 150),
			InputVideoCreditsPerSecond: normalizeCredits(*row.InputVideoUSDPerSecond * 150),
			BillingMode:                row.BillingMode, BillingRule: row.BillingRule, BillingMultiplier: 1.5,
		})
	}
	settings.Public.ModelChannel.ModelCosts = costs
	if _, err := SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	refreshed, err := AdminSettings()
	if err != nil || !reflect.DeepEqual(refreshed.Public.ModelChannel.ModelCosts, costs) ||
		!reflect.DeepEqual(refreshed.Private.Channels[0].VideoPolicies, channel.VideoPolicies) {
		t.Fatalf("prices or policies changed on refresh: %v", err)
	}
	if refreshed.Private.Channels[0].APIKey != "" {
		t.Fatal("admin settings returned the channel credential")
	}
	if _, err := SaveSettings(refreshed); err != nil {
		t.Fatalf("saving refreshed admin settings: %v", err)
	}
	persisted, err := repository.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(persisted.Public.ModelChannel.ModelCosts, costs) ||
		!reflect.DeepEqual(persisted.Private.Channels[0].VideoPolicies, channel.VideoPolicies) ||
		persisted.Private.Channels[0].APIKey != channel.APIKey {
		t.Fatal("saving refreshed admin settings changed prices, policies, or the channel credential")
	}
	t.Logf("saved and refreshed three video policies and 9 split prices; %d existing price rows were unchanged", len(original))

	user := model.User{ID: "split-video-test", Username: "split-video-test", Credits: 1000}
	if _, err := repository.SaveUser(user); err != nil {
		t.Fatal(err)
	}
	balance := user.Credits
	ctx := context.Background()
	for _, c := range cases {
		name := prefix + c.suffix
		source := "https://example.com/source.mp4"
		request := map[string]any{"prompt": "follow the subject", "resolution_name": "720p", "video_reference[]": []string{"https://example.com/reference.mp4"}}
		if c.source > 0 {
			request["source_video"] = source
		}
		if c.mode != model.VideoPolicyModeEditVideo {
			request["seconds"] = c.output
		}
		input, err := PrepareMediaContractInput(channel, name, "/videos", request, nil)
		if err != nil || (c.source > 0 && input["video_url"] != source) || (c.mode == model.VideoPolicyModeEditVideo && input["duration"] != nil) {
			t.Fatalf("%s official request: %+v, %v", c.suffix, input, err)
		}
		body, _ := json.Marshal(input)
		quote, outputSeconds, err := PrepareSplitVideoBilling(ctx, channel, name, body, c.source, c.inputs)
		if err != nil || quote.Credits != c.reserve || outputSeconds != c.output || quote.BillingMultiplier != 1.5 {
			t.Fatalf("%s precharge: %+v, output=%v, %v", c.suffix, quote, outputSeconds, err)
		}
		preflightCalls, providerCalls := 0, 0
		taskInput := VideoGenerationInput{
			UserID: user.ID, ChannelID: channel.ID, Model: name, ClientTaskID: c.suffix, Fingerprint: c.suffix,
			Preflight: func(context.Context) (VideoGenerationPreflight, error) {
				preflightCalls++
				return VideoGenerationPreflight{VideoBillingQuote: quote}, nil
			},
		}
		mockProvider := func(context.Context) (VideoSubmission, error) {
			providerCalls++
			return VideoSubmission{Accepted: true, Status: "completed", UpstreamTaskID: c.suffix, VideoURL: "https://example.com/output.mp4"}, nil
		}
		task, created, err := SubmitVideoGeneration(ctx, taskInput, mockProvider)
		if err != nil || !created || task.ReservedCredits != c.reserve || task.Status != "completed" {
			t.Fatalf("%s submit: %+v, %v", c.suffix, task, err)
		}
		if _, created, err := SubmitVideoGeneration(ctx, taskInput, mockProvider); err != nil || created || providerCalls != 1 || preflightCalls != 1 {
			t.Fatalf("%s repeated provider call or reserve", c.suffix)
		}
		settleFalBillingTask(ctx, []model.ModelChannel{channel}, task)
		settled, found, err := repository.GetVideoTaskByID(task.ID)
		if err != nil || !found || settled.BillingStatus != "settled" || settled.BillingFinalCredits != c.charged {
			t.Fatalf("%s settlement: %+v, %v", c.suffix, settled, err)
		}
		settleFalBillingTask(ctx, []model.ModelChannel{channel}, settled)
		balance = normalizeCredits(balance - c.charged)
		current, found, err := repository.GetUserByID(user.ID)
		if err != nil || !found || normalizeCredits(current.Credits) != balance {
			t.Fatalf("%s balance: got %v, want %v, %v", c.suffix, current.Credits, balance, err)
		}
		t.Logf("%s completed mocked generation: reserve %.2f, billed %.3f USD, settled %.2f points", c.suffix, c.reserve, c.billUSD, c.charged)
	}
}

func readSplitVideoFixture(t *testing.T, file, fallback string) string {
	t.Helper()
	if dir := os.Getenv("CANVAS_SPLIT_VIDEO_FIXTURES"); dir != "" {
		content, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	return fallback
}

func splitVideoSchemaFixture(name string, policy model.VideoModelPolicy) string {
	properties := `"prompt":{"type":"string"},"resolution":{"type":"string","enum":["480p","720p","1080p"],"default":"1080p"},"audio":{"type":"boolean","default":true},"reference_video_urls":{"type":"array","maxItems":9,"items":{"type":"string"}}`
	required := `"prompt"`
	if policy.SourceVideo != nil {
		required += `,"video_url"`
		properties += `,"video_url":{"type":"string"}`
	}
	if policy.Mode != model.VideoPolicyModeEditVideo {
		properties += `,"duration":{"anyOf":[{"type":"integer","minimum":2,"maximum":45},{"type":"null"}],"default":5}`
	}
	if policy.Images != nil {
		properties += `,"reference_image_urls":{"type":"array","maxItems":50,"items":{"type":"string"}},"reference_audio_urls":{"type":"array","maxItems":10,"items":{"type":"string"}}`
	}
	return fmt.Sprintf(`{
		"info":{"x-fal-metadata":{"category":"video-to-video"}},
		"paths":{
			"/%s":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}},
			"/%s/requests/{request_id}":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Output"}}}}}}}
		},
		"components":{"schemas":{
			"Input":{"type":"object","required":[%s],"properties":{%s}},
			"Output":{"type":"object","required":["video"],"properties":{"video":{"$ref":"#/components/schemas/VideoFile"}}},
			"VideoFile":{"type":"object","required":["url"],"properties":{"url":{"type":"string"}}}
		}}
	}`, name, name, required, properties)
}
