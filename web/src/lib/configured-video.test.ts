import assert from "node:assert/strict";
import test from "node:test";
import axios from "axios";
import { requestCreditCost } from "@/constant/credits";
import { createVideoGenerationTask } from "@/services/api/video";
import { defaultConfig, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { MediaContract, ConfiguredVideoMode } from "./openrouter-catalog";
import { configuredVideoContract, configuredVideoInputDurations, mediaContractReferenceError, splitVideoSource } from "./media-contract";

const model = "publisher/generic-video";
const clip = { id: "source", name: "Source.mp4", type: "video/mp4", url: "https://example.test/source.mp4", durationMs: 5200, bytes: 18_000_000 };
const reference = { ...clip, id: "reference", name: "Reference.mp4", url: "https://example.test/reference.mp4", durationMs: 3300 };

function contract(mode: ConfiguredVideoMode): MediaContract {
    return {
        version: 1, status: "ready", capability: "video", mode, videoTotalSeconds: 20,
        bindings: {
            prompt: { name: "prompt", type: "string", required: true },
            duration: { name: "duration", type: "integer", values: [3, 5, 8], default: 5 },
            resolution: { name: "resolution", type: "string", values: ["480p", "720p"], default: "720p" },
            images: { name: "reference_image_urls", type: "array", maxItems: 2 },
            videos: { name: "reference_video_urls", type: "array", maxItems: 2 },
            ...(mode === "reference_video" ? {} : { source_video: { name: "video_url", type: "string", required: true } }),
        },
        mediaLimits: { source_video: { maxSeconds: 12, maxBytes: 20_000_000 } },
    };
}

test("source roles stay distinct from references and respect source or aggregate limits", () => {
    const metadata = { generation_contract: contract("edit_video") };
    const configured = configuredVideoContract(metadata);
    assert.equal(splitVideoSource(configured, [clip]).sourceVideo, clip);
    assert.equal(splitVideoSource(configured, [reference, clip]).sourceVideo, undefined);
    const split = splitVideoSource(configured, [reference, clip], "source");
    assert.deepEqual(split, { sourceVideo: clip, videoReferences: [reference] });
    const input = { ...split, references: [], audioReferences: [] };
    assert.equal(mediaContractReferenceError(metadata, input), "");
    assert.match(mediaContractReferenceError(metadata, { ...input, sourceVideo: undefined }), /原视频/);
    assert.match(mediaContractReferenceError(metadata, { ...input, sourceVideo: { ...clip, bytes: 20_000_001 } }), /20 MB/);
    assert.match(mediaContractReferenceError(metadata, { ...input, videoReferences: [{ ...reference, durationMs: 15_000 }] }), /合计不能超过 20 秒/);
    assert.equal(mediaContractReferenceError({ generation_contract: contract("reference_video") }, { ...input, videoReferences: [], sourceVideo: undefined }), "");
});

test("precharge previews measure input and output separately and defer unknown durations", () => {
    const modelCosts = [{ model, billingMode: "fal_actual" as const, billingRule: "fal_actual" as const, resolution: "720p", credits: 10, inputVideoCreditsPerSecond: 5 }];
    const common = { model, modelCosts, channelMode: "remote", resolution: "720p", sourceVideoSeconds: 5.2, inputVideoDurationsMs: configuredVideoInputDurations(clip, [reference]) };
    assert.equal(requestCreditCost({ ...common, seconds: 8, videoPolicy: contract("edit_video") }), 94.5);
    assert.equal(requestCreditCost({ ...common, seconds: 3, videoPolicy: contract("extend_video") }), 72.5);
    assert.equal(requestCreditCost({ ...common, seconds: 5, inputVideoDurationsMs: [3300], videoPolicy: contract("reference_video") }), 66.5);
    assert.equal(requestCreditCost({ ...common, seconds: 5, inputVideoDurationsMs: [undefined], videoPolicy: contract("reference_video") }), null);
    assert.equal(requestCreditCost({ ...common, sourceVideoSeconds: undefined, seconds: 3, videoPolicy: contract("extend_video") }), null);
});

test("all three modes submit through Fal with a separately named original video", async () => {
    const requestConfig = (mode: ConfiguredVideoMode): AiConfig => ({
        ...defaultConfig, channelMode: "remote", model, videoModel: model, videoChannelId: "fal-fixture", activeChannelId: "fal-fixture", videoSeconds: "3", vquality: "720",
        publicChannels: [{ id: "fal-fixture", protocol: "fal", models: [model], modelMetadata: { [model]: { generation_contract: contract(mode) } } }],
    });
    const adapter = axios.defaults.adapter;
    const { token, hydrateUser } = useUserStore.getState();
    const requests: FormData[] = [];
    useUserStore.setState({ token: "fixture-token", hydrateUser: async () => {} });
    axios.defaults.adapter = async (config) => {
        assert.equal(config.url, "/api/v1/videos");
        assert.equal(config.headers.get("X-Model-Channel-ID"), "fal-fixture");
        assert.ok(config.data instanceof FormData);
        requests.push(config.data);
        return { data: { code: 0, data: { id: "fixture-task", status: "queued" } }, status: 200, statusText: "OK", headers: {}, config };
    };
    try {
        await createVideoGenerationTask(requestConfig("reference_video"), "Follow the reference", { videoReferences: [reference] });
        await createVideoGenerationTask(requestConfig("edit_video"), "Change the shirt", { videoReferences: [reference], sourceVideo: clip });
        await createVideoGenerationTask(requestConfig("extend_video"), "Continue the scene", { sourceVideo: clip });
        assert.deepEqual(requests.map((body) => ({ source: body.get("source_video"), refs: body.getAll("video_reference[]"), seconds: body.get("seconds"), quality: body.get("resolution_name") })), [
            { source: null, refs: [reference.url], seconds: "3", quality: "720p" },
            { source: clip.url, refs: [reference.url], seconds: null, quality: "720p" },
            { source: clip.url, refs: [], seconds: "3", quality: "720p" },
        ]);
    } finally {
        axios.defaults.adapter = adapter;
        useUserStore.setState({ token, hydrateUser });
    }
});
