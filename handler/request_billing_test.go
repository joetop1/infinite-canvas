package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
	"github.com/tigerowo/infinite-canvas/service"
)

func TestImageBillingRulesSaveAndCharge(t *testing.T) {
	const isolated = "IMAGE_BILLING_RULES_TEST"
	if os.Getenv(isolated) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestImageBillingRulesSaveAndCharge$")
		cmd.Env = append(os.Environ(), isolated+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated billing test: %v\n%s", err, output)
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
	defer connection.Close()

	user := model.User{ID: "image-billing-user", Username: "image-billing-user", Role: model.UserRoleAdmin, Status: model.UserStatusActive, Credits: 100}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	const once, perImage, legacy = "fixture-image-once", "fixture-image-count", "fixture-image-legacy"
	costs := []model.ModelCost{
		{Model: once, Credits: 4, BillingRule: model.BillingRulePerRequest},
		{Model: perImage, Credits: 2, BillingRule: model.BillingRulePerImage},
		{Model: perImage, Resolution: "2k", Credits: 3, BillingRule: model.BillingRulePerImage},
		{Model: legacy, Credits: 5},
	}
	models := []string{once, perImage, legacy}
	channel := model.ModelChannel{ID: "test-images", Name: "Test images", Protocol: "openai", BaseURL: "https://image-provider.invalid/v1", APIKey: "fixture", Models: models, Enabled: true, Weight: 1}
	settings := model.Settings{
		Public:  model.PublicSetting{ModelChannel: model.PublicModelChannelSetting{ModelCosts: costs, AvailableModels: models}},
		Private: model.PrivateSetting{Channels: []model.ModelChannel{channel}},
	}
	if _, err := service.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	saved, err := service.AdminSettings()
	if err != nil {
		t.Fatal(err)
	}
	for i, price := range costs {
		if i >= len(saved.Public.ModelChannel.ModelCosts) || saved.Public.ModelChannel.ModelCosts[i] != price {
			t.Fatalf("price row %d changed during save: %+v", i, saved.Public.ModelChannel.ModelCosts)
		}
	}

	for _, fixture := range []struct {
		name, payload string
		credits       float64
	}{
		{once, `"n":3`, 4},
		{perImage, `"n":3,"resolution":"2K","input":{"n":1}`, 9},
		{legacy, `"n":3`, 15},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			calls := 0
			protocolMockHTTP(t, func(request *http.Request) (*http.Response, error) {
				calls++
				if request.URL.Path != "/v1/images/generations" {
					t.Fatalf("unexpected upstream request: %s", request.URL.Path)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"data":[{"url":"https://images.invalid/out.png"}]}`))}, nil
			})
			request := httptest.NewRequest("POST", "/images/generations", strings.NewReader(`{"model":"`+fixture.name+`",`+fixture.payload+`}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Model-Channel-ID", channel.ID)
			request = request.WithContext(service.WithUser(request.Context(), model.PublicUser(user)))
			response := httptest.NewRecorder()
			proxyAIRequest(response, request, "/images/generations")
			if calls != 1 || !strings.Contains(response.Body.String(), "out.png") {
				t.Fatalf("upstream calls = %v, response = %s", calls, response.Body.String())
			}
			var log model.CreditLog
			if err := db.Where("user_id = ? AND remark = ?", user.ID, "调用模型 "+fixture.name).First(&log).Error; err != nil || log.Amount != -fixture.credits {
				t.Fatalf("expected %g points, log = %+v, error = %v", fixture.credits, log, err)
			}
		})
	}
}
