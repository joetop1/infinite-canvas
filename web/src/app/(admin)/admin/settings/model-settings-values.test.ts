import assert from "node:assert/strict";
import { describe, it } from "node:test";
import type { AdminModelChannel, AdminModelCost } from "@/services/api/admin";
import { buildModelSettingsRows } from "./components/model-settings-list";
import { replaceSavedModelPrices, withPublishedModel, withSavedModelChannel } from "./model-settings-values";

const model = "google/nano-banana-3/upsample";
const existingModel = "alibaba/wan-3.0/reference-to-video";
const channel: AdminModelChannel = {
    id: "fal", protocol: "fal", name: "fal.ai", baseUrl: "https://fal.run", apiKey: "",
    enabled: true, strictContracts: true, models: [model, existingModel], weight: 1, timeout: 600, remark: "",
    modelCapabilities: { [model]: "image", [existingModel]: "video" },
};

describe("model settings edits", () => {
    it("replaces the chosen endpoint price rows while preserving other prices and billing rules", () => {
        const legacy: AdminModelCost[] = [
            { model: existingModel, resolution: "720", credits: 15, billingRule: "per_second" },
            { model: "other/video", resolution: "720", credits: 12, billingRule: "fal_actual", billingMode: "fal_actual", billingMultiplier: 1.5 },
            { model: "other/image", credits: 8, billingRule: "per_image" },
        ];
        const next = { model, credits: 9.19, billingRule: "per_request" } satisfies AdminModelCost;
        const rows = replaceSavedModelPrices([legacy[0], { model, credits: 0 }, ...legacy.slice(1)], model, [next]);
        assert.deepEqual(rows, [legacy[0], next, ...legacy.slice(1)]);
        assert.deepEqual(rows.filter((rate) => rate.model !== model), legacy);
    });

    it("materializes open models before removing one and prevents reopening all via an empty list", () => {
        assert.deepEqual(withPublishedModel([], [model, existingModel], model, true), []);
        assert.deepEqual(withPublishedModel([], [model, existingModel], model, false), [existingModel]);
        assert.equal(withPublishedModel([model], [model, existingModel], model, false), null);
        const rows = buildModelSettingsRows([channel], [], [], []);
        assert.ok(rows.every((row) => row.published));
    });

    it("carries a saved description back without overwriting other fields in the current draft", () => {
        const contract = { version: 1, status: "syncing" as const, capability: "image" };
        const draft = { ...channel, modelMetadata: { [model]: { description: "Original", generation_contract: contract }, [existingModel]: { description: "Existing" } } };
        const saved = { ...channel, modelMetadata: { [model]: { description: "图片放大", description_original: "Original" } } };
        const edit = { id: channel.id, description: { original: "Original", translated: "图片放大" } };
        const merged = withSavedModelChannel(draft, saved, model, edit);
        assert.deepEqual(merged.modelMetadata?.[model], { ...saved.modelMetadata[model], generation_contract: contract });
        assert.equal(merged.modelMetadata?.[existingModel], draft.modelMetadata[existingModel]);
        assert.equal(merged.modelCapabilities, draft.modelCapabilities);
    });
});
