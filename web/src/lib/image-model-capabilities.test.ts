import assert from "node:assert/strict";
import test from "node:test";
import { normalizeNanoBanana21ImageConfig } from "./image-model-capabilities";

test("Nano Banana 2.1 forces the image API and permits only its image output formats", () => {
    const config = { model: "google/nano-banana-2.1/edit", apiMode: "responses", imageOutputFormat: "svg", count: "1", quality: "high" };
    assert.deepEqual(normalizeNanoBanana21ImageConfig(config, "fal"), { ...config, apiMode: "images", imageOutputFormat: "" });
    for (const format of ["", "png", "jpeg", "webp"]) assert.equal(normalizeNanoBanana21ImageConfig({ ...config, imageOutputFormat: format }, "fal").imageOutputFormat, format);
    assert.equal(normalizeNanoBanana21ImageConfig({ ...config, apiMode: "chat", imageOutputFormat: "gif" }, "fal").apiMode, "images");
    assert.equal(normalizeNanoBanana21ImageConfig(config, "openai"), config);
    const other = { ...config, model: "fal-ai/nano-banana-pro/edit" };
    assert.equal(normalizeNanoBanana21ImageConfig(other, "fal"), other);
});
