import assert from "node:assert/strict";
import test from "node:test";
import { geminiReferencePrompt, geminiUpscaleSource, geminiVideoInputError, geminiVideoOperation, geminiVideoSettingsContract, geminiVideoUsesSourceDuration } from "./gemini-omni-video";

const prefix = "google/gemini-omni-flash/v1.2/";
const video = { durationMs: 1000, width: 1280, height: 720 };
const input = { references: [] as unknown[], videoReferences: [video], audioReferences: [] as unknown[], firstFrame: null, lastFrame: null };
const config = { vquality: "720p", videoSeconds: "8", size: "16:9" };

test("only the four reviewed Fal endpoints enable family controls", () => {
    for (const op of ["edit", "extend", "reference-to-video", "upscale"] as const) assert.equal(geminiVideoOperation(prefix + op), op);
    assert.equal(geminiVideoOperation(prefix + "text-to-video"), undefined);
    assert.equal(geminiVideoOperation(prefix + "edit?other=true"), undefined);
    assert.equal(geminiVideoOperation(prefix + "edit", "openai"), undefined);
    assert.equal(geminiVideoUsesSourceDuration(prefix + "edit"), true);
    assert.equal(geminiVideoUsesSourceDuration(prefix + "upscale"), true);
    assert.equal(geminiVideoUsesSourceDuration(prefix + "extend"), false);
    assert.equal(geminiVideoSettingsContract("edit").bindings?.duration, undefined);
    assert.equal(geminiVideoSettingsContract("upscale").bindings?.duration, undefined);
    assert.equal(geminiVideoSettingsContract("extend").bindings?.duration?.max, 10);
    assert.equal(geminiVideoSettingsContract("reference-to-video").bindings?.duration?.max, 15);
    assert.equal(geminiVideoSettingsContract("upscale").bindings?.resolution?.default, "1080p");
});

test("edit accepts sub-three-second video, checks 15-second cap and unsupported media", () => {
    assert.equal(geminiVideoInputError("edit", config, input, "编辑"), "");
    assert.equal(geminiVideoInputError("edit", config, { ...input, videoReferences: [{ ...video, durationMs: 15000 }] }, "编辑"), "");
    assert.match(geminiVideoInputError("edit", config, { ...input, videoReferences: [{ ...video, durationMs: 15001 }] }, "编辑"), /15秒/);
    assert.match(geminiVideoInputError("edit", config, { ...input, videoReferences: [] }, "编辑"), /一段原视频/);
    assert.match(geminiVideoInputError("edit", config, { ...input, references: [{}] }, "编辑"), /不支持参考图片/);
    assert.match(geminiVideoInputError("edit", config, { ...input, audioReferences: [{}] }, "编辑"), /参考音频/);
    assert.match(geminiVideoInputError("edit", config, { ...input, firstFrame: {} }, "编辑"), /首尾帧/);
    assert.match(geminiVideoInputError("edit", config, input, " "), /提示词/);
    assert.match(geminiVideoInputError("edit", config, input, "字".repeat(20001)), /20000/);
});

test("extend limits generated duration and never caps source duration", () => {
    const longInput = { ...input, videoReferences: [{ ...video, durationMs: 120000 }] };
    for (const seconds of ["3", "8", "10"]) assert.equal(geminiVideoInputError("extend", { ...config, videoSeconds: seconds }, longInput, "继续"), "");
    for (const seconds of ["2", "11", "3.5"]) assert.match(geminiVideoInputError("extend", { ...config, videoSeconds: seconds }, longInput, "继续"), /3～10秒/);
    assert.match(geminiVideoInputError("extend", config, { ...input, videoReferences: [{ ...video, durationMs: undefined }] }, "继续"), /无法读取/);
});

test("reference generation accepts independent image/video limits and ordered prompt markers", () => {
    const references = Array.from({ length: 10 }, () => ({}));
    const videoReferences = Array.from({ length: 3 }, () => ({ ...video, durationMs: 15000 }));
    const full = { ...input, references, videoReferences };
    const prompt = geminiReferencePrompt("使用图片1、@图片10和视频3");
    assert.equal(prompt, "使用<IMAGE_REF_0>、<IMAGE_REF_9>和<VIDEO_REF_2>");
    assert.equal(geminiVideoInputError("reference-to-video", { ...config, videoSeconds: "15" }, full, prompt), "");
    assert.equal(geminiVideoInputError("reference-to-video", config, { ...input, references: [{}], videoReferences: [] }, "图片"), "");
    assert.match(geminiVideoInputError("reference-to-video", config, { ...input, videoReferences: [] }, "描述"), /至少/);
    assert.match(geminiVideoInputError("reference-to-video", config, { ...full, references: [...references, {}] }, "描述"), /最多/);
    assert.match(geminiVideoInputError("reference-to-video", config, { ...full, videoReferences: [...videoReferences, video] }, "描述"), /最多/);
    assert.match(geminiVideoInputError("reference-to-video", config, full, "<IMAGE_REF_10>"), /引用超出/);
    assert.match(geminiVideoInputError("reference-to-video", config, full, "<VIDEO_REF_3>"), /引用超出/);
    assert.match(geminiVideoInputError("reference-to-video", { ...config, size: "1:1" }, full, "描述"), /16:9或9:16/);
    assert.match(geminiVideoInputError("reference-to-video", { ...config, videoSeconds: "16" }, full, "描述"), /3～15秒/);
});

test("upscale needs no prompt and only enables the five reviewed standard-dimension combinations", () => {
    for (const [width, height, target] of [[640, 360, "720"], [360, 640, "1080p"], [1280, 720, "1080p"], [720, 1280, "4k"], [1920, 1080, "4K"]] as const) {
        assert.equal(geminiVideoInputError("upscale", { ...config, vquality: target }, { ...input, videoReferences: [{ durationMs: 1000, width, height }] }, ""), "");
    }
    for (const [width, height, target] of [[640, 360, "4k"], [1280, 720, "720p"], [1920, 1080, "720p"], [1024, 576, "1080p"]] as const) {
        assert.match(geminiVideoInputError("upscale", { ...config, vquality: target }, { ...input, videoReferences: [{ durationMs: 1000, width, height }] }), /超分组合/);
    }
    assert.equal(geminiUpscaleSource(360, 640), 360);
    assert.equal(geminiUpscaleSource(641, 360), undefined);
});
