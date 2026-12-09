import assert from "node:assert/strict";
import test from "node:test";
import { nativeImageContract, nativeImageInputError, nativeImageRequestFields } from "./native-image";
import { imageModelCapabilityError, imageModelPickerTags } from "./image-model-capabilities";
import type { MediaContract, NativeImageMode } from "./openrouter-catalog";
import { buildNodeGenerationContext } from "@/app/(user)/canvas/components/canvas-node-generation";
import { CanvasNodeType, type CanvasNodeData } from "@/app/(user)/canvas/types";
import { createCanvasImageTask } from "@/services/api/image";
import { defaultConfig, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

const ready = (mode: NativeImageMode, bindings: MediaContract["bindings"]): MediaContract => ({
    version: 1, status: "ready", capability: "image", mode,
    bindings: { resolution: { name: "resolution", type: "string", values: ["2K", "4K"], default: "2K" }, ...bindings },
});

test("native image editing is selectable before upload and only sends approved fields", () => {
    const metadata = { generation_contract: ready("image_edit", {
        prompt: { name: "prompt", type: "string", required: true },
        images: { name: "image_urls", type: "array", required: true, maxItems: 3 },
        aspect_ratio: { name: "aspect_ratio", type: "string", values: ["1:1", "16:9"] },
        output_format: { name: "output_format", type: "string", values: ["png", "webp"], default: "png" },
    }) };
    const contract = nativeImageContract(metadata)!;
    assert.equal(imageModelCapabilityError(metadata, { forModelPicker: true }), "");
    assert.match(imageModelCapabilityError(metadata, { forModelPicker: true, panorama: true }), /普通图片节点/);
    assert.ok(imageModelPickerTags(metadata).includes("图片编辑"));
    assert.match(nativeImageInputError(contract, { imageCount: 0, prompt: "Change colors" }), /参考图/);
    assert.match(nativeImageInputError(contract, { imageCount: 4, prompt: "Change colors" }), /最多支持 3 张/);
    assert.match(nativeImageInputError(contract, { imageCount: 1, prompt: " " }), /提示词/);
    assert.equal(nativeImageInputError(contract, { imageCount: 1, prompt: "Change colors" }), "");
    assert.deepEqual(nativeImageRequestFields(contract, { quality: "4k", imageAspectRatio: "16:9", imageOutputFormat: "gif", imageTarget: "ignored" }, " Change colors "),
        { prompt: "Change colors", resolution_name: "4K", aspect_ratio: "16:9", output_format: "png" });
    assert.equal(nativeImageContract({ generation_contract: { ...metadata.generation_contract, status: "syncing" } }), undefined);
});

test("dense perception accepts a blank prompt and passes target only with instance segmentation", () => {
    const contract = nativeImageContract({ generation_contract: ready("dense_perception", {
        prompt: { name: "prompt", type: "string" },
        images: { name: "image_url", type: "string", required: true },
        task: { name: "task", type: "string", values: ["instance_segmentation", "metric_depth"], default: "metric_depth", required: true },
        target: { name: "target", type: "string" },
    }) })!;
    assert.equal(nativeImageInputError(contract, { imageCount: 1 }), "");
    assert.deepEqual(nativeImageRequestFields(contract, { imageTarget: "dog" }, ""), { image_task: "metric_depth", resolution_name: "2K" });
    assert.deepEqual(nativeImageRequestFields(contract, { imageTask: "instance_segmentation", imageTarget: " dog " }, "Find the dog"),
        { prompt: "Find the dog", image_task: "instance_segmentation", image_target: "dog", resolution_name: "2K" });
});

test("video-to-image requires one bounded video even when a Canvas composer has no video mention", () => {
    const contract = nativeImageContract({ generation_contract: {
        ...ready("video_to_image", { prompt: { name: "prompt", type: "string", required: true }, videos: { name: "video_url", type: "string", required: true } }),
        mediaLimits: { videos: { maxItems: 1, maxBytes: 15_000_000 } },
    } })!;
    const base = { position: { x: 0, y: 0 }, width: 220, height: 180 };
    const nodes: CanvasNodeData[] = [
        { ...base, id: "settings", title: "Settings", type: CanvasNodeType.Config, metadata: { generationMode: "image", composerContent: "Show the ending" } },
        { ...base, id: "clip", title: "Clip", type: CanvasNodeType.Video, metadata: { content: "/files/clip.mp4", mimeType: "video/mp4", bytes: 15_000_000 } },
    ];
    const connections = [{ id: "input", fromNodeId: "clip", toNodeId: "settings" }];
    const rawPrompt = "Show the ending";
    const legacy = buildNodeGenerationContext("settings", nodes, connections, rawPrompt);
    assert.equal(legacy.referenceVideos.length, 0);
    const native = buildNodeGenerationContext("settings", nodes, connections, rawPrompt, false, true);
    const input = { prompt: native.prompt, imageCount: native.referenceImages.length, videos: native.referenceVideos };
    assert.equal(nativeImageInputError(contract, input), "");
    assert.match(nativeImageInputError(contract, { ...input, imageCount: 1 }), /移除参考图/);
    assert.match(nativeImageInputError(contract, { ...input, videos: [] }), /原视频/);
    assert.match(nativeImageInputError(contract, { ...input, videos: [{ ...input.videos[0], bytes: 15_000_001 }] }), /15 MB/);
});

test("the task API submits native image and video inputs through the selected Fal channel", async () => {
    const model = "publisher/test-endpoint";
    const requestConfig = (generation_contract: MediaContract): AiConfig => ({
        ...defaultConfig, channelMode: "remote", model, imageModel: model, imageChannelId: "fal-fixture", activeChannelId: "fal-fixture", count: "7",
        publicChannels: [{ id: "fal-fixture", protocol: "fal", models: [model], modelMetadata: { [model]: { generation_contract } } }],
    });
    const requests: Array<{ endpoint: string; source: string; request: Record<string, unknown> }> = [];
    const fetchBefore = globalThis.fetch;
    const readerBefore = Object.getOwnPropertyDescriptor(globalThis, "FileReader");
    const { token: tokenBefore, hydrateUser } = useUserStore.getState();
    useUserStore.setState({ token: "fixture-token", hydrateUser: async () => {} });
    globalThis.fetch = (async (resource: string, options?: RequestInit) => {
        if (resource === "/media-fixture.mp4") return new Response(new Uint8Array([1, 2, 3]), { headers: { "Content-Type": "video/mp4" } });
        assert.equal(resource, "/api/v1/canvas/image-tasks");
        assert.equal(new Headers(options?.headers).get("X-Model-Channel-ID"), "fal-fixture");
        requests.push(JSON.parse(String(options?.body)));
        return Response.json({ code: 0, data: { id: "fixture-task", status: "queued" } });
    }) as typeof fetch;
    Object.defineProperty(globalThis, "FileReader", { configurable: true, value: class {
        result = "";
        onload?: () => void;
        async readAsDataURL(file: File) {
            this.result = `data:${file.type};base64,${Buffer.from(await file.arrayBuffer()).toString("base64")}`;
            this.onload?.();
        }
    } });
    try {
        const png = "data:image/png;base64,AQID";
        const image = { id: "image", name: "image.png", type: "image/png", dataUrl: png };
        const edit = requestConfig(ready("image_edit", { prompt: { name: "prompt", type: "string", required: true }, images: { name: "image_urls", type: "array", maxItems: 2 } }));
        await createCanvasImageTask({ ...edit, quality: "4K" }, "Edit the colors", [image], { source: "image-workbench" });
        const dense = requestConfig(ready("dense_perception", { images: { name: "image_url", type: "string" }, task: { name: "task", type: "string", default: "metric_depth", values: ["metric_depth"] } }));
        await createCanvasImageTask(dense, "", [image]);
        const video = requestConfig({ ...ready("video_to_image", { prompt: { name: "prompt", type: "string", required: true }, videos: { name: "video_url", type: "string", required: true } }), mediaLimits: { videos: { maxBytes: 15_000_000 } } });
        await createCanvasImageTask(video, "Show the final moment", [], { video: { id: "video", name: "clip.mp4", type: "video/mp4", url: "/media-fixture.mp4" } });
        assert.deepEqual(requests.map(({ endpoint, source, request }) => ({ endpoint, source, request })), [
            { endpoint: "/images/edits", source: "image-workbench", request: { model, prompt: "Edit the colors", resolution_name: "4K", image: [png] } },
            { endpoint: "/images/edits", source: "canvas", request: { model, image_task: "metric_depth", resolution_name: "2K", image: [png] } },
            { endpoint: "/images/edits", source: "canvas", request: { model, prompt: "Show the final moment", resolution_name: "2K", video_url: "data:video/mp4;base64,AQID" } },
        ]);
    } finally {
        globalThis.fetch = fetchBefore;
        useUserStore.setState({ token: tokenBefore, hydrateUser });
        if (readerBefore) Object.defineProperty(globalThis, "FileReader", readerBefore);
        else Reflect.deleteProperty(globalThis, "FileReader");
    }
});
