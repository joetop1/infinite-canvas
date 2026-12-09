import assert from "node:assert/strict";
import test from "node:test";
import { inputImageBillingModel, modelCreditCost, requestCreditCost } from "./credits";

const rates = [
    { model: inputImageBillingModel, credits: 4.5, inputImageCredits: 1.5 },
    { model: inputImageBillingModel, resolution: "480", credits: 3, inputImageCredits: 1.5 },
    { model: inputImageBillingModel, resolution: "720", credits: 4.5, inputImageCredits: 1.5 },
    { model: inputImageBillingModel, resolution: "1080", credits: 21, inputImageCredits: 1.5 },
];
const options = { channelMode: "remote", modelCosts: rates, model: inputImageBillingModel, resolution: "720p", seconds: 6, inputImageCount: 1 };

test("video estimate combines seconds and the single submitted input image", () => {
    assert.equal(requestCreditCost(options), 28.5);
    assert.equal(requestCreditCost({ ...options, resolution: "480" }), 19.5);
    assert.equal(requestCreditCost({ ...options, resolution: "1080P" }), 127.5);
    assert.equal(requestCreditCost({ ...options, inputImageCount: 0 }), 27);
    assert.equal(requestCreditCost({ ...options, inputImageCount: 2 }), 28.5);
    assert.equal(requestCreditCost({ ...options, channelMode: "local" }), 0);
});

test("estimate retains legacy billing, explicit zero and server default/tier precedence", () => {
    const legacy = [{ model: "other", credits: 1 }, { model: "other", credits: 2 }, { model: "other", resolution: "720p", credits: 0 }, { model: "other", resolution: "720", credits: 9 }];
    assert.equal(modelCreditCost(legacy, "other"), 2);
    assert.equal(modelCreditCost(legacy, "other", "720"), 0);
    assert.equal(requestCreditCost({ ...options, model: "other", modelCosts: legacy, resolution: "1080", inputImageCount: 1 }), 12);
    assert.equal(requestCreditCost({ ...options, modelCosts: [{ model: inputImageBillingModel, credits: 4.5 }], seconds: 5 }), 22.5);
    assert.equal(requestCreditCost({ ...options, seconds: undefined, count: 2 }), 9);
});

test("actual bill mode estimates only the reserve and keeps the row's saved multiplier", () => {
    const actual = { model: "omni", resolution: "720", credits: 15, billingMode: "fal_actual" as const, billingMultiplier: 1.5, inputTokenCreditsPerMillion: 300 };
    assert.equal(requestCreditCost({ ...options, model: "omni", modelCosts: [actual], seconds: 6, inputImageCount: 10 }), 90);
    assert.equal(modelCreditCost([actual], "omni", "720p"), 15);
});


test("Gemini edit and upscale conservatively reserve 15 seconds of video in actual-bill mode", () => {
    for (const operation of ["edit", "upscale"]) {
        const model = `google/gemini-omni-flash/v1.2/${operation}`;
        const rate = { model, credits: 12, billingMode: "fal_actual" as const, billingMultiplier: 1.5 };
        assert.equal(requestCreditCost({ ...options, model, modelCosts: [rate], seconds: 1 }), 180);
        assert.equal(requestCreditCost({ ...options, model, modelCosts: [rate], seconds: 6 }), 180);
        assert.equal(requestCreditCost({ ...options, model, modelCosts: [rate], seconds: 15 }), 180);
        assert.equal(requestCreditCost({ ...options, model, modelCosts: [{ model, credits: 12 }], seconds: 6 }), 72);
    }
    for (const operation of ["extend", "reference-to-video", "image-to-video"]) {
        const model = `google/gemini-omni-flash/v1.2/${operation}`;
        assert.equal(requestCreditCost({ ...options, model, modelCosts: [{ model, credits: 12, billingMode: "fal_actual" }], seconds: 8 }), 96);
    }
});

test("opt-in estimates apply the configured unit and use exact resolution tiers", () => {
    const configured = { channelMode: "remote", model: "configured" };
    const price = { model: configured.model, credits: 5 };

    const perRequest = [{ ...price, billingRule: "per_request" as const }, { ...price, credits: 20, resolution: "4k", billingRule: "per_request" as const }];
    assert.equal(requestCreditCost({ ...configured, modelCosts: perRequest, resolution: "4k", seconds: 8, count: 4 }), 5);
    assert.equal(requestCreditCost({ ...configured, modelCosts: perRequest, count: 4, requestCount: "4" }), 20);

    const perImage = [{ ...price, billingRule: "per_image" as const }, { ...price, credits: 20, resolution: "4k", billingRule: "per_image" as const }];
    assert.equal(requestCreditCost({ ...configured, modelCosts: perImage, imageResolution: "4K", count: 2 }), 40);
    assert.equal(requestCreditCost({ ...configured, modelCosts: perImage, imageResolution: "1k", count: 2 }), 10);
    assert.equal(requestCreditCost({ ...configured, modelCosts: perImage.slice(1), imageResolution: "1k", count: 2 }), null);

    const perSecond = [{ ...price, billingRule: "per_second" as const }, { ...price, credits: 20, resolution: "720p", billingRule: "per_second" as const }];
    assert.equal(requestCreditCost({ ...configured, modelCosts: perSecond, resolution: "720", seconds: 2.5 }), 12.5);
    assert.equal(requestCreditCost({ ...configured, modelCosts: perSecond, resolution: "720", seconds: -1 }), null);
    assert.equal(requestCreditCost({ ...configured, modelCosts: [{ ...perSecond[0], credits: 0.01 }], seconds: 0.05 }), null);

    const byResolution = perSecond.map((row) => ({ ...row, billingRule: "per_second_by_resolution" as const }));
    assert.equal(requestCreditCost({ ...configured, modelCosts: byResolution, resolution: "720P", seconds: 2.5 }), 50);
    assert.equal(requestCreditCost({ ...configured, modelCosts: byResolution, resolution: "1080p", seconds: 2.5 }), null);
});

test("input images are counted for the explicit surcharge and legacy estimates remain single-image", () => {
    const modelCosts = [{ model: "configured", billingRule: "per_second_plus_input_image" as const, credits: 2, inputImageCredits: 1.5 }];
    const estimate = { channelMode: "remote", model: "configured", modelCosts, seconds: 3.5, inputImageCount: 1, templateInputImageCount: () => 3 };
    assert.equal(requestCreditCost(estimate), 11.5);
    assert.equal(requestCreditCost({ ...options, templateInputImageCount: () => assert.fail("legacy should preserve its existing input handling") }), 28.5);
    assert.equal(requestCreditCost({ ...estimate, resolution: "720", modelCosts: [...modelCosts, { ...modelCosts[0], resolution: "720", credits: 3 }] }), 15);
    assert.equal(requestCreditCost({ ...estimate, resolution: "1080", modelCosts: [...modelCosts, { ...modelCosts[0], resolution: "720" }] }), null);
});

test("native image upscaling estimates an exact valid source count within its configured limit", () => {
    const model = "upscale-model";
    const modelCosts = [{ model, resolution: "2k", credits: 7.5, billingRule: "per_image" as const }];
    const estimate = { channelMode: "remote", model, modelCosts, imageResolution: "2K", count: 20 };
    assert.equal(requestCreditCost(estimate), 112.5);
    assert.equal(requestCreditCost({ ...estimate, imageUpscaleMaxInputs: 20 }), 150);
    assert.equal(requestCreditCost({ ...estimate, imageUpscaleMaxInputs: 19 }), null);
    assert.equal(requestCreditCost({ ...estimate, imageUpscaleMaxInputs: 20, count: 0 }), null);
    const flatRate = [{ model, credits: 8, billingRule: "per_request" as const }];
    assert.equal(requestCreditCost({ ...estimate, modelCosts: flatRate, imageUpscaleMaxInputs: 1, count: 1, requestCount: 10 }), 8);
});

test("Fal actual image billing previews one reserve for the selected resolution", () => {
    const model = "fal-image";
    const modelCosts = [
        { model, credits: 11, billingRule: "fal_actual_image" as const, billingMultiplier: 1.5 },
        { model, credits: 19.75, billingRule: "fal_actual_image" as const, billingMultiplier: 1.5, resolution: "4k" },
    ];
    const estimate = { channelMode: "remote", model, modelCosts, count: 4, requestCount: 8 };
    assert.equal(requestCreditCost({ ...estimate, imageResolution: "4K" }), 19.75);
    assert.equal(requestCreditCost({ ...estimate, imageResolution: "2K" }), 11);
});

test("an explicit official-bill rule previews the video reserve only", () => {
    const model = "google/gemini-omni-flash/v1.2/upscale";
    const modelCosts = [{ model, resolution: "4k", billingRule: "fal_actual" as const, billingMode: "fal_actual" as const, billingMultiplier: 1.5, credits: 20 }];
    assert.equal(requestCreditCost({ ...options, model, modelCosts, resolution: "4K", seconds: 6 }), 300);
});

test("motion transfer uses its uniform price and the selected source-based estimate", () => {
    const model = "fal-ai/bytedance/dreamactor/v2";
    const rate = { model, billingMode: "fal_actual" as const, billingRule: "fal_actual" as const, credits: 7.5 };
    const estimate = { channelMode: "remote", model, modelCosts: [{ ...rate, credits: 20, resolution: "720" }, rate], resolution: "720", seconds: 3, inputVideoCount: 1, videoPolicy: { mode: "motion_transfer" as const } };
    assert.equal(requestCreditCost(estimate), null);
    assert.equal(requestCreditCost({ ...estimate, sourceVideoSeconds: 6 }), 45);
    assert.equal(requestCreditCost({ ...estimate, sourceVideoSeconds: 6, videoPolicy: { ...estimate.videoPolicy, prechargeBasis: "estimated_output_duration", outputDurationOffsetSeconds: -1 } }), 37.5);
});

test("new official-bill endpoints use exact saved tiers once configured", () => {
    const model = "new-provider/video";
    const defaultRate = { model, credits: 12, billingRule: "fal_actual" as const, billingMode: "fal_actual" as const, billingMultiplier: 1.5 };
    const modelCosts = [defaultRate, { ...defaultRate, resolution: "720p", credits: 16 }];
    assert.equal(requestCreditCost({ ...options, model, modelCosts, resolution: "720p", seconds: 4 }), 64);
    assert.equal(requestCreditCost({ ...options, model, modelCosts, resolution: "1080p", seconds: 4 }), null);
    assert.equal(requestCreditCost({ ...options, model, modelCosts: [defaultRate], resolution: "1080p", seconds: 4 }), 48);
    for (const resolution of ["auto", "HD"]) {
        assert.equal(requestCreditCost({ ...options, model, modelCosts: [defaultRate], resolution, seconds: 4 }), null);
    }
});

test("source video estimate uses measured clip length instead of generation defaults", () => {
    const model = "bytedance/seed-audio-1.5/video-translation";
    const rate = { model, credits: 2.25, billingRule: "fal_actual_source_video" as const, billingMode: "fal_actual" as const, billingMultiplier: 1.5 };
    const modelCosts = [rate, { ...rate, resolution: "720", credits: 32 }];
    const estimate = { ...options, model, modelCosts, seconds: 5 };
    assert.equal(requestCreditCost(estimate), null);
    assert.equal(requestCreditCost({ ...estimate, sourceVideoSeconds: 60 }), 135);
    assert.equal(requestCreditCost({ ...estimate, sourceVideoSeconds: 4.2 }), 9.45);
    assert.equal(requestCreditCost({ ...estimate, sourceVideoSeconds: -1 }), null);
    assert.equal(requestCreditCost({ ...estimate, sourceVideoSeconds: 60, modelCosts: [{ model, credits: 2.25 }] }), null);
});

test("configured estimates use the automatic duration and bounded input video seconds", () => {
    const model = "bytedance/seedance-2.5/flash/reference-to-video";
    const rate = { model, resolution: "720p", credits: 45.36, billingRule: "fal_actual" as const };
    const estimate = { ...options, model, modelCosts: [rate], resolution: "720p", seconds: 8 };
    const videoPolicy = { autoOutputSeconds: 30, videoInputMultiplier: 0.614, mediaLimits: { videos: { maxItems: 5, maxSeconds: 30.2, totalSeconds: 30.2 } } };
    assert.equal(requestCreditCost({ ...estimate, videoPolicy, inputVideoCount: 2 }), 1063.91);
    assert.equal(requestCreditCost({ ...estimate, videoPolicy, inputVideoCount: 6 }), null);
    assert.equal(requestCreditCost({ ...estimate, videoPolicy, seconds: "auto" }), 1360.8);
    assert.equal(requestCreditCost({ ...estimate, inputVideoCount: 2 }), 362.88);
});
