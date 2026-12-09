package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
	"github.com/tigerowo/infinite-canvas/service"
)

func TestSeedreamImagePricingThroughFalProxy(t *testing.T) {
	const isolated = "SEEDREAM_IMAGE_PRICING_TEST"
	if os.Getenv(isolated) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSeedreamImagePricingThroughFalProxy$", "-test.v")
		cmd.Env = append(os.Environ(), isolated+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated image pricing test: %v\n%s", err, output)
		}
		return
	}
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: ":memory:", AILogDir: t.TempDir()}
	blockProtocolNetwork(t)
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	defer conn.Close()

	const prefix = "bytedance/seedream/v5.5/"
	const textModel, editModel, layerModel = prefix + "text-to-image", prefix + "edit", prefix + "layerize"
	const pixelFields = `"image_size":{"type":"object","required":["width","height"],"properties":{"width":{"type":"integer"},"height":{"type":"integer"}}},"num_images":{"type":"integer","default":1}`
	fixtureFields := map[string]string{
		textModel:  pixelFields,
		editModel:  pixelFields + `,"image_urls":{"type":"array","items":{"type":"string"}}`,
		layerModel: `"image_size":{"type":"string","enum":["auto","auto_2K"],"default":"auto"},"max_images":{"type":"integer","default":30},"image_url":{"type":"string"}`,
	}
	safeHTTP := service.SafeProxyHTTPClient()
	originalTransport := safeHTTP.Transport
	safeHTTP.Transport = protocolTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "fal.ai" || request.URL.Path != "/api/openapi/queue/openapi.json" {
			return nil, fmt.Errorf("unexpected schema request %s", request.URL)
		}
		name := request.URL.Query().Get("endpoint_id")
		fields, ok := fixtureFields[name]
		if !ok {
			return nil, fmt.Errorf("unexpected endpoint schema %s", name)
		}
		document := fmt.Sprintf(`{"info":{"x-fal-metadata":{"category":"image-to-image"}},"paths":{"/%s":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}}},"components":{"schemas":{"Input":{"type":"object","properties":{"prompt":{"type":"string"},%s}}}}}`, name, fields)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(document))}, nil
	})
	defer func() { safeHTTP.Transport = originalTransport }()

	channel := model.ModelChannel{ID: "seedream-fixture", Name: "Fal Fixture", Protocol: "fal", BaseURL: "https://fal-fixture.invalid", APIKey: "fixture", Models: []string{textModel, editModel, layerModel}, Enabled: true, Weight: 1, StrictContracts: true}
	catalog := service.SyncMediaContracts(channel)
	channel.ModelCapabilities, channel.ModelMetadata = catalog.ModelCapabilities, catalog.ModelMetadata
	tiers := []model.ImagePricingTier{{MaxPixels: 2_601_123, Credits: 4.5}, {MaxPixels: 4_624_220, Credits: 7.875}, {MaxPixels: 8_294_400, Credits: 17.775}}
	layerPolicy := &model.ImagePricingPolicy{Tiers: []model.ImagePricingTier{{MaxPixels: 2_610_000, Credits: 4.5}, {MaxPixels: 8_294_400, Credits: 6.075, Sizes: []string{"auto_2K"}}}, InputImageCredits: 1.8, DefaultSize: "auto_2K", MaxOutputImages: 5}
	costs := []model.ModelCost{
		{Model: textModel, BillingRule: model.BillingRuleImagePixels, ImagePricing: &model.ImagePricingPolicy{Tiers: tiers}},
		{Model: editModel, BillingRule: model.BillingRuleImagePixelsWithReferences, ImagePricing: &model.ImagePricingPolicy{Tiers: tiers, InputImageCredits: 1.8}},
		{Model: layerModel, BillingRule: model.BillingRuleImageResultCount, ImagePricing: layerPolicy},
	}
	settings := model.Settings{
		Public:  model.PublicSetting{ModelChannel: model.PublicModelChannelSetting{ModelCosts: costs, AvailableModels: channel.Models}},
		Private: model.PrivateSetting{Channels: []model.ModelChannel{channel}},
	}
	if _, err := service.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}

	const layerOutput = `{"images":[{"url":"https://assets.invalid/base.png"},{"url":"https://assets.invalid/layer1.png"},{"url":"https://assets.invalid/layer2.png"}],"layers":[{"image":{"url":"https://assets.invalid/base.png"}},{"image":{"url":"https://assets.invalid/layer1.png"}},{"image":{"url":"https://assets.invalid/layer2.png"}}]}`
	for _, tc := range []struct {
		name, model, endpoint, input, output, providerSize string
		wantReserve, wantRefund                            float64
		outputCount                                        int
		queued                                             bool
	}{
		{"text pixels", textModel, "/images/generations", `"size":"3840x2160","n":2`, `{"images":[{"url":"https://assets.invalid/1.png"},{"url":"https://assets.invalid/2.png"}]}`, `"image_size":{"height":2160,"width":3840}`, 35.55, 0, 2, false},
		{"edit reference fees", editModel, "/images/edits", `"size":"2048x2048","n":2,"image":["data:image/png;base64,YQ==","data:image/png;base64,Yg=="]`, `{"images":[{"url":"https://assets.invalid/1.png"}]}`, `"image_size":{"height":2048,"width":2048}`, 22.95, 11.47, 1, false},
		{"layer actual count", layerModel, "/images/edits", `"size":"auto","image":"data:image/png;base64,YQ=="`, layerOutput, `"image_size":"auto_2K","image_url":"data:image/png;base64,YQ==","max_images":5`, 32.18, 12.15, 3, true},
		{"layer invalid result refund", layerModel, "/images/edits", `"size":"auto","image":"data:image/png;base64,YQ=="`, `{"images":[{"url":"https://assets.invalid/base.png"},{"url":""}]}`, `"image_size":"auto_2K","image_url":"data:image/png;base64,YQ==","max_images":5`, 32.18, 32.18, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := model.User{ID: tc.name, Username: tc.name, Role: model.UserRoleAdmin, Status: model.UserStatusActive, Credits: 100}
			if err := db.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			calls := 0
			protocolMockHTTP(t, func(request *http.Request) (*http.Response, error) {
				calls++
				result := tc.output
				switch request.URL.Path {
				case "/" + tc.model:
					body, err := io.ReadAll(request.Body)
					if err != nil || request.Method != http.MethodPost || !strings.Contains(string(body), tc.providerSize) {
						t.Errorf("unexpected provider request %s %s: %s (%v)", request.Method, request.URL, body, err)
					}
					if tc.queued {
						result = `{"request_id":"layer-fixture","status_url":"https://fal-fixture.invalid/layer-fixture/status","response_url":"https://fal-fixture.invalid/layer-fixture"}`
					}
				case "/layer-fixture/status":
					result = `{"status":"COMPLETED"}`
				case "/layer-fixture":
				default:
					return nil, fmt.Errorf("unexpected provider endpoint %s", request.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
			})
			request := httptest.NewRequest(http.MethodPost, tc.endpoint, strings.NewReader(fmt.Sprintf(`{"model":"%s","prompt":"fixture",%s}`, tc.model, tc.input)))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Model-Channel-ID", channel.ID)
			request = request.WithContext(service.WithUser(request.Context(), model.PublicUser(user)))
			recorder := httptest.NewRecorder()
			proxyAIRequest(recorder, request, tc.endpoint)
			wantCalls := 1
			if tc.queued {
				wantCalls = 3
			}
			if calls != wantCalls {
				t.Fatalf("provider calls = %d, want %d. response: %s", calls, wantCalls, recorder.Body.String())
			}
			var reply struct{ Data []struct{ URL string } }
			if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil || len(reply.Data) != tc.outputCount ||
				(tc.outputCount > 0) != (recorder.Code == http.StatusOK && recorder.Header().Get(canvasAllImageResultsHeader) == "true") {
				t.Fatalf("unexpected gallery response: %v %s (%v)", recorder.Code, recorder.Body.String(), err)
			}
			var logs []model.CreditLog
			if err := db.Where("user_id = ?", user.ID).Order("amount").Find(&logs).Error; err != nil {
				t.Fatal(err)
			}
			want := []float64{-tc.wantReserve}
			if tc.wantRefund > 0 {
				want = append(want, tc.wantRefund)
			}
			amounts := make([]float64, 0, len(logs))
			for _, item := range logs {
				amounts = append(amounts, item.Amount)
			}
			if !reflect.DeepEqual(amounts, want) {
				t.Fatalf("ledger entries = %v, want %v", amounts, want)
			}
		})
	}
}

func TestFalImageSettlementFailureWithholdsGallery(t *testing.T) {
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://fal-fixture.invalid"}
	response := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"images":[{"url":"https://assets.invalid/base.png"}]}`))}
	recorder := httptest.NewRecorder()
	failures := 0
	copyFalImageResponse(recorder, response, nil, channel, aiLogContext{
		Endpoint: "/images/edits",
		settleImageCount: func(outputCount int) (float64, error) {
			if outputCount != 1 {
				t.Fatalf("count = %d, want one", outputCount)
			}
			return 0, fmt.Errorf("图片费用结算失败")
		},
	}, func() { failures++ })
	if recorder.Code != http.StatusBadGateway || failures != 1 || strings.Contains(recorder.Body.String(), "base.png") {
		t.Fatalf("settlement failed but returned gallery: code=%v failures=%v response=%s", recorder.Code, failures, recorder.Body.String())
	}
}
