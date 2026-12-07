package service

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

func cacheOfficialPriceContract(t *testing.T, channel model.ModelChannel, name string, contract model.MediaContract, expires time.Time) {
	t.Helper()
	key := mediaContractKey(channel, name)
	mediaContracts.Lock()
	previous, existed := mediaContracts.Entries[key]
	mediaContracts.Entries[key] = &mediaContractEntry{Description: contract, Expires: expires}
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
}

func TestOfficialPricePreviewUsesReviewedCapabilityAndDefault(t *testing.T) {
	const name = "google/gemini-omni-flash/v1.2/upscale"
	for _, capability := range []string{"", "image"} {
		t.Run("saved-capability-"+capability, func(t *testing.T) {
			channel := model.ModelChannel{Protocol: "fal", ModelCapabilities: map[string]string{name: capability}}
			contract := model.MediaContract{Status: "ready", Capability: "video", Bindings: map[string]model.MediaContractField{
				"resolution": {Name: "resolution", Default: "1080p", Values: []any{"720p", "1080p", "4k"}},
			}}
			cacheOfficialPriceContract(t, channel, name, contract, time.Now().Add(time.Hour))
			rows := officialPriceProposalForChannel(channel, name, falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}, falPricePage{Details: geminiFamilyUpscaleDetails, Unit: "seconds", Price: pricePointer(.0273)})
			expected := map[string]float64{"": .0819, "720": .041, "1080": .0819, "4k": .1638}
			if len(rows) != len(expected) {
				t.Fatalf("missing reviewed upscale output tiers: %#v", rows)
			}
			for _, row := range rows {
				price, ok := expected[row.Resolution]
				if !ok || !row.CanApply || row.USD == nil || *row.USD != price || row.BillingMode != "fal_actual" {
					t.Fatalf("reviewed capability/default ignored: %#v", row)
				}
			}
		})
	}
}

func TestOfficialPricePreviewFiltersOnlyReviewedVideoOutputEnum(t *testing.T) {
	const name = "alibaba/wan-3.0/reference-to-video"
	channel := model.ModelChannel{Protocol: "fal"}
	api := falUnitPrice{Price: pricePointer(.05), Currency: "USD", Unit: "seconds"}
	page := falPricePage{Price: pricePointer(.05), Unit: "seconds", Details: "For every second of video you generate, you will be charged $0.05 480p, $0.10 720p, or $0.20 1080p."}
	for _, tc := range []struct {
		name       string
		values     []any
		defaultRes string
		want       []string
		canDefault bool
	}{
		{"normalized string and numeric enum", []any{" 720P ", float64(1080), "4K", true, nil, ""}, "1080p", []string{"", "1080", "720"}, true},
		{"no enum preserves published price tiers", nil, "1080p", []string{"", "1080", "480", "720"}, true},
		{"empty or nonnumeric values provide no enum", []any{nil, true, " "}, "1080p", []string{"", "1080", "480", "720"}, true},
		{"unsupported default cannot be applied", []any{"720p", "1080p"}, "480p", []string{"", "1080", "720"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contract := model.MediaContract{Status: "ready", Capability: "video", Bindings: map[string]model.MediaContractField{
				"resolution": {Name: "resolution", Default: tc.defaultRes, Values: tc.values},
			}}
			cacheOfficialPriceContract(t, channel, name, contract, time.Now().Add(time.Hour))
			rows := officialPriceProposalForChannel(channel, name, api, page)
			var resolutions []string
			for _, row := range rows {
				resolutions = append(resolutions, row.Resolution)
			}
			if !reflect.DeepEqual(resolutions, tc.want) || rows[0].CanApply != tc.canDefault {
				t.Fatalf("unsupported or invented tiers: %#v", rows)
			}
			if !tc.canDefault && rows[0].USD != nil {
				t.Fatal("invalid default retained an applicable price")
			}
		})
	}
}

func TestOfficialPricePreviewWithoutReviewedContractPreservesFallback(t *testing.T) {
	const name = "google/gemini-omni-flash/v1.2/upscale"
	api := falUnitPrice{Price: pricePointer(.0273), Currency: "USD", Unit: "seconds"}
	page := falPricePage{Details: geminiFamilyUpscaleDetails, Unit: "seconds", Price: pricePointer(.0273)}
	for _, tc := range []struct {
		name, status string
		expires      time.Time
	}{
		{"missing", "", time.Time{}},
		{"unadapted", "unadapted", time.Now().Add(time.Hour)},
		{"syncing", "syncing", time.Now().Add(time.Hour)},
		{"expired", "ready", time.Now().Add(-time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := model.ModelChannel{Protocol: "fal", ModelMetadata: map[string]json.RawMessage{
				name: json.RawMessage(`{"generation_contract":{"status":"ready","capability":"video","bindings":{"resolution":{"default":"1080p","values":["720p"]}}}}`),
			}}
			cacheOfficialPriceContract(t, channel, name, model.MediaContract{Status: tc.status, Capability: "image", Bindings: map[string]model.MediaContractField{
				"resolution": {Default: "1080p", Values: []any{"720p"}},
			}}, tc.expires)
			rows := officialPriceProposalForChannel(channel, name, api, page)
			want := officialPriceProposal(name, "", "", api, page)
			if !reflect.DeepEqual(rows, want) || len(rows) != 4 || rows[0].CanApply || !rows[3].CanApply {
				t.Fatalf("missing/unreviewed cache changed fallback or trusted client metadata: %#v", rows)
			}
		})
	}
}
