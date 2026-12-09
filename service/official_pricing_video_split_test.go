package service

import (
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestSplitVideoPriceProposalVerifiesActiveFalPromotion(t *testing.T) {
	const rates = "Generated video costs **$0.068/sec** at **480p**, **$0.14/sec** at **720p**, and **$0.28/sec** at **1080p**. Input video is billed at the output resolution at **$0.0408/sec** for **480p**, **$0.084/sec** for **720p**, and **$0.168/sec** for **1080p**. "
	const offer = "\n\n**Limited-time offer:** Get **50% off** this endpoint until **December 14, 2026 at 00:00 UTC**."
	expires := time.Date(2026, time.December, 14, 0, 0, 0, 0, time.UTC)
	before := expires.Add(-time.Second)
	after := expires.Add(time.Second)
	for _, endpoint := range []struct {
		name, mode, example string
	}{
		{"reference-to-video", model.VideoPolicyModeReferenceVideo, "A 5-second output with 5 seconds of reference video costs $1.12 at 720p."},
		{"edit-video", model.VideoPolicyModeEditVideo, "Editing a 10-second source into a 10-second output costs $4.48 at 1080p, without additional reference video."},
		{"extend-video", model.VideoPolicyModeExtendVideo, "Extending a 10-second source by 5 seconds costs $3.08 at 1080p, without additional reference video."},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			const prefix = "alibaba/happy-wan/prime/"
			modelName := prefix + endpoint.name
			row := OfficialPriceRow{Model: modelName}
			entry := &mediaContractEntry{Description: model.MediaContract{Mode: endpoint.mode,
				Bindings: map[string]model.MediaContractField{"resolution": {Values: []any{"480p", "720p", "1080p"}}}}}
			policy := model.VideoModelPolicy{Mode: endpoint.mode,
				OfficialPricing: model.VideoPolicyOfficialPricing{Resolutions: []string{"480p", "720p", "1080p"}}}
			const basePrice = 0.05
			for _, scenario := range []struct {
				name, suffix string
				price        float64
				at           time.Time
				allowed      bool
			}{
				{"discount before UTC expiry", offer, 0.025, before, true},
				{"base rate after expiry", offer, 0.05, after, true},
				{"base rate without promotion", "", 0.05, after, true},
				{"discount at expiry", offer, 0.025, expires, false},
				{"discount with missing promotion", "", 0.025, before, false},
				{"incorrect discount", offer, 0.024, before, false},
				{"invalid date", " Limited-time offer: Get 50% off this endpoint until February 30, 2027 at 00:00 UTC.", 0.025, before, false},
				{"invalid percentage", " Limited-time offer: Get 100% off this endpoint until December 14, 2026 at 00:00 UTC.", 0.025, before, false},
				{"no explicit UTC timezone", " Limited-time offer: Get 50% off this endpoint until December 14, 2026 at 00:00 CST.", 0.025, before, false},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					api := falUnitPrice{EndpointID: modelName, Currency: "USD", Unit: "seconds", Price: &scenario.price}
					base := basePrice
					page := falPricePage{Details: rates + endpoint.example + scenario.suffix, ScopedDetails: true,
						Endpoint: modelName, Unit: "seconds", Price: &base}
					got := splitVideoPriceProposalAt(row, policy, entry, api, page, scenario.at)
					if !scenario.allowed {
						if len(got) != 1 || got[0].CanApply || got[0].Reason == "" {
							t.Fatalf("unverified quote was applicable: %+v", got)
						}
						return
					}
					wantOutput := []float64{0.068, 0.14, 0.28}
					wantInput := []float64{0.0408, 0.084, 0.168}
					if len(got) != len(wantOutput) {
						t.Fatalf("missing regular split rates: %+v", got)
					}
					for i, tier := range got {
						if !tier.CanApply || tier.USD == nil || tier.InputVideoUSDPerSecond == nil ||
							*tier.USD != wantOutput[i] || *tier.InputVideoUSDPerSecond != wantInput[i] {
							t.Fatalf("unexpected split tier %s: %+v", tier.Resolution, tier)
						}
					}
				})
			}
		})
	}
}
