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
