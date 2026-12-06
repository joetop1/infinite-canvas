import assert from "node:assert/strict";
import test from "node:test";
import { applyOfficialPrices, currentModelPrice, priceCredits, priceRowKey } from "./official-price-sync";
import type { OfficialPriceRow } from "@/services/api/admin";
const row: OfficialPriceRow = { model: "wan", resolution: "720", usd: 0.1, unit: "seconds", canApply: true, source: "https://fal.ai/models/wan" };

test("markup converts per-second cost without multiplying five-second totals", () => {
    assert.equal(priceCredits(0.05, 1.5), 7.5);
    assert.equal(priceCredits(0.1, 1.5), 15);
    assert.equal(priceCredits(0.2, 1.5), 30);
    assert.equal(priceCredits(0.1, 2), 20);
    assert.equal(priceCredits(0.2205, 1.5), 33.08);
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
