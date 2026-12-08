package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func testMotionPolicy() model.VideoModelPolicy {
	return model.VideoModelPolicy{
		Mode: model.VideoPolicyModeMotionTransfer, PrechargeBasis: model.VideoPolicyPrechargeEstimatedOutput,
		OutputDurationOffsetSeconds: -1,
		Images:                      &model.VideoPolicyMediaLimits{MaxItems: 1, MaxBytes: 4_700_000, Formats: []string{"jpeg", "png"}, MinSide: 480},
		Videos: &model.VideoPolicyMediaLimits{MaxItems: 1, MaxBytes: 200 << 20, MaxSeconds: 30, TotalSeconds: 30,
			Formats: []string{"mp4", "mov", "webm"}, MinSide: 200, MaxShortSide: 1440, MaxLongSide: 2048},
		OfficialPricing: model.VideoPolicyOfficialPricing{Kind: model.VideoPriceMappingFalFlatSeconds},
	}
}

func TestMotionTransferContractsReuseReviewedSchema(t *testing.T) {
	for _, name := range []string{"fal-ai/bytedance/dreamactor/v2", "vendor/motion-transfer/new-model"} {
		t.Run(name, func(t *testing.T) {
			const character = "https://example.com/portrait.png"
			const driver = "https://example.com/motion.mp4"
			document := fmt.Sprintf(`{
				"info":{"x-fal-metadata":{"category":"video-to-video"}},
				"paths":{%q:{"post":{"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Input"}}}}}}},
				"components":{"schemas":{"Input":{"type":"object","required":["image_url","video_url"],"properties":{
					"image_url":{"type":"string"},"video_url":{"type":"string"},
					"trim_first_second":{"type":"boolean","default":true},"enable_safety_checker":{"type":"boolean","default":true}
				}}}}
			}`, "/"+name)
			previous := safeProxyHTTPClient
			safeProxyHTTPClient = &http.Client{Transport: geminiContractFixtureTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.Query().Get("endpoint_id") != name {
					return nil, fmt.Errorf("unexpected request: %s", request.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(document))}, nil
			})}
			policy := testMotionPolicy()
			channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture", StrictContracts: true,
				Models: []string{name}, VideoPolicies: map[string]model.VideoModelPolicy{name: policy}}
			unconfigured := channel
			unconfigured.VideoPolicies = nil
			t.Cleanup(func() {
				safeProxyHTTPClient = previous
				mediaContracts.Lock()
				defer mediaContracts.Unlock()
				delete(mediaContracts.Entries, mediaContractKey(channel, name))
				delete(mediaContracts.Entries, mediaContractKey(unconfigured, name))
			})
			if err := validateVideoChannelPolicies([]model.ModelChannel{channel}); err != nil {
				t.Fatal(err)
			}
			if got := loadMediaContract(unconfigured, name).Description; got.Status == "ready" {
				t.Fatal("promptless model should require an explicitly configured motion template")
			}
			contract := loadMediaContract(channel, name).Description
			if contract.Status != "ready" || contract.Mode != model.VideoPolicyModeMotionTransfer ||
				contract.PrechargeBasis != policy.PrechargeBasis || contract.OutputDurationOffsetSeconds != -1 ||
				contract.MediaLimits["videos"].MaxSeconds != 30 {
				t.Fatalf("motion contract was not published correctly: %+v", contract)
			}
			input := map[string]any{"input_reference[]": []string{character}, "video_reference[]": []string{driver}}
			prepared, err := PrepareMediaContractInput(channel, name, "/videos", input, nil)
			if err != nil || len(prepared) != 4 || prepared["image_url"] != character || prepared["video_url"] != driver ||
				prepared["trim_first_second"] != true || prepared["enable_safety_checker"] != true {
				t.Fatalf("wrong motion payload: %v, %v", prepared, err)
			}
			if _, err = PrepareMediaContractInput(channel, name, "/videos", input, map[string]any{"trim_first_second": false}); err == nil {
				t.Fatal("runtime options must not silently change the configured estimate")
			}
			input["input_reference[]"] = []string{character, character}
			if _, err = PrepareMediaContractInput(channel, name, "/videos", input, nil); err == nil {
				t.Fatal("two character images should be rejected")
			}
			delete(input, "input_reference[]")
			if _, err = PrepareMediaContractInput(channel, name, "/videos", input, nil); err == nil {
				t.Fatal("missing character image should be rejected")
			}
		})
	}
}

func TestMotionSourceEnforcesMediaBounds(t *testing.T) {
	policy := testMotionPolicy()
	valid := motionMediaInfo{format: "webm", width: 1080, height: 1920, seconds: 30}
	if err := validateMotionMedia(valid, "videos", *policy.Videos); err != nil {
		t.Fatalf("portrait dimensions must be accepted: %v", err)
	}
	for _, bad := range []motionMediaInfo{
		{format: "webm", width: 1080, height: 1920, seconds: 30.001},
		{format: "webm", width: 191, height: 1920, seconds: 10},
		{format: "webm", width: 1450, height: 1920, seconds: 10},
		{format: "webm", width: 1080, height: 2049, seconds: 10},
		{format: "png", width: 1080, height: 1920, seconds: 10},
	} {
		if err := validateMotionMedia(bad, "videos", *policy.Videos); err == nil {
			t.Errorf("invalid driver accepted: %+v", bad)
		}
	}
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewGray(image.Rect(0, 0, 480, 480))); err != nil {
		t.Fatal(err)
	}
	value := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes.Bytes())
	validImage := *policy.Images
	validImage.MaxBytes = int64(pngBytes.Len())
	result, err := readMotionMedia(context.Background(), "images", "image_url", value, validImage)
	if err != nil {
		t.Fatal(err)
	}
	source := MotionVideoSource{files: []motionSourceFile{result}}
	fileName := result.file.Name()
	source.Close()
	if _, err = os.Stat(fileName); !os.IsNotExist(err) {
		t.Fatal("verified bytes remained after cleanup")
	}
	validImage.MaxBytes--
	if _, err = readMotionMedia(context.Background(), "images", "image_url", value, validImage); err == nil {
		t.Fatal("oversized source was accepted")
	}
}

func TestMotionPolicyRequiresItsOwnPriceMapping(t *testing.T) {
	const name = "vendor/motion-transfer/new-model"
	channel := model.ModelChannel{Protocol: "fal", BaseURL: "https://queue.fal.run", APIKey: "fixture", StrictContracts: true}
	policy := testMotionPolicy()
	policy.PrechargeBasis = model.VideoPolicyPrechargeDriverDuration
	if err := validateVideoPolicy(channel, name, policy); err == nil {
		t.Fatal("driver-duration precharge should reject an output offset")
	}
	policy.OutputDurationOffsetSeconds = 0
	if err := validateVideoPolicy(channel, name, policy); err != nil {
		t.Fatalf("driver-duration precharge should be accepted: %v", err)
	}
	policy.OfficialPricing.Kind = model.VideoPriceMappingFalToken
	if err := validateVideoPolicy(channel, name, policy); err == nil {
		t.Fatal("motion template must not reuse the token price mapping")
	}
}
