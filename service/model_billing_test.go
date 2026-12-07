package service

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestBillingRuleEmptyPreservesLegacyConfiguration(t *testing.T) {
	costs := []model.ModelCost{{Model: "legacy", Credits: 0, InputImageCredits: 3}, {Model: "legacy", Resolution: "720", Credits: 5}}
	if modelBillingRule(costs, "legacy") != "" || validateModelBillingRules(costs) != nil {
		t.Fatal("existing unselected pricing gained template validation")
	}
	data, err := json.Marshal(costs[0])
	if err != nil || strings.Contains(string(data), "billingRule") {
		t.Fatalf("empty rule changed the existing public JSON: %s %v", data, err)
	}
}

func TestExplicitBillingRulesValidateActiveRows(t *testing.T) {
	for _, rule := range []string{model.BillingRulePerRequest, model.BillingRulePerImage, model.BillingRulePerSecond, model.BillingRulePerSecondByResolution, model.BillingRulePerSecondPlusInputImage, model.BillingRuleFalActual} {
		t.Run(rule, func(t *testing.T) {
			price := model.ModelCost{Model: "future-video", Credits: 2, BillingRule: rule}
			if rule == model.BillingRulePerSecondByResolution {
				price.Resolution = "540p"
			}
			if rule == model.BillingRulePerSecondPlusInputImage {
				price.InputImageCredits = 3
			}
			if rule == model.BillingRuleFalActual {
				price.BillingMode, price.BillingMultiplier = model.BillingRuleFalActual, 1.5
			}
			if modelBillingRule([]model.ModelCost{price}, price.Model) != rule || validateModelBillingRules([]model.ModelCost{price}) != nil {
				t.Fatalf("valid explicit rule rejected: %#v", price)
			}
		})
	}
	for _, rule := range []string{model.BillingRulePerRequest, model.BillingRulePerSecond} {
		if err := validateModelBillingRules([]model.ModelCost{{Model: "future", Credits: 2, BillingRule: rule}, {Model: "future", Resolution: "540", Credits: 0, BillingRule: rule}}); err != nil {
			t.Fatalf("inactive old tiers should remain stored: %v", err)
		}
	}
	if err := validateModelBillingRules([]model.ModelCost{{Model: "future", Credits: 0, BillingRule: model.BillingRulePerSecondByResolution}, {Model: "future", Resolution: "540", Credits: 2, BillingRule: model.BillingRulePerSecondByResolution}}); err != nil {
		t.Fatalf("inactive default should remain stored: %v", err)
	}
	actual := []model.ModelCost{{Model: "future", Credits: 0, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 2}, {Model: "future", Resolution: "540", Credits: 2, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 2}}
	if err := validateModelBillingRules(actual); err != nil {
		t.Fatalf("generic actual unused default was treated as a chargeable row: %v", err)
	}
	if err := validateActualVideoModelCosts(actual); err != nil {
		t.Fatalf("generic actual tier-only price configuration failed old guard: %v", err)
	}
	for i := range actual {
		actual[i].Model = geminiActualVideoModel
	}
	if err := validateModelBillingRules(actual); err == nil {
		t.Fatal("reviewed Gemini default fallback was incorrectly made inactive")
	}
}

func TestExplicitBillingRulesRejectAmbiguousOrIncompatibleConfiguration(t *testing.T) {
	const name = "future-video"
	second := model.ModelCost{Model: name, Credits: 2, BillingRule: model.BillingRulePerSecond}
	actual := model.ModelCost{Model: name, Credits: 2, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 1.5}
	for _, tc := range []struct {
		name  string
		costs []model.ModelCost
	}{
		{"unknown rule", []model.ModelCost{{Model: name, Credits: 2, BillingRule: "guess"}}},
		{"mixed legacy", []model.ModelCost{second, {Model: name, Resolution: "540", Credits: 3}}},
		{"mixed rules", []model.ModelCost{second, {Model: name, Resolution: "540", Credits: 3, BillingRule: model.BillingRulePerImage}}},
		{"no fixed default", []model.ModelCost{{Model: name, Resolution: "540", Credits: 3, BillingRule: model.BillingRulePerSecond}}},
		{"no explicit tier", []model.ModelCost{{Model: name, Credits: 3, BillingRule: model.BillingRulePerSecondByResolution}}},
		{"missing image price", []model.ModelCost{{Model: name, Credits: 3, BillingRule: model.BillingRulePerSecondPlusInputImage}}},
		{"ignored image fee", []model.ModelCost{{Model: name, Credits: 3, InputImageCredits: 1, BillingRule: model.BillingRulePerSecond}}},
		{"stale actual mode", []model.ModelCost{{Model: name, Credits: 3, BillingMode: model.BillingRuleFalActual, BillingRule: model.BillingRulePerSecond}}},
		{"stale factor", []model.ModelCost{{Model: name, Credits: 3, BillingMultiplier: 1.5, BillingRule: model.BillingRulePerSecond}}},
		{"missing actual mode", []model.ModelCost{{Model: name, Credits: 3, BillingRule: model.BillingRuleFalActual, BillingMultiplier: 1.5}}},
		{"zero actual factor", []model.ModelCost{{Model: name, Credits: 3, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual}}},
		{"different actual factors", []model.ModelCost{actual, {Model: name, Resolution: "540", Credits: 3, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 2}}},
		{"duplicate tier aliases", []model.ModelCost{{Model: name, Resolution: "540", Credits: 2, BillingRule: model.BillingRulePerImage}, {Model: name, Resolution: "540P", Credits: 3, BillingRule: model.BillingRulePerImage}}},
		{"nonfinite price", []model.ModelCost{{Model: name, Credits: math.NaN(), BillingRule: model.BillingRulePerSecond}}},
		{"rounds to free", []model.ModelCost{{Model: name, Credits: .0001, BillingRule: model.BillingRulePerSecond}}},
		{"unmatchable actual endpoint", []model.ModelCost{{Model: name + "?duration=6", Credits: 3, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 1.5}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateModelBillingRules(tc.costs); err == nil {
				t.Fatalf("invalid explicit rule accepted: %#v", tc.costs)
			}
		})
	}
	if err := validateActualVideoModelCosts([]model.ModelCost{actual}); err != nil {
		t.Fatalf("generic actual did not opt in through its rule: %v", err)
	}
	actual.BillingRule = ""
	if err := validateActualVideoModelCosts([]model.ModelCost{actual}); err == nil {
		t.Fatal("generic actual was enabled without explicit selection")
	}
}
