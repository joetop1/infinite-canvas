package service

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/tigerowo/infinite-canvas/model"
)

func reviewedVideoBillingFixture(t *testing.T, name string) (model.ModelChannel, *mediaContractEntry) {
	t.Helper()
	channel := billingFixtureChannel()
	channel.StrictContracts = true
	document := `{"type":"object","required":["prompt","duration","resolution"],"properties":{"prompt":{"type":"string","minLength":1},"duration":{"type":"number","minimum":0.01,"maximum":30},"resolution":{"type":"string","enum":["360p","540p","720p","auto"]},"image_urls":{"type":"array","items":{"type":"string"}},"image_url":{"type":"string"},"end_image_url":{"type":"string"},"keyframes":{"type":"array","items":{"type":"object"}},"mask_url":{"type":"string"},"fps":{"type":"integer"}}}`
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("https://canvas.invalid/billing-test.json", strings.NewReader(document)); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("https://canvas.invalid/billing-test.json")
	if err != nil {
		t.Fatal(err)
	}
	entry := &mediaContractEntry{Schema: schema, Description: model.MediaContract{Status: "ready", Capability: "video", Bindings: map[string]model.MediaContractField{
		"prompt":      {Name: "prompt", Type: "string"},
		"duration":    {Name: "duration", Type: "number"},
		"resolution":  {Name: "resolution", Type: "string", Values: []any{"360p", "540p", "720p", "auto"}},
		"images":      {Name: "image_urls", Type: "array"},
		"first_frame": {Name: "image_url", Type: "string"},
		"last_frame":  {Name: "end_image_url", Type: "string"},
	}}, Expires: time.Now().Add(time.Hour)}
	key := mediaContractKey(channel, name)
	mediaContracts.Lock()
	previous, existed := mediaContracts.Entries[key]
	mediaContracts.Entries[key] = entry
	mediaContracts.Unlock()
	t.Cleanup(func() {
		mediaContracts.Lock()
		defer mediaContracts.Unlock()
		if existed {
			mediaContracts.Entries[key] = previous
		} else {
			delete(mediaContracts.Entries, key)
		}
	})
	return channel, entry
}

func TestExplicitVideoRulesUsePreparedValuesAndActivePrice(t *testing.T) {
	const name = "fal-ai/reviewed-video/text-to-video"
	channel, _ := reviewedVideoBillingFixture(t, name)
	body := []byte(`{"prompt":"scene","duration":5.5,"resolution":"540p"}`)
	for _, tc := range []struct {
		rule string
		want float64
	}{
		{model.BillingRulePerRequest, 7},
		{model.BillingRulePerSecond, 38.5},
		{model.BillingRulePerSecondByResolution, 11},
	} {
		costs := []model.ModelCost{{Model: name, Credits: 7, BillingRule: tc.rule}, {Model: name, Resolution: "540", Credits: 2, BillingRule: tc.rule}}
		quote, err := videoBillingQuote(costs, channel, name, "360", 1, body)
		if err != nil || quote.Credits != tc.want || quote.BillingRule != tc.rule || quote.BillingMode != "" {
			t.Fatalf("%s quote=%+v err=%v", tc.rule, quote, err)
		}
	}
	costs := []model.ModelCost{{Model: name, Credits: 99, BillingRule: model.BillingRulePerSecondByResolution}, {Model: name, Resolution: "360", Credits: 2, BillingRule: model.BillingRulePerSecondByResolution}}
	if _, err := videoBillingQuote(costs, channel, name, "360", 1, body); err == nil {
		t.Fatal("explicit tier billing fell back to default or raw request resolution")
	}
	if _, err := videoBillingQuote([]model.ModelCost{{Model: name, Credits: 2, BillingRule: model.BillingRulePerImage}}, channel, name, "", 1, body); err == nil {
		t.Fatal("per-image template used for a video request")
	}
}

func TestExplicitVideoCountRulesRequireReviewedActualPayload(t *testing.T) {
	const name = "fal-ai/reviewed-video/text-to-video"
	channel, entry := reviewedVideoBillingFixture(t, name)
	costs := []model.ModelCost{{Model: name, Credits: 2, BillingRule: model.BillingRulePerSecond}}
	for _, body := range []string{"", `{}`, `{"prompt":"scene","duration":0,"resolution":"540p"}`, `{"prompt":"scene","duration":-1,"resolution":"540p"}`, `{"prompt":"scene","duration":31,"resolution":"540p"}`, `{"prompt":"scene","duration":"5.5","resolution":"540p"}`} {
		if _, err := videoBillingQuote(costs, channel, name, "540", 6, []byte(body)); err == nil {
			t.Fatalf("invalid prepared seconds accepted: %s", body)
		} else if _, safe := err.(interface{ SafeMessage() string }); !safe {
			t.Fatalf("actionable billing error would be hidden by the handler: %v", err)
		}
	}
	valid := []byte(`{"prompt":"scene","duration":6,"resolution":"540p"}`)
	for _, invalid := range []model.ModelChannel{{Protocol: "fal", BaseURL: channel.BaseURL}, {Protocol: "openai", StrictContracts: true}, {Protocol: "fal", BaseURL: channel.BaseURL, StrictContracts: true, ParameterTranslation: "custom"}} {
		if _, err := videoBillingQuote(costs, invalid, name, "540", 6, valid); err == nil {
			t.Fatal("unreviewed or translated seconds allowed")
		}
	}
	entry.Description.Status = "unadapted"
	if _, err := videoBillingQuote(costs, channel, name, "540", 6, valid); err == nil {
		t.Fatal("unadapted cached schema allowed")
	}
	entry.Description.Status = "ready"
	entry.Description.Bindings["duration"] = model.MediaContractField{}
	if _, err := videoBillingQuote(costs, channel, name, "540", 6, valid); err == nil {
		t.Fatal("raw request seconds replaced a missing reviewed duration binding")
	}
}

func TestExplicitVideoPlusImageCountsPositionsAndBindingsOnce(t *testing.T) {
	const name = "fal-ai/reviewed-video/image-to-video"
	channel, entry := reviewedVideoBillingFixture(t, name)
	costs := []model.ModelCost{{Model: name, Resolution: "540p", Credits: 2, InputImageCredits: 3, BillingRule: model.BillingRulePerSecondPlusInputImage}}
	body := []byte(`{"prompt":"scene","duration":5.5,"resolution":"540p","image_urls":["same","same"],"image_url":"same","end_image_url":"same","fps":25}`)
	quote, err := videoBillingQuote(costs, channel, name, "360", 1, body)
	if err != nil || quote.Credits != 23 {
		t.Fatalf("input positions lost or raw request billed: %+v %v", quote, err)
	}
	entry.Description.Bindings["images"] = model.MediaContractField{Name: "image_url", Type: "string"}
	quote, err = videoBillingQuote(costs, channel, name, "360", 1, []byte(`{"prompt":"scene","duration":5.5,"resolution":"540p","image_url":"same","end_image_url":"same"}`))
	if err != nil || quote.Credits != 17 {
		t.Fatalf("same provider field was counted by two roles: %+v %v", quote, err)
	}
	for _, extra := range []string{`,"keyframes":[{"image_url":"hidden"}]`, `,"mask_url":"https://example.com/mask.png"`} {
		body := []byte(`{"prompt":"scene","duration":5.5,"resolution":"540p","image_url":"same"` + extra + `}`)
		if _, err := videoBillingQuote(costs, channel, name, "540", 5, body); err == nil {
			t.Fatal("unbound context bypassed image billing")
		}
	}
	delete(entry.Description.Bindings, "images")
	delete(entry.Description.Bindings, "first_frame")
	delete(entry.Description.Bindings, "last_frame")
	if _, err := videoBillingQuote(costs, channel, name, "540", 5, []byte(`{"prompt":"scene","duration":5,"resolution":"540p"}`)); err == nil {
		t.Fatal("image rule inferred a field without a reviewed binding")
	}
}

func TestExplicitGenericActualVideoRequiresOfficialReviewedIdentity(t *testing.T) {
	const name = "fal-ai/reviewed-video/text-to-video"
	channel, entry := reviewedVideoBillingFixture(t, name)
	costs := []model.ModelCost{{Model: name, Resolution: "540", Credits: 2, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 2}}
	costs = append(costs, model.ModelCost{Model: name, Credits: 0, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 2})
	body := []byte(`{"prompt":"scene","duration":5.5,"resolution":"540p"}`)
	quote, err := videoBillingQuote(costs, channel, name, "360", 1, body)
	if err != nil || quote.Credits != 11 || quote.BillingRule != model.BillingRuleFalActual || quote.BillingMode != model.BillingRuleFalActual || quote.BillingMultiplier != 2 || quote.BillingChannelFingerprint != FalBillingChannelFingerprint(channel, name) {
		t.Fatalf("generic actual snapshot=%+v err=%v", quote, err)
	}
	costs[1].Credits = 99
	if _, err := videoBillingQuote(costs, channel, name, "540", 6, bytes.Replace(body, []byte(`"540p"`), []byte(`"720p"`), 1)); err == nil {
		t.Fatal("generic actual unexpectedly used its inactive default for a missing tier")
	}
	costs[1].Credits = 0
	for _, invalid := range []model.ModelChannel{{Protocol: "fal", BaseURL: "https://gateway.example", StrictContracts: true}, {Protocol: "fal", BaseURL: channel.BaseURL}, {Protocol: "replicate", BaseURL: channel.BaseURL, StrictContracts: true}} {
		if _, err := videoBillingQuote(costs, invalid, name, "540", 6, body); err == nil {
			t.Fatal("unverifiable actual billing channel accepted")
		}
	}
	if _, err := videoBillingQuote(costs, channel, name, "540", 6, bytes.Replace(body, []byte(`"540p"`), []byte(`"auto"`), 1)); err == nil {
		t.Fatal("adaptive output cannot define an actual reserve tier")
	}
	entry.Description.Bindings["resolution"] = model.MediaContractField{}
	if _, err := videoBillingQuote(costs, channel, name, "540", 6, body); err == nil {
		t.Fatal("raw request resolution replaced a missing reviewed binding")
	}
	legacy := append([]model.ModelCost(nil), costs...)
	legacy[0].BillingRule = ""
	if _, err := videoBillingQuote(legacy, channel, name, "540", 6, body); err == nil {
		t.Fatal("generic actual billing inferred from legacy mode")
	}
}

func TestExplicitActualGeminiKeepsReviewedSourceDurationReserve(t *testing.T) {
	const name = "google/gemini-omni-flash/v1.2/upscale"
	costs := []model.ModelCost{{Model: name, Resolution: "1080", Credits: 12.29, BillingRule: model.BillingRuleFalActual, BillingMode: model.BillingRuleFalActual, BillingMultiplier: 1.5}}
	quote, err := videoBillingQuote(costs, billingFixtureChannel(), name, "720", 1, []byte(`{"resolution":"1080p","video_url":"source"}`))
	if err != nil || quote.Credits != 184.35 || quote.BillingRule != model.BillingRuleFalActual {
		t.Fatalf("explicit selection changed existing Gemini reserve: %+v %v", quote, err)
	}
	data, _ := json.Marshal(costs)
	if !strings.Contains(string(data), `"billingRule":"fal_actual"`) {
		t.Fatal("explicit opt-in was not serialized")
	}
}
