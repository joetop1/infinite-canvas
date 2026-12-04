package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

func TestRechargeSyncStripeAndIdempotency(t *testing.T) {
	oldConfig := config.Cfg
	config.Cfg.StorageDriver = "sqlite"
	config.Cfg.DatabaseDSN = filepath.Join(t.TempDir(), "recharge-sync.db")
	t.Cleanup(func() { config.Cfg = oldConfig })
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	created := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	payment := rechargePayment{Owner: "org", Name: "payment-1", User: "buyer", State: "Created", Type: "Stripe", Products: []string{"credits-100"}, Currency: "USD", Price: "1", CreatedTime: created}
	notifications := 0
	paid := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, secret, _ := r.BasicAuth()
		if key != "query" || secret != "secret" {
			t.Error("missing server credentials")
			w.WriteHeader(401)
			return
		}
		var data any
		switch r.URL.Path {
		case "/api/get-payments":
			if r.URL.Query().Get("owner") != "org" || r.URL.Query().Get("pageSize") != "50" {
				t.Error("unscoped payment query")
			}
			data = []rechargePayment{payment}
		case "/api/get-payment":
			data = payment
		case "/api/get-user":
			data = map[string]string{"owner": "org", "name": "buyer", "id": "subject-1"}
		case "/api/notify-payment/org/payment-1":
			if r.Method != http.MethodPost {
				t.Error("sync must POST")
			}
			notifications++
			if paid {
				payment.State = "Paid"
			}
			data = payment
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "data": data})
	}))
	defer server.Close()
	identity := rechargeIdentity(server.URL, "subject-1")
	user := model.User{ID: "casdoor-" + identity, Username: "buyer", CasdoorID: identity, Status: model.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	settings := model.Settings{}
	settings.Private.Auth.Casdoor.Issuer = server.URL
	settings.Private.Recharge = model.CasdoorRechargeSetting{Enabled: true, Organization: "org", APIKey: "query", APISecret: "secret", WebhookSecret: strings.Repeat("x", 32), Packages: []model.RechargePackage{{Product: "credits-100", Name: "100 points", Currency: "USD", PriceMinor: 100, Credits: 100, Since: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)}}}
	if _, err := repository.SaveSettings(settings, created); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Never synchronize another user's payment, a wrong amount, or a Dummy payment.
	if _, err := SettleCasdoorPayment(ctx, "org/payment-1", "someone-else"); err == nil {
		t.Fatal("accepted another user's payment")
	}
	payment.Price = "2"
	if _, err := SettleCasdoorPayment(ctx, "org/payment-1", user.ID); err == nil {
		t.Fatal("accepted wrong amount")
	}
	payment.Price, payment.Type = "1", "Dummy"
	if _, err := SettleCasdoorPayment(ctx, "org/payment-1", user.ID); err == nil {
		t.Fatal("accepted Dummy")
	}
	if notifications != 0 {
		t.Fatal("synchronized an ineligible payment")
	}
	payment.Type = "Stripe"
	// A still-unpaid Stripe checkout must not credit anything.
	if _, err := SettleCasdoorPayment(ctx, "org/payment-1", user.ID); err == nil {
		t.Fatal("credited an unpaid checkout")
	}
	var stored model.User
	db.First(&stored, "id = ?", user.ID)
	if stored.Credits != 0 {
		t.Fatal("unpaid balance changed")
	}
	// Background reconciliation works without a browser return or webhook.
	paid = true
	if err := syncCasdoorRecharges(ctx); err != nil {
		t.Fatal(err)
	}
	if err := syncCasdoorRecharges(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := SettleCasdoorPayment(ctx, "org/payment-1", user.ID); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"action":"notify-payment","requestUri":"/api/notify-payment/org/payment-1"}`)
	if err := CasdoorRechargeWebhook(ctx, settings.Private.Recharge.WebhookSecret, body); err != nil {
		t.Fatal(err)
	}
	db.First(&stored, "id = ?", user.ID)
	var receipts, logs int64
	db.Model(&model.RechargeReceipt{}).Count(&receipts)
	db.Model(&model.CreditLog{}).Count(&logs)
	if stored.Credits != 100 || receipts != 1 || logs != 1 || notifications != 2 {
		t.Fatalf("balance=%v receipts=%d logs=%d syncs=%d", stored.Credits, receipts, logs, notifications)
	}
}
