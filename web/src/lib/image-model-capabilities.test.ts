import assert from "node:assert/strict";
import test from "node:test";
import { imageModelCapabilityError, imageModelPickerTags, imageUpscaleResolution, normalizeNanoBanana21ImageConfig } from "./image-model-capabilities";

import type { ProviderModelMetadata } from "./openrouter-catalog";

test("Nano Banana 2.1 forces the image API and permits only its image output formats", () => {
    const config = { model: "google/nano-banana-2.1/edit", apiMode: "responses", imageOutputFormat: "svg", count: "1", quality: "high" };
    assert.deepEqual(normalizeNanoBanana21ImageConfig(config, "fal"), { ...config, apiMode: "images", imageOutputFormat: "" });
    for (const format of ["", "png", "jpeg", "webp"]) assert.equal(normalizeNanoBanana21ImageConfig({ ...config, imageOutputFormat: format }, "fal").imageOutputFormat, format);
    assert.equal(normalizeNanoBanana21ImageConfig({ ...config, apiMode: "chat", imageOutputFormat: "gif" }, "fal").apiMode, "images");
    assert.equal(normalizeNanoBanana21ImageConfig(config, "openai"), config);
    const other = { ...config, model: "fal-ai/nano-banana-pro/edit" };
    assert.equal(normalizeNanoBanana21ImageConfig(other, "fal"), other);
});

test("an approved upscaler uses the configured output choices and requires source images", () => {
    const metadata: ProviderModelMetadata = {
        generation_contract: {
            version: 1,
            status: "ready",
            mode: "image_upscale",
            bindings: {
                images: { name: "image_urls", type: "array", required: true, maxItems: 2 },
                resolution: { name: "resolution", type: "string", values: ["2K", "8K"], default: "2K" },
            },
        },
    };
    assert.equal(imageUpscaleResolution(metadata, "8k"), "8K");
    assert.equal(imageUpscaleResolution(metadata, "4K"), "2K");
    assert.equal(imageUpscaleResolution(metadata, "medium"), "2K");
    assert.equal(imageUpscaleResolution({}), undefined);
    assert.deepEqual(imageModelPickerTags(metadata), ["图片放大", "2K / 8K", "最多 2 张原图"]);
    assert.match(imageModelCapabilityError(metadata), /需要参考图片/);
    assert.match(imageModelCapabilityError(metadata, { hasReferences: true, referenceCount: 3 }), /最多支持 2 张/);
    assert.match(imageModelCapabilityError(metadata, { hasReferences: true, panorama: true }), /原图比例/);
    assert.equal(imageModelCapabilityError(metadata, { hasReferences: true, referenceCount: 1 }), "");
    assert.equal(imageModelCapabilityError(metadata, { allowMissingUpscaleInput: true }), "");
    assert.match(imageModelCapabilityError(metadata, { allowMissingUpscaleInput: true, panorama: true }), /原图比例/);
    assert.match(imageModelCapabilityError({
        generation_contract: { ...metadata.generation_contract!, mode: undefined },
    }, { allowMissingUpscaleInput: true }), /需要参考图片/);
});
