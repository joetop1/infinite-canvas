import assert from "node:assert/strict";
import test from "node:test";
import { falDirectProtocol } from "@/services/api/protocols/fal";
import { isSeedAudioTranslationVideo, isSeedAudioVideoTranslation, seedAudioTranslationInputError, seedAudioTranslationLanguages, seedAudioTranslationMaxBytes, seedAudioTranslationRequest, seedAudioVideoTranslationModel } from "./seed-audio-video-translation";

const url = "https://example.com/source.mp4";
const sample = { id: "source", name: "source.mp4", type: "video/mp4", url, bytes: 2000, durationMs: 27000, width: 1280, height: 720 };
const input = { videoReferences: [sample], references: [], audioReferences: [] };

test("the reviewed Fal translation request uses only the source and chosen language", () => {
    assert.equal(isSeedAudioVideoTranslation(seedAudioVideoTranslationModel), true);
    assert.equal(isSeedAudioVideoTranslation(seedAudioVideoTranslationModel, "openai"), false);
    assert.equal(isSeedAudioVideoTranslation(`${seedAudioVideoTranslationModel}?target_language=en`), false);
    assert.equal(new Set(seedAudioTranslationLanguages.map(({ value }) => value)).size, 30);
    assert.deepEqual(seedAudioTranslationRequest(url, "pt-BR"), { model: seedAudioVideoTranslationModel, "video_reference[]": [url], target_language: "pt-BR" });
    assert.throws(() => seedAudioTranslationRequest(url, "pt-br"), /请选择目标语言/);
});

test("source constraints reject unsupported inputs and accept known duration boundaries", () => {
    assert.equal(seedAudioTranslationInputError("fr", input), "");
    assert.match(seedAudioTranslationInputError("fr", { ...input, videoReferences: [] }), /一段原视频/);
    assert.match(seedAudioTranslationInputError("fr", { ...input, firstFrame: {} }), /首尾帧/);
    assert.equal(isSeedAudioTranslationVideo({ type: "", name: "sample.MOV" }), true);
    assert.equal(isSeedAudioTranslationVideo({ type: "video/webm", name: "sample.mp4" }), false);
    assert.match(seedAudioTranslationInputError("fr", { ...input, videoReferences: [{ ...sample, type: "video/webm" }] }), /MP4 或 MOV/);
    assert.match(seedAudioTranslationInputError("fr", { ...input, videoReferences: [{ ...sample, bytes: seedAudioTranslationMaxBytes + 1 }] }), /200 MB/);
    for (const durationMs of [4000, 360000, undefined]) {
        assert.equal(seedAudioTranslationInputError("fr", { ...input, videoReferences: [{ ...sample, durationMs }] }), "");
    }
    for (const durationMs of [3999, 360001]) {
        assert.match(seedAudioTranslationInputError("fr", { ...input, videoReferences: [{ ...sample, durationMs }] }), /4–360 秒/);
    }
});

test("Fal video polling accepts the translated video beside other artifacts", () => {
    const task = falDirectProtocol.readVideoPoll({ video: { url }, audio: { url: "https://example.com/translated.mp3" }, subtitles: { url: "https://example.com/translated.srt" } }, "request-id", seedAudioVideoTranslationModel);
    assert.equal(task.status, "completed");
    assert.equal(task.video_url, url);
});
