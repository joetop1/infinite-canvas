import assert from "node:assert/strict";
import test from "node:test";
import { seedAudioVideoTranslationModel } from "@/lib/seed-audio-video-translation";
import type { AdminModelCost, OfficialPriceRow } from "@/services/api/admin";
import { activePriceRow, billingRuleOptionsForModel, changeModelBillingRule, configureImagePricing, imagePricingError, modelPricingError, normalizeModelCosts, officialPriceRuleError, priceUnit, usesPriceTiers } from "./pricing-rules";
import { applyOfficialPrices, priceRowKey } from "./official-price-sync";

const second: OfficialPriceRow = { model: "model", resolution: "", unit: "seconds", usd: .1, canApply: true, source: "https://fal.ai/models/model" };
const rule = (billingRule: AdminModelCost["billingRule"]): AdminModelCost[] => [{ model: "model", credits: 10, billingRule }];

test("image pricing templates round-trip exact Seedream rates and preserve old model prices", () => {
    const text = "bytedance/seedream/v5.5/text-to-image";
    const edit = "bytedance/seedream/v5.5/edit";
    const layerize = "bytedance/seedream/v5.5/layerize";
    const old: AdminModelCost = { model: "old", resolution: "720", credits: 15, billingRule: "per_second_by_resolution" };
    const policy = { tiers: [{ maxPixels: 2601123, credits: 4.5, sizes: ["auto_1K", "auto_1.5K"] }, { maxPixels: 4624220, credits: 7.875, sizes: ["auto_2K"] }, { maxPixels: 8294400, credits: 17.775 }], defaultSize: "auto_2K" };
    const layered = { tiers: [{ maxPixels: 2610000, credits: 4.5 }, { maxPixels: 4624220, credits: 6.075, sizes: ["auto_2K"] }], defaultSize: "auto_2K", maxOutputImages: 3, inputImageCredits: 1.8 };
    const current: AdminModelCost[] = [{ model: text, resolution: "1k", credits: 0, billingRule: "per_image" }, old];
    let next = configureImagePricing(current, text, "image_pixels", policy);
    next = configureImagePricing(next, edit, "image_pixels_with_references", { ...policy, inputImageCredits: 1.8 });
    next = configureImagePricing(next, layerize, "image_result_count", layered);
    assert.equal(next[1], old);
    assert.equal(next[0].credits, 0);
    assert.equal(activePriceRow(next, text, "1k"), false);
    assert.equal(usesPriceTiers("per_image"), true);
    assert.equal(modelPricingError(next), "");
    assert.deepEqual(normalizeModelCosts(JSON.parse(JSON.stringify(next))), next.map((row) => ({ ...row, resolution: row.resolution || "" })));
    assert.match(officialPriceRuleError(next, { ...second, model: text, unit: "image" }), /图片像素价格/);
    assert.equal(billingRuleOptionsForModel(text).some((option) => option.value === "image_pixels"), false);
    assert.equal(billingRuleOptionsForModel(text, false, true).find((option) => option.value === "image_pixels")?.disabled, false);
    assert.equal(changeModelBillingRule(next, text, "per_image").find((row) => row.model === text && !row.resolution)?.imagePricing, undefined);
    assert.match(imagePricingError("image_result_count", { ...layered, maxOutputImages: 101 }), /上限/);
    assert.match(imagePricingError("image_pixels", { ...policy, defaultSize: "auto" }), /默认官方尺寸/);
});

test("explicit template changes preserve all amounts/tiers and do not alter other models", () => {
    const current: AdminModelCost[] = [{ model: "model", credits: 8, billingMode: "fal_actual", billingMultiplier: 1.8, inputTokenCreditsPerMillion: 200, inputImageCredits: 2 }, { model: "model", resolution: "4k", credits: 32, billingMode: "fal_actual", billingMultiplier: 1.8 }, { model: "other", credits: 0 }];
    const next = changeModelBillingRule(current, "model", "per_request");
    assert.deepEqual(next, [{ model: "model", credits: 8, billingRule: "per_request" }, { model: "model", resolution: "4k", credits: 32, billingRule: "per_request" }, current[2]]);
    assert.equal(next[2], current[2]);
    assert.equal(current[0].billingMultiplier, 1.8);
    assert.equal(activePriceRow(next, "model", "4k"), false);
    assert.equal(usesPriceTiers("per_image"), true);
    assert.equal(activePriceRow(rule("per_image"), "model", "2k"), true);
    assert.equal(priceUnit("per_image"), "点 / 张输出图");
    assert.equal(priceUnit("per_second"), "点 / 秒");
});

test("actual template requires a deliberate multiplier; form and JSON normalization preserve it", () => {
    const actual = changeModelBillingRule([{ model: "model", credits: 12 }], "model", "fal_actual");
    assert.equal(actual[0].billingMode, "fal_actual");
    assert.equal(actual[0].billingMultiplier, undefined);
    assert.match(modelPricingError(actual), /独立倍率/);
    actual[0].billingMultiplier = 1.725;
    actual[0].inputTokenCreditsPerMillion = 3.25;
    assert.deepEqual(normalizeModelCosts(JSON.parse(JSON.stringify(actual))), [{ ...actual[0], resolution: "" }]);
    assert.equal(modelPricingError(actual), "");
    const legacy = [{ model: "old", credits: 8 }];
    assert.deepEqual(normalizeModelCosts(legacy), [{ ...legacy[0], resolution: "" }]);
    assert.equal(normalizeModelCosts(legacy)[0].billingRule, undefined);
});

test("model-wide rules reject partial JSON configuration and validate active combo rows", () => {
    assert.match(modelPricingError([...rule("per_image"), { model: "model", resolution: "2k", credits: 20 }]), /相同计费模板/);
    assert.match(modelPricingError(rule("per_second_by_resolution")), /至少一个/);
    assert.match(modelPricingError(rule("per_second_plus_input_image")), /正数/);
    const combo: AdminModelCost[] = [{ model: "model", credits: 0, billingRule: "per_second_plus_input_image" }, { model: "model", resolution: "720", credits: 2, inputImageCredits: 1, billingRule: "per_second_plus_input_image" }];
    assert.equal(activePriceRow(combo, "model"), false);
    assert.equal(modelPricingError(combo), "");
});

test("official price preview matches the explicit unit and component template", () => {
    assert.equal(officialPriceRuleError(rule("per_second"), second), "");
    assert.match(officialPriceRuleError(rule("per_second"), { ...second, resolution: "720" }), /不匹配/);
    assert.equal(officialPriceRuleError(rule("per_second_by_resolution"), { ...second, resolution: "720" }), "");
    assert.match(officialPriceRuleError(rule("per_second_by_resolution"), second), /不匹配/);
    assert.equal(officialPriceRuleError(rule("per_image"), { ...second, unit: "image", resolution: "2k" }), "");
    assert.equal(officialPriceRuleError(rule("per_request"), { ...second, unit: "request" }), "");
    assert.equal(officialPriceRuleError(rule("per_second_plus_input_image"), { ...second, inputImageUsd: .01 }), "");
    assert.match(officialPriceRuleError(rule("per_second"), { ...second, inputImageUsd: .01 }), /不匹配/);
    assert.match(officialPriceRuleError(rule("per_image"), { ...second, billingMode: "fal_actual" }), /不匹配/);
    assert.equal(officialPriceRuleError(rule("fal_actual"), { ...second, billingMode: "fal_actual" }), "");
    assert.equal(officialPriceRuleError([], { ...second, billingMode: "fal_actual" }), "");
});

test("official sync preserves explicit rules and rejects incompatible selected prices atomically", () => {
    const image = { ...second, unit: "image", resolution: "2k" };
    const current: AdminModelCost[] = [...rule("per_image"), { model: "model", resolution: "4k", credits: 40, billingRule: "per_image" }, { model: "other", credits: 0 }];
    const next = applyOfficialPrices(current, [image], 2, [priceRowKey(image)]);
    assert.equal(next.at(-1)?.billingRule, "per_image");
    assert.equal(next.at(-1)?.credits, 20);
    assert.equal(next.find((row) => row.resolution === "4k")?.credits, 40);
    assert.throws(() => applyOfficialPrices(current, [second], 2, [priceRowKey(second)]), /模板不匹配/);
    assert.deepEqual(applyOfficialPrices(current, [second], 2, []), current);
    assert.equal(current[0].credits, 10);
});


test("default-only templates add an editable default without dropping existing tiers", () => {
    const cost: AdminModelCost = { model: "model", resolution: "720", credits: 9 };
    const next = changeModelBillingRule([cost], "model", "per_second");
    assert.equal(next.length, 2);
    assert.equal(next[0].credits, 9);
    assert.equal(next[0].resolution, "720");
    assert.equal(next[1].resolution, undefined);
    assert.equal(next[1].credits, 0);
    assert.equal(next[1].billingRule, "per_second");
});

test("JSON imports keep incompatible actual fields visible for explicit correction", () => {
    const costs = normalizeModelCosts([{ model: "model", credits: 2, billingRule: "per_second", billingMultiplier: 1.5, inputTokenCreditsPerMillion: 3 }]);
    assert.equal(costs[0].billingMultiplier, 1.5);
    assert.match(modelPricingError(costs), /清除官方账单模式、倍率和Token/);
    assert.equal(modelPricingError(changeModelBillingRule(costs, "model", "per_second")), "");
});


test("only active explicit prices must be positive and canonical duplicate tiers are rejected", () => {
    const rows: AdminModelCost[] = [{ model: "model", credits: 4, billingRule: "per_request" }, { model: "model", resolution: "720", credits: 0, billingRule: "per_request" }];
    assert.equal(modelPricingError(rows), "");
    assert.match(modelPricingError([{ ...rows[0], credits: 0 }, rows[1]]), /生效单价必须大于0/);
    assert.match(modelPricingError([{ model: "model", resolution: "720", credits: 2, billingRule: "per_image" }, { model: "model", resolution: "720P", credits: 3, billingRule: "per_image" }]), /重复/);
    assert.match(modelPricingError([{ ...rows[0], inputImageCredits: 1 }, rows[1]]), /仅视频秒数/);
});


test("explicit templates reject official prices whose rounded charge would become zero", () => {
    const image = { ...second, unit: "image", usd: .000001 };
    assert.throws(() => applyOfficialPrices(rule("per_image"), [image], .01, [priceRowKey(image)]), /模板单价换算后为0/);
    const combo = { ...second, usd: .1, inputImageUsd: .000001 };
    assert.throws(() => applyOfficialPrices(rule("per_second_plus_input_image"), [combo], .01, [priceRowKey(combo)]), /输入图片附加费换算后为0/);
});

test("generic actual billing tiers leave an optional zero default inactive but keep uniform actual settings", () => {
    const base: AdminModelCost = { model: "provider/new-video", credits: 0, billingRule: "fal_actual", billingMode: "fal_actual", billingMultiplier: 1.5 };
    const tier = { ...base, resolution: "720", credits: 3 };
    assert.equal(activePriceRow([base, tier], base.model), false);
    assert.equal(modelPricingError([base, tier]), "");
    assert.equal(modelPricingError([tier]), "");
    assert.equal(modelPricingError([{ ...base, credits: 9 }, tier]), "");
    assert.equal(base.credits, 0);
    assert.match(modelPricingError([{ ...base, billingMultiplier: undefined }, tier]), /独立倍率/);
    assert.match(modelPricingError([{ ...base, billingMode: undefined }, tier]), /独立倍率/);
    assert.equal(activePriceRow([base], base.model), true);
    assert.match(modelPricingError([base]), /生效单价/);
});

test("all five reviewed Gemini endpoints retain their positive-default fallback with actual tiers", () => {
    for (const operation of ["image-to-video", "edit", "extend", "reference-to-video", "upscale"]) {
        const base: AdminModelCost = { model: `google/gemini-omni-flash/v1.2/${operation}`, credits: 0, billingRule: "fal_actual", billingMode: "fal_actual", billingMultiplier: 1.5 };
        const tier = { ...base, resolution: "720", credits: 3 };
        assert.equal(activePriceRow([base, tier], base.model), true, operation);
        assert.match(modelPricingError([base, tier]), /生效单价/, operation);
        assert.equal(modelPricingError([{ ...base, credits: 2 }, tier]), "", operation);
        assert.equal(modelPricingError([tier]), "", operation);
    }
});

test("source video pricing sync converts the default price and preserves other prices", () => {
    const model = seedAudioVideoTranslationModel;
    const row: OfficialPriceRow = { ...second, model, usd: 0.015, billingMode: "fal_actual", billingRule: "fal_actual_source_video" };
    const dormantTier = { model, resolution: "720", credits: 32, inputImageCredits: 12 };
    const unchanged: AdminModelCost = { model: "other", credits: 20, billingRule: "per_second" };
    const current: AdminModelCost[] = [dormantTier, unchanged];
    assert.equal(officialPriceRuleError(current, row), "");
    const next = applyOfficialPrices(current, [row], 1.5, [priceRowKey(row)]);
    const actual = { billingRule: "fal_actual_source_video", billingMode: "fal_actual", billingMultiplier: 1.5 };
    assert.deepEqual(next, [
        { model, resolution: "720", credits: 32, ...actual },
        unchanged,
        { model, resolution: "", credits: 2.25, ...actual },
    ]);
    assert.deepEqual(normalizeModelCosts(JSON.parse(JSON.stringify(next))), [
        next[0], { ...unchanged, resolution: "" }, next[2],
    ]);
    assert.equal(modelPricingError(next), "");
    assert.equal(usesPriceTiers("fal_actual_source_video", true), false);
    assert.equal(activePriceRow(next, model, "720"), false);
    assert.equal(activePriceRow(next, model), true);
    assert.equal(priceUnit("fal_actual_source_video"), "点 / 源视频秒");
    assert.equal(billingRuleOptionsForModel(model).find((option) => option.value === row.billingRule)?.disabled, false);
    assert.equal(billingRuleOptionsForModel("other").find((option) => option.value === row.billingRule)?.disabled, true);
    assert.deepEqual(changeModelBillingRule(next, model, "").at(-1), { model, resolution: "", credits: 2.25, billingRule: undefined });
});

test("source video fallback rejects incompatible rules, tiers and extra costs", () => {
    const model = seedAudioVideoTranslationModel;
    const row: OfficialPriceRow = { ...second, model, usd: 0.015, billingMode: "fal_actual", billingRule: "fal_actual_source_video" };
    const current: AdminModelCost[] = [{ model, credits: 2, billingRule: "fal_actual", billingMode: "fal_actual", billingMultiplier: 2 }];
    assert.match(officialPriceRuleError(current, row), /源视频时长/);
    assert.throws(() => applyOfficialPrices(current, [row], 1.5, [priceRowKey(row)]), /源视频时长/);
    assert.match(officialPriceRuleError([], { ...row, resolution: "720" }), /源视频时长/);
    assert.match(officialPriceRuleError([], { ...row, inputTokenUsdPerMillion: 1 }), /源视频时长/);
    const valid = applyOfficialPrices([], [row], 1.5, [priceRowKey(row)]);
    assert.match(officialPriceRuleError(valid, { ...row, billingRule: undefined }), /模板不匹配/);
    assert.match(modelPricingError([{ ...valid[0], inputTokenCreditsPerMillion: 1 }]), /输入 Token/);
    assert.match(modelPricingError([{ ...valid[0], credits: 0 }]), /大于0/);
    assert.match(modelPricingError([{ ...valid[0], model: "unreviewed" }]), /尚未适配/);
});
