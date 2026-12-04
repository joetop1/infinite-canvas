package service

import (
	"encoding/json"
	"github.com/tigerowo/infinite-canvas/model"
	"strings"
	"testing"
)

func TestRechargeAmountsAndConfiguration(t *testing.T) {
	for _, item := range []struct {
		raw   string
		want  int64
		valid bool
	}{{"0.01", 1, true}, {"19.90", 1990, true}, {"100", 10000, true}, {"0.001", 0, false}, {"bad", 0, false}, {"9223372036854775807", 0, false}} {
		got, err := paymentMinor(json.Number(item.raw))
		if (err == nil) != item.valid || item.valid && got != item.want {
			t.Fatalf("amount %s = %d, %v", item.raw, got, err)
		}
	}
	base := model.Settings{}
	base.Public.Auth.Casdoor.Enabled = true
	base.Private.Auth.Casdoor = model.PrivateCasdoorAuthSetting{Issuer: "https://sso.invalid", ClientID: "id", ClientSecret: "secret", RedirectURI: "https://canvas.invalid/api/auth/casdoor/callback"}
	base.Private.Recharge = model.CasdoorRechargeSetting{Enabled: true, Organization: "org", APIKey: "read", APISecret: "private", WebhookSecret: strings.Repeat("x", 32), Packages: []model.RechargePackage{{Product: "credits-100", Name: "100 points", Currency: "CNY", PriceMinor: 1000, Credits: 100, Enabled: true}}}
	if err := prepareRechargeSetting(&base, model.Settings{}); err != nil {
		t.Fatal(err)
	}
	if base.Private.Recharge.Packages[0].Since == "" {
		t.Fatal("missing activation cutoff")
	}
	copySettings := func() model.Settings {
		next := base
		next.Private.Recharge.Packages = append([]model.RechargePackage{}, base.Private.Recharge.Packages...)
		return next
	}
	changed := copySettings()
	changed.Private.Recharge.Packages[0].Credits = 1000
	if err := prepareRechargeSetting(&changed, base); err == nil {
		t.Fatal("changed existing SKU credits")
	}
	removed := copySettings()
	removed.Private.Recharge.Packages = nil
	if err := prepareRechargeSetting(&removed, base); err == nil {
		t.Fatal("deleted historical SKU mapping")
	}
	kept := copySettings()
	kept.Private.Recharge.APISecret = ""
	kept.Private.Recharge.WebhookSecret = ""
	kept.Private.Recharge.Packages[0].Since = "forged"
	if err := prepareRechargeSetting(&kept, base); err != nil {
		t.Fatal(err)
	}
	if kept.Private.Recharge.APISecret != "private" || kept.Private.Recharge.Packages[0].Since != base.Private.Recharge.Packages[0].Since {
		t.Fatal("lost secret or trusted client cutoff")
	}
	hidden := hidePrivateAPIKeys(base)
	if hidden.Private.Recharge.APISecret != "" || hidden.Private.Recharge.WebhookSecret != "" {
		t.Fatal("secret leaked to admin response")
	}
}
