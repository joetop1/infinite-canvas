package service

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

func TestFalImageQuoteUsesPreparedTierAndDefaultMultiplier(t *testing.T) {
	category := "image-to-image"
	const photo = "https://example.invalid/photo.png"
	data := imageInputSchemaFixture(testImageEdit, category, `["prompt"]`,
		`"image_urls":{"type":"array","items":{"type":"string"}},"video_url":{"type":["null","string"]},"pdf_url":{"type":["null","string"]},"num_images":{"type":"integer","minimum":1,"maximum":4,"default":1},"limit_generations":{"type":"boolean","default":true}`,
		imageInputArrayResult)
	channel := imageInputFixture(t, testImageEdit, data, model.ImageInputPolicy{
		Mode: model.MediaContractModeImageEdit, MaxInputImages: 2, Resolutions: []string{"1K", "2K", "4K", "8K"}, DefaultResolution: "1K",
	})
	costs := []model.ModelCost{
		{Model: testImageEdit, BillingRule: model.BillingRuleFalActualImage, BillingMode: model.BillingRuleFalActual, Credits: 10},
		{Model: testImageEdit, BillingRule: model.BillingRuleFalActualImage, BillingMode: model.BillingRuleFalActual, Resolution: "2k", Credits: 25, BillingMultiplier: 1.5},
	}
	billing := RequestBilling{name: testImageEdit, costs: costs, Rule: model.BillingRuleFalActualImage}
	for _, tc := range []struct {
		selected, prepared string
		want               float64
	}{
		{"2k", "2K", 25},
		{"4K", "4K", 10},
		{"", "1K", 10},
	} {
		payload, err := PrepareMediaContractInput(channel, testImageEdit, "/images/edits",
			map[string]any{"prompt": "Edit", "image": []any{photo}, "resolution_name": tc.selected, "n": 4}, nil)
		if err != nil || payload["resolution"] != tc.prepared || contractText(payload["num_images"]) != "1" {
			t.Fatalf("prepared %q: %#v, %v", tc.selected, payload, err)
		}
		quote, err := billing.falImageBillingQuote(channel, payload)
		if err != nil || quote.Reserve != tc.want || quote.Multiplier != 1.5 || quote.fingerprint != FalBillingChannelFingerprint(channel, testImageEdit) {
			t.Fatalf("prepared %q: quote %+v, %v", tc.selected, quote, err)
		}
	}
	costs[1].BillingMultiplier = 2
	if err := billing.Validate(); err == nil {
		t.Fatal("mixed rates' multiplier accepted")
	}
	costs[0].BillingMultiplier, costs[1].BillingMultiplier = 1001, 1001
	if err := billing.Validate(); err == nil {
		t.Fatal("multiplier above supported cap accepted")
	}
	costs[0].BillingMultiplier, costs[1].BillingMultiplier = 0, 0
	channel.BaseURL = "https://unofficial.example.invalid"
	if _, err := billing.falImageBillingQuote(channel, map[string]any{}); err == nil {
		t.Fatal("unofficial Fal tenant allowed")
	}
}

func TestFalImageBillingRejectsKnownNonImageChannelModelsAndVideoFallback(t *testing.T) {
	name := geminiActualVideoModel
	costs := []model.ModelCost{{Model: name, Credits: 4, BillingRule: model.BillingRuleFalActualImage, BillingMode: model.BillingRuleFalActual}}
	channel := billingFixtureChannel()
	channel.Enabled, channel.StrictContracts, channel.Models = true, true, []string{name}
	channel.ModelCapabilities = map[string]string{name: "video"}
	if err := validateFalActualImageChannels(costs, []model.ModelChannel{channel}); err == nil {
		t.Fatal("a known video endpoint accepted image billing configuration")
	}
	if configuredActualVideoBilling(costs, name) {
		t.Fatal("legacy Gemini video classification interpreted the explicit image rule")
	}
	if _, err := videoBillingQuote(costs, channel, name, "720p", 6, nil); err == nil {
		t.Fatal("image billing permitted a video request")
	}
}

func TestFalImageBillingWorker(t *testing.T) {
	// repository.DB is process-wide. Use a child test process so this fixture
	// remains isolated even when the other service tests also open that DB.
	const fixtureEnv = "CANVAS_TEST_FAL_IMAGE_BILLING_DB"
	dsn := os.Getenv(fixtureEnv)
	if dsn == "" {
		path := filepath.Join(t.TempDir(), "fal-image-billing.db")
		child := exec.Command(os.Args[0], "-test.run=^TestFalImageBillingWorker$", "-test.v")
		child.Env = append(os.Environ(), fixtureEnv+"="+path)
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("isolated Fal image billing test: %v\n%s", err, output)
		}
		return
	}
	config.Cfg.StorageDriver, config.Cfg.DatabaseDSN = "sqlite", dsn+"?_pragma=busy_timeout(5000)"
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	channel := billingFixtureChannel()
	channel.StrictContracts = true
	channels := []model.ModelChannel{channel}
	var feed, wantEndpoint, wantRequest string
	installBillingClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.fal.ai" || req.URL.Query().Get("request_id") != wantRequest ||
			req.URL.Query().Get("endpoint_id") != wantEndpoint || req.URL.Query().Get("source") != "billed" ||
			req.Header.Get("Authorization") != FalAuthorizationHeader(channel.APIKey) {
			t.Errorf("billing request was not correlated to the saved request: %s", req.URL)
		}
		return billingResponse(200, feed), nil
	})
	makeBill := func(endpoint, id, cost string) string {
		return fmt.Sprintf(`{"billing_events":[{"request_id":%q,"endpoint_id":%q,"currency":"USD","cost_total":%s}],"has_more":false,"next_cursor":null}`, id, endpoint, cost)
	}
	dueJob := func(id string) model.FalImageBillingJob {
		t.Helper()
		var job model.FalImageBillingJob
		if err := db.First(&job, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		return job
	}
	assertBalance := func(userID string, want float64, logCount int64) {
		t.Helper()
		var user model.User
		var logs int64
		if err := db.First(&user, "id = ?", userID).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&model.CreditLog{}).Where("user_id = ?", userID).Count(&logs).Error; err != nil {
			t.Fatal(err)
		}
		if user.Credits != want || logs != logCount {
			t.Fatalf("balance/logs: got %.2f/%d, want %.2f/%d", user.Credits, logs, want, logCount)
		}
	}
	reserve := func(name, userID, taskID string, balance float64) (string, FalImageBillingQuote) {
		t.Helper()
		if err := db.Create(&model.User{ID: userID, Username: userID, Credits: balance, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
		quote := FalImageBillingQuote{Reserve: 30, Multiplier: 1.5, fingerprint: FalBillingChannelFingerprint(channel, name)}
		jobID, err := ReserveFalImageBilling(quote, userID, taskID, channel, name)
		if err != nil {
			t.Fatal(err)
		}
		return jobID, quote
	}
	attach := func(name, id string) {
		t.Helper()
		wantEndpoint, wantRequest = name, uuid.NewString()
		if name == testImageEdit {
			wantRequest = "opaque-Image.Run_123"
		}
		if err := RecordFalImageBillingRequest(id, wantRequest); err != nil {
			t.Fatal(err)
		}
	}
	run := func(id string, age time.Duration) model.FalImageBillingJob {
		t.Helper()
		job := dueJob(id)
		created, err := time.Parse(time.RFC3339Nano, job.CreatedAt)
		if err != nil {
			t.Fatal(err)
		}
		settleFalImageBillingJob(context.Background(), channels, job, created.Add(age))
		return dueJob(id)
	}

	t.Run("dense perception correlates and refunds once", func(t *testing.T) {
		jobID, quote := reserve(testDense, "dense-user", "canvas-dense", 100)
		if _, err := ReserveFalImageBilling(quote, "dense-user", "canvas-dense", channel, testDense); err == nil {
			t.Fatal("duplicate Canvas reserve accepted")
		}
		assertBalance("dense-user", 70, 1)
		attach(testDense, jobID)
		const mismatch = "fake/other/model"
		feed = makeBill(mismatch, wantRequest, "0.10")
		if job := run(jobID, time.Minute); job.Status != model.FalImageBillingPending || job.Error == "" {
			t.Fatalf("mismatched bill accepted: %+v", job)
		}
		assertBalance("dense-user", 70, 1)
		feed = makeBill(testDense, wantRequest, "0.10")
		if job := run(jobID, 2*time.Minute); job.Status != model.FalImageBillingSettled || job.FinalCredits != 15 || job.RelatedID != "canvas-dense" {
			t.Fatalf("refund settlement wrong: %+v", job)
		}
		run(jobID, 3*time.Minute)
		assertBalance("dense-user", 85, 2)
	})
	t.Run("edit releases an absent bill once then reconciles a late bill", func(t *testing.T) {
		jobID, _ := reserve(testImageEdit, "edit-user", "", 100)
		attach(testImageEdit, jobID)
		feed = `{"billing_events":[],"has_more":false,"next_cursor":null}`
		if job := run(jobID, falImageBillingHold+time.Minute); job.Status != model.FalImageBillingPending || job.ReleasedAt == "" {
			t.Fatalf("missing bill did not release reserve: %+v", job)
		}
		run(jobID, falImageBillingHold+time.Hour)
		assertBalance("edit-user", 100, 2)
		feed = makeBill(testImageEdit, wantRequest, "0.12")
		if job := run(jobID, falImageBillingHold+7*time.Hour); job.Status != model.FalImageBillingSettled || job.FinalCredits != 18 {
			t.Fatalf("late bill incorrectly settled: %+v", job)
		}
		run(jobID, falImageBillingHold+8*time.Hour)
		assertBalance("edit-user", 82, 3)
	})
	t.Run("video to image retries the saved supplement after recharge", func(t *testing.T) {
		jobID, quote := reserve(testVideo, "video-image-user", "", 35)
		attach(testVideo, jobID)
		feed = makeBill(testVideo, wantRequest, "0.50")
		if job := run(jobID, time.Minute); job.Status != model.FalImageBillingPaymentDue || job.AmountDue != 45 || job.FinalCredits != 75 {
			t.Fatalf("pending supplement not recorded: %+v", job)
		}
		assertBalance("video-image-user", 5, 1)
		if err := db.Model(&model.User{}).Where("id = ?", "video-image-user").Update("credits", 60).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := ReserveFalImageBilling(quote, "video-image-user", "", channel, testVideo); err == nil {
			t.Fatal("allowed another actual image run while a prior bill was due")
		}
		feed = makeBill(testVideo, wantRequest, "0.03")
		if job := run(jobID, 2*time.Minute); job.Status != model.FalImageBillingSettled || job.FinalCredits != 75 {
			t.Fatalf("supplement did not use saved bill: %+v", job)
		}
		assertBalance("video-image-user", 15, 2)
	})
	t.Run("no request identifier and rejected submissions release once", func(t *testing.T) {
		jobID, _ := reserve(testImageEdit, "missing-user", "", 100)
		if err := RecordFalImageBillingRequest(jobID, "invalid request"); err == nil {
			t.Fatal("non-Fal request ID was accepted")
		}
		// The official ID from a different job must never be attached here.
		if err := RecordFalImageBillingRequest(jobID, wantRequest); err == nil {
			t.Fatal("duplicate official request ID was accepted")
		}
		if job := run(jobID, falImageBillingHold+time.Minute); job.Status != model.FalImageBillingVoid {
			t.Fatalf("uncorrelatable charge not voided: %+v", job)
		}
		if err := VoidUnsubmittedFalImageBilling(jobID); err != nil {
			t.Fatal(err)
		}
		assertBalance("missing-user", 100, 2)
		jobID, _ = reserve(testDense, "rejected-user", "", 100)
		for range 2 {
			if err := VoidUnsubmittedFalImageBilling(jobID); err != nil {
				t.Fatal(err)
			}
		}
		assertBalance("rejected-user", 100, 2)
	})
}
