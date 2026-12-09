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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
	"github.com/tigerowo/infinite-canvas/service"
)

func TestFalImageTemplatesSaveReloadAndGenerate(t *testing.T) {
	const isolated = "ISOLATED_FAL_IMAGE_TEMPLATES_TEST"
	if os.Getenv(isolated) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFalImageTemplatesSaveReloadAndGenerate$", "-test.v")
		child.Env = append(os.Environ(), isolated+"=1")
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("isolated Fal image templates test: %v\n%s", err, output)
		} else {
			t.Logf("%s", output)
		}
		return
	}
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: ":memory:", AILogDir: t.TempDir()}
	blockProtocolNetwork(t)
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	connection.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = connection.Close() })

	const prefix = "google/nano-banana-3/"
	const image = "data:image/png;base64,YQ=="
	const video = "data:video/mp4;base64,YQ=="
	const outputURL = "https://assets.invalid/result.png"
	const gallery = `"images":{"type":"array","items":{"$ref":"#/components/schemas/File"}}`
	type template struct {
		mode, category, fields, required, outputSchema, input, upstream, output string
	}
	fixtures := map[string]template{
		prefix + "edit": {
			mode: model.MediaContractModeImageEdit, category: "image-to-image",
			fields:   `"image_urls":{"type":"array","items":{"type":"string"}},"video_url":{"type":["string","null"]},"num_images":{"type":"integer"},"limit_generations":{"type":"boolean"}`,
			required: `["prompt"]`, outputSchema: gallery,
			input: `"prompt":"Edit","image":["` + image + `"]`, upstream: `{"prompt":"Edit","image_urls":["` + image + `"],"resolution":"2K","num_images":1,"limit_generations":true}`,
			output: `{"images":[{"url":"` + outputURL + `"}]}`,
		},
		prefix + "dense-perception": {
			mode: model.MediaContractModeDensePerception, category: "image-to-image",
			fields:   `"image_url":{"type":"string"},"task":{"type":"string","enum":["metric_depth","instance_segmentation","surface_normals"]}`,
			required: `["image_url","task"]`, outputSchema: `"image":{"$ref":"#/components/schemas/File"}`,
			input: `"image":"` + image + `"`, upstream: `{"image_url":"` + image + `","task":"metric_depth","resolution":"2K"}`,
			output: `{"image":{"url":"` + outputURL + `"}}`,
		},
		prefix + "video-to-image": {
			mode: model.MediaContractModeVideoToImage, category: "unknown",
			fields:   `"video_url":{"type":"string"},"num_images":{"type":"integer"},"limit_generations":{"type":"boolean"}`,
			required: `["prompt","video_url"]`, outputSchema: gallery,
			input: `"prompt":"Use the source video","video_url":"` + video + `"`, upstream: `{"prompt":"Use the source video","video_url":"` + video + `","resolution":"2K","num_images":1,"limit_generations":true}`,
			output: `{"images":[{"url":"` + outputURL + `"}]}`,
		},
	}
	safe := service.SafeProxyHTTPClient()
	previous := safe.Transport
	safe.Transport = protocolTransport(func(request *http.Request) (*http.Response, error) {
		name := request.URL.Query().Get("endpoint_id")
		fixture, ok := fixtures[name]
		if !ok || request.URL.Host != "fal.ai" {
			return nil, fmt.Errorf("unexpected schema request %s", request.URL)
		}
		outputField := "images"
		if fixture.mode == model.MediaContractModeDensePerception {
			outputField = "image"
		}
		document := fmt.Sprintf(`{
			"info":{"x-fal-metadata":{"category":%q}},
			"paths":{
				"/%s":{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}},
				"/%s/requests/{request_id}":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Output"}}}}}}}
			},
			"components":{"schemas":{
				"Input":{"type":"object","required":%s,"properties":{"prompt":{"type":"string"},"resolution":{"type":"string","enum":["1K","2K"],"default":"1K"},%s}},
				"Output":{"type":"object","required":[%q],"properties":{%s}},
				"File":{"type":"object","required":["url"],"properties":{"url":{"type":"string"}}}
			}}
		}`, fixture.category, name, name, fixture.required, fixture.fields, outputField, fixture.outputSchema)
		return templateTestResponse(document), nil
	})
	defer func() { safe.Transport = previous }()

	oldRates := []model.ModelCost{
		{Model: "legacy/fixed-image", Credits: 5, BillingRule: model.BillingRulePerImage},
		{Model: "legacy/video", Resolution: "720", Credits: 18, BillingRule: model.BillingRuleFalActual, BillingMode: "fal_actual", BillingMultiplier: 1.5},
	}
	if path := os.Getenv("FAL_IMAGE_TEST_EXISTING_PRICES"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		oldRates = nil
		if err := json.Unmarshal(data, &oldRates); err != nil {
			t.Fatal(err)
		}
		oldRates = slices.DeleteFunc(oldRates, func(rate model.ModelCost) bool {
			_, edited := fixtures[rate.Model]
			return edited
		})
	}
	if _, err := service.SaveSettings(model.Settings{Public: model.PublicSetting{ModelChannel: model.PublicModelChannelSetting{ModelCosts: oldRates}}}); err != nil {
		t.Fatal(err)
	}
	before, err := service.AdminSettings()
	if err != nil {
		t.Fatal(err)
	}
	channel := model.ModelChannel{ID: "fal-template-fixture", Name: "Fal", Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture", Enabled: true, Weight: 1, StrictContracts: true, ImageInputPolicies: map[string]model.ImageInputPolicy{}}
	for name, fixture := range fixtures {
		channel.Models = append(channel.Models, name)
		policy := model.ImageInputPolicy{Mode: fixture.mode, MaxInputImages: 1, Resolutions: []string{"1K", "2K"}, DefaultResolution: "2K"}
		switch fixture.mode {
		case model.MediaContractModeDensePerception:
			policy.Tasks, policy.DefaultTask = []string{"metric_depth", "surface_normals"}, "metric_depth"
		case model.MediaContractModeVideoToImage:
			policy.MaxInputImages, policy.MaxVideoBytes = 0, 15_000_000
		}
		channel.ImageInputPolicies[name] = policy
	}
	catalog := service.SyncMediaContracts(channel)
	channel.ModelCapabilities, channel.ModelMetadata = catalog.ModelCapabilities, catalog.ModelMetadata
	for _, name := range channel.Models {
		var metadata struct {
			Contract *model.MediaContract `json:"generation_contract"`
		}
		if err := json.Unmarshal(channel.ModelMetadata[name], &metadata); err != nil {
			t.Fatal(err)
		}
		contract := metadata.Contract
		if contract == nil || contract.Status != "ready" || contract.Mode != fixtures[name].mode || contract.Capability != "image" {
			t.Fatalf("%s schema did not sync: %+v", name, contract)
		}
	}
	settings := before
	settings.Private.Channels = []model.ModelChannel{channel}
	settings.Public.ModelChannel.ModelCosts = append([]model.ModelCost{}, before.Public.ModelChannel.ModelCosts...)
	for name := range fixtures {
		settings.Public.ModelChannel.ModelCosts = append(settings.Public.ModelChannel.ModelCosts, model.ModelCost{
			Model: name, Credits: 12, BillingRule: model.BillingRuleFalActualImage, BillingMode: "fal_actual", BillingMultiplier: 1.5,
		})
	}
	if _, err := service.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	refreshed, err := service.AdminSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(refreshed.Private.Channels[0].ImageInputPolicies, channel.ImageInputPolicies) {
		t.Fatal("settings refresh discarded saved policies")
	}
	publicSettings, err := service.PublicSettings()
	if err != nil {
		t.Fatal(err)
	}
	previousRates := before.Public.ModelChannel.ModelCosts
	readback := publicSettings.ModelChannel.ModelCosts
	if !reflect.DeepEqual(readback[:len(previousRates)], previousRates) {
		t.Fatal("a previous model's price or billing rule changed")
	}
	t.Logf("verified %d existing price rows", len(previousRates))
	for _, price := range readback[len(previousRates):] {
		if price.BillingRule != model.BillingRuleFalActualImage || price.BillingMode != "fal_actual" || price.BillingMultiplier != 1.5 || price.Credits != 12 {
			t.Fatalf("wrong saved precharge configuration: %+v", price)
		}
	}
	// The worker tests reconcile official events separately. Exercise the
	// generation response here with a fixed reserve so no provider account is needed.
	for i := len(previousRates); i < len(settings.Public.ModelChannel.ModelCosts); i++ {
		price := &settings.Public.ModelChannel.ModelCosts[i]
		price.BillingRule, price.BillingMode, price.BillingMultiplier = model.BillingRulePerImage, "", 0
	}
	if _, err := service.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}

	for name, fixture := range fixtures {
		t.Run(fixture.mode, func(t *testing.T) {
			user := model.User{ID: fixture.mode, Username: fixture.mode, Role: model.UserRoleAdmin, Status: model.UserStatusActive, Credits: 100}
			if err := db.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			calls := 0
			protocolMockHTTP(t, func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodPost || request.URL.Host != "queue.fal.run" || request.URL.Path != "/"+name {
					return nil, fmt.Errorf("unexpected inference request %s %s", request.Method, request.URL)
				}
				body, err := io.ReadAll(request.Body)
				if err != nil {
					return nil, err
				}
				assertProtocolBytes(t, body, []byte(fixture.upstream))
				return templateTestResponse(fixture.output), nil
			})
			request := httptest.NewRequest(http.MethodPost, "/images/edits", strings.NewReader(fmt.Sprintf(`{"model":%q,%s}`, name, fixture.input)))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Model-Channel-ID", channel.ID)
			request = request.WithContext(service.WithUser(request.Context(), model.PublicUser(user)))
			response := httptest.NewRecorder()
			proxyAIRequest(response, request, "/images/edits")
			if calls != 1 || response.Code != http.StatusOK || !strings.Contains(response.Body.String(), outputURL) {
				t.Fatalf("expected one image from %s, got %d calls and response %d %s", name, calls, response.Code, response.Body)
			}
		})
	}
}

func templateTestResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}
