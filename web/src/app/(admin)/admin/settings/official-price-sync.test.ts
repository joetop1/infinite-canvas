import assert from "node:assert/strict";
import test from "node:test";
import { applyOfficialPrices, currentModelPrice, hasModelPriceResolution, priceCredits, priceResolutionLabel, priceRowKey, reviewedVideoPriceOptions } from "./official-price-sync";
import { normalizeModelCosts, splitVideoPricingError, splitVideoRates } from "./pricing-rules";
import type { MediaContract } from "@/lib/openrouter-catalog";
import type { AdminVideoModelPolicy, OfficialPriceRow } from "@/services/api/admin";
const row: OfficialPriceRow = { model: "wan", resolution: "720", usd: 0.1, unit: "seconds", canApply: true, source: "https://fal.ai/models/wan" };

test("markup converts per-second cost without multiplying five-second totals", () => {
    assert.equal(priceCredits(0.05, 1.5), 7.5);
    assert.equal(priceCredits(0.1, 1.5), 15);
    assert.equal(priceCredits(0.2, 1.5), 30);
    assert.equal(priceCredits(0.1, 2), 20);
    assert.equal(priceCredits(0.2205, 1.5), 33.08);
});

test("a flat motion price updates only its default reserve and keeps retained tiers", () => {
    const model = "fal-ai/bytedance/dreamactor/v2";
    const legacy = { model: "legacy", resolution: "720p", credits: 16, billingRule: "per_second_by_resolution" as const };
    const dormant = { model, resolution: "720p", credits: 0 };
    const motion: OfficialPriceRow = { ...row, model, resolution: "", usd: 0.05, prechargeBasis: "driver_duration", billingMode: "fal_actual", billingRule: "fal_actual" };
    const next = applyOfficialPrices([legacy, dormant], [motion], 1.5, [priceRowKey(motion)]);
    assert.deepEqual(next[0], legacy);
    assert.equal(next.find((rate) => rate.model === model && rate.resolution === "720p")?.credits, 0);
    assert.deepEqual(next.find((rate) => rate.model === model && !rate.resolution), { model, resolution: "", credits: 7.5, billingMode: "fal_actual", billingRule: "fal_actual", billingMultiplier: 1.5 });
});
test("apply only selected supported prices and retain manual or unselected tiers", () => {
    const current = [
        { model: "wan", resolution: "720p", credits: 75 },
        { model: "wan", resolution: "720", credits: 99 },
        { model: "wan", resolution: "1080", credits: 150 },
        { model: "other", credits: 12 },
    ];
    const manual = { ...row, model: "other", resolution: "", canApply: false, usd: 0.01 };
    const next = applyOfficialPrices(current, [row, manual], 1.5, [priceRowKey(row), priceRowKey(manual)]);
    assert.deepEqual(next, [
        { model: "wan", resolution: "1080", credits: 150 },
        { model: "other", credits: 12 },
        { model: "wan", resolution: "720", credits: 15 },
    ]);
    assert.equal(current[0].credits, 75);
    assert.deepEqual(applyOfficialPrices(current, [row], 2, []), current);
});

test("mapped official video tiers enable actual settlement only on selected models", () => {
    const legacy = [
        { model: "old", resolution: "", credits: 2.25, billingRule: "fal_actual_source_video" as const, billingMode: "fal_actual" as const, billingMultiplier: 1.5 },
        { model: "wan", resolution: "720", credits: 30, billingRule: "per_second_by_resolution" as const },
    ];
    const models = ["image-to-video", "reference-to-video", "text-to-video"].map((name) => `provider/flash/${name}`);
    const rows = [...models, "provider/not-selected"].flatMap((model) => [
        { ...row, model, resolution: "480p", usd: 0.1345, billingRule: "fal_actual" as const, billingMode: "fal_actual" as const },
        { ...row, model, resolution: "720p", usd: 0.3024, billingRule: "fal_actual" as const, billingMode: "fal_actual" as const },
    ]);
    const selected = rows.filter((price) => models.includes(price.model)).map(priceRowKey);
    const result = applyOfficialPrices(legacy, rows, 1.5, selected);
    assert.deepEqual(result.slice(0, 2), legacy);
    assert.deepEqual(result.slice(2), models.flatMap((model) => [
        { model, resolution: "480p", credits: 20.18, billingRule: "fal_actual", billingMode: "fal_actual", billingMultiplier: 1.5 },
        { model, resolution: "720p", credits: 45.36, billingRule: "fal_actual", billingMode: "fal_actual", billingMultiplier: 1.5 },
    ]));
    const conflicting = { ...rows[0], model: "wan", resolution: "720p" };
    assert.throws(() => applyOfficialPrices(legacy, [conflicting], 1.5, [priceRowKey(conflicting)]), /请核对模型计费模板/);
});
test("zero price stays zero; default last row and tier first row match backend billing", () => {
    const current = [
        { model: "wan", credits: 1 },
        { model: "wan", credits: 2 },
        { model: "wan", resolution: "720p", credits: 3 },
        { model: "wan", resolution: "720", credits: 4 },
    ];
    assert.equal(currentModelPrice(current, { ...row, resolution: "" }), 2);
    assert.equal(currentModelPrice(current, row), 3);
    assert.equal(applyOfficialPrices([], [{ ...row, usd: 0 }], 1.5, [priceRowKey(row)])[0].credits, 0);
    assert.throws(() => applyOfficialPrices([], [], 0, []));
    assert.throws(() => applyOfficialPrices([], [], NaN, []));
});

test("video and input-image prices use one multiplier and apply as one selected rate", () => {
    const combo = { ...row, model: "grok", usd: 0.03, inputImageUsd: 0.01 };
    const current = [{ model: "grok", resolution: "720", credits: 9, inputImageCredits: 3 }, { model: "grok", resolution: "1080", credits: 42, inputImageCredits: 3 }];
    assert.deepEqual(applyOfficialPrices(current, [combo], 1.5, [priceRowKey(combo)]), [current[1], { model: "grok", resolution: "720", credits: 4.5, inputImageCredits: 1.5 }]);
    assert.deepEqual(applyOfficialPrices([], [combo], 2, [priceRowKey(combo)]), [{ model: "grok", resolution: "720", credits: 6, inputImageCredits: 2 }]);
    assert.deepEqual(applyOfficialPrices(current, [combo], 1.5, []), current);
    assert.deepEqual(applyOfficialPrices(current, [{ ...combo, inputImageUsd: NaN }], 1.5, [priceRowKey(combo)]), current);
    assert.deepEqual(applyOfficialPrices([], [{ ...combo, inputImageUsd: 0 }], 1.5, [priceRowKey(combo)]), [{ model: "grok", resolution: "720", credits: 4.5, inputImageCredits: 0 }]);
});

test("actual billing selection saves one multiplier across all model rates without changing unselected reserves", () => {
    const actual: OfficialPriceRow = { ...row, model: "omni", usd: 0.1, billingMode: "fal_actual", inputTokenUsdPerMillion: 2 };
    const current = [{ model: "omni", credits: 12 }, { model: "omni", resolution: "720", credits: 22 }, { model: "omni", resolution: "1080", credits: 33 }, { model: "other", credits: 7 }];
    const next = applyOfficialPrices(current, [actual], 2, [priceRowKey(actual)]);
    assert.deepEqual(next, [
        { model: "omni", credits: 12, billingMode: "fal_actual", billingMultiplier: 2, inputTokenCreditsPerMillion: 400 },
        { model: "omni", resolution: "1080", credits: 33, billingMode: "fal_actual", billingMultiplier: 2, inputTokenCreditsPerMillion: 400 },
        { model: "other", credits: 7 },
        { model: "omni", resolution: "720", credits: 20, billingMode: "fal_actual", billingMultiplier: 2, inputTokenCreditsPerMillion: 400 },
    ]);
    assert.deepEqual(applyOfficialPrices(next, [actual], 3, []), next);
    assert.deepEqual(applyOfficialPrices(current, [{ ...actual, inputTokenUsdPerMillion: NaN }], 2, [priceRowKey(actual)]), current);
});


test("actual billing sync removes only the selected model's zero placeholders and retains positive unselected reserves", () => {
    const actual: OfficialPriceRow = { ...row, model: "omni", usd: 0.1, billingMode: "fal_actual", inputTokenUsdPerMillion: 2 };
    const current = [
        { model: "omni", credits: 0 },
        { model: "omni", resolution: "360", credits: 0 },
        { model: "omni", resolution: "1080", credits: 33 },
        { model: "free", credits: 0 },
        { model: "untouched", resolution: "720", credits: 0, billingMode: "fal_actual" as const, billingMultiplier: 1.5 },
    ];
    const next = applyOfficialPrices(current, [actual, { ...actual, resolution: "1080", usd: 0.3 }], 2, [priceRowKey(actual)]);
    assert.deepEqual(next.filter((rate) => rate.model === "omni"), [
        { model: "omni", resolution: "1080", credits: 33, billingMode: "fal_actual", billingMultiplier: 2, inputTokenCreditsPerMillion: 400 },
        { model: "omni", resolution: "720", credits: 20, billingMode: "fal_actual", billingMultiplier: 2, inputTokenCreditsPerMillion: 400 },
    ]);
    assert.deepEqual(next.find((rate) => rate.model === "free"), current[3]);
    assert.deepEqual(next.find((rate) => rate.model === "untouched"), current[4]);
    assert.deepEqual(applyOfficialPrices(current, [actual], 2, []), current);
    assert.deepEqual(applyOfficialPrices(current, [{ ...actual, canApply: false }], 2, [priceRowKey(actual)]), current);
    assert.equal(current[0].credits, 0);
});

test("actual billing rejects a selected reserve that rounds to zero before applying any prices", () => {
    const actual: OfficialPriceRow = { ...row, model: "omni", usd: 0.0015, billingMode: "fal_actual", inputTokenUsdPerMillion: 2 };
    const current = [{ model: "omni", credits: 12 }, { model: "free", credits: 0 }];
    assert.throws(() => applyOfficialPrices(current, [actual], 0.01, [priceRowKey(actual)]), /omni.*720.*预扣秒价.*0/);
    const base = { ...actual, resolution: "" };
    assert.throws(() => applyOfficialPrices(current, [base], 0.01, [priceRowKey(base)]), /omni.*默认分辨率.*预扣秒价.*0/);
    assert.deepEqual(current, [{ model: "omni", credits: 12 }, { model: "free", credits: 0 }]);
    const free = { ...row, usd: 0 };
    assert.equal(applyOfficialPrices([], [free], 0.01, [priceRowKey(free)])[0].credits, 0);
});

function videoContract(values?: Array<string | number | boolean>, status: MediaContract["status"] = "ready"): MediaContract {
    return { version: 1, status, capability: "video", bindings: { resolution: { name: "resolution", type: "string", values, default: "720p" } } };
}

test("admin price options use the reviewed tiers for any video endpoint", () => {
    const known = "google/gemini-omni-flash/v1.2/upscale";
    const newer = "example/endpoint-without-a-video-name";
    const metadata = {
        [known]: { generation_contract: videoContract(["720p", "1080p", "4K", true, " "]) },
        [newer]: { generation_contract: videoContract([360, " 720P "]) },
    };
    const costs = [{ model: known, resolution: "480", credits: 10 }, { model: known, resolution: "1080p", credits: 14 }];
    const options = reviewedVideoPriceOptions([{ models: [known, newer], modelMetadata: metadata }]);
    assert.deepEqual(options.get(known), [
        { value: "720", label: "720p" }, { value: "1080", label: "1080p" }, { value: "4k", label: "4K" },
    ]);
    assert.deepEqual(options.get(newer)?.map((option) => option.value), ["360", "720"]);
    assert.equal(hasModelPriceResolution(costs, known, "1080"), true);
    assert.equal(hasModelPriceResolution(costs, newer, "1080"), false);
    assert.equal(priceResolutionLabel(costs[0].resolution), "480p");
    assert.deepEqual(costs.map((cost) => cost.credits), [10, 14]);
});

test("price options prefer refreshed contracts, combine enabled channels, and do not infer an enum from a default", () => {
    const model = "provider/model";
    const otherModel = "provider/other";
    const stale = { id: "fal", protocol: "fal", baseUrl: "https://fal.run", models: [model, otherModel], modelMetadata: {
        [model]: { generation_contract: videoContract(["480p"]) },
        [otherModel]: { generation_contract: videoContract() },
    } };
    const second = { models: [model], modelMetadata: { [model]: { generation_contract: videoContract(["720", "4k"]) } } };
    const disabled = { ...second, enabled: false, modelMetadata: { [model]: { generation_contract: videoContract(["360p"]) } } };
    const published = { ...stale, modelMetadata: { [model]: { generation_contract: videoContract(["720p", "1080p"]) } } };
    const pending = { ...stale, id: "pending", modelMetadata: { [model]: { generation_contract: videoContract(["2k"], "syncing") } } };
    const options = reviewedVideoPriceOptions([pending, stale, second, disabled], [published]);
    assert.deepEqual(options.get(model)?.map((option) => option.value), ["720", "1080", "4k"]);
    assert.deepEqual(options.get(otherModel), []);
    assert.equal(reviewedVideoPriceOptions([pending]).has(model), false);
    const invalidated = { ...published, modelMetadata: { [model]: { generation_contract: videoContract([], "unadapted") } } };
    assert.equal(reviewedVideoPriceOptions([stale], [invalidated]).has(model), false);
});

test("reviewed draft policy supplies only mapped resolutions when the published contract is stale", () => {
    const model = "provider/reference-to-video";
    const channel = {
        id: "fal", protocol: "fal", baseUrl: "https://queue.fal.run", models: [model],
        modelMetadata: { [model]: { generation_contract: videoContract(["480p", "720p", "1080p"]) } },
        videoPolicies: { [model]: { officialPricing: { kind: "fal_video_token" as const, resolutions: ["480", "720"] } } },
    };
    const published = { ...channel, modelMetadata: { [model]: { generation_contract: videoContract([], "unadapted") } } };
    assert.deepEqual(reviewedVideoPriceOptions([channel], [published]).get(model)?.map((option) => option.value), ["480", "720"]);
});

test("split video quotes retain separate rates and a per-model multiplier through settings serialization", () => {
    const legacy = { model: "previous/video", resolution: "720p", credits: 25, billingMode: "fal_actual" as const, billingMultiplier: 2 };
    const resolutions = ["480p", "720p", "1080p"];
    const modes = [["reference-to-video", "reference_video"], ["edit-video", "edit_video"], ["extend-video", "extend_video"]] as const;
    for (const [endpoint, mode] of modes) {
        const model = `alibaba/happy-wan/prime/${endpoint}`;
        const policy: AdminVideoModelPolicy = { mode, officialPricing: { kind: "fal_split_seconds", resolutions } };
        const draft = [legacy, ...splitVideoRates([legacy], model, resolutions)];
        const quotes = resolutions.map((resolution, index): OfficialPriceRow => ({
            ...row, model, resolution,
            usd: [0.068, 0.14, 0.28][index], inputVideoUsdPerSecond: [0.0408, 0.084, 0.168][index],
            billingRule: "fal_actual", billingMode: "fal_actual",
        }));
        assert.match(splitVideoPricingError(draft, model, policy), /都必须大于 0/);
        const partial = applyOfficialPrices(draft, quotes, 2, [priceRowKey(quotes[0])]);
        assert.equal(partial.filter((rate) => rate.model === model).length, 3);
        assert.match(splitVideoPricingError(partial, model, policy), /都必须大于 0/);
        const saved = applyOfficialPrices(draft, quotes, 2, quotes.map(priceRowKey));
        const refreshed = normalizeModelCosts(JSON.parse(JSON.stringify(saved)));
        assert.deepEqual(refreshed[0], legacy);
        assert.deepEqual(refreshed.slice(1).map((rate) => [rate.credits, rate.inputVideoCreditsPerSecond, rate.billingMultiplier]), [[10.2, 6.12, 1.5], [21, 12.6, 1.5], [42, 25.2, 1.5]]);
        assert.equal(splitVideoPricingError(refreshed, model, policy), "");
        assert.match(splitVideoPricingError(refreshed, model), /需要使用输入与输出分别预扣/);
        assert.deepEqual(splitVideoRates(refreshed, model, resolutions), refreshed.slice(1));
        assert.throws(() => applyOfficialPrices(draft, [{ ...quotes[0], inputVideoUsdPerSecond: undefined }], 2, [priceRowKey(quotes[0])]), /输入与输出分开计费/);
    }
});
