import assert from "node:assert/strict";
import test from "node:test";
import type { AdminPublicModelChannelSettings } from "@/services/api/admin";
import { buildModelCatalog, filterModelCatalog } from "./catalog";
const fixture = () =>
    ({
        availableModels: [],
        modelCosts: [],
        channels: [{ id: "a", name: "主渠道", protocol: "openai", enabled: true, models: ["movie", "picture", "speech"], modelCapabilities: { movie: "video", picture: "image", speech: "audio" } }],
    }) as unknown as AdminPublicModelChannelSettings;

test("only published models from enabled channels, with separate channel entries", () => {
    const s = fixture();
    s.availableModels = ["movie"];
    s.channels.push({ ...s.channels[0], id: "b" }, { ...s.channels[0], id: "off", enabled: false });
    const rows = buildModelCatalog(s);
    assert.equal(rows?.length, 2);
    assert.equal(new Set(rows.map((row) => row.key)).size, 2);
    assert.equal(
        rows.every((row) => row.id === "movie"),
        true,
    );
    s.channels = [];
    assert.deepEqual(buildModelCatalog(s), []);
});

test("billing uses last default, first normalized video tier, explicit zero and unknown prices", () => {
    const s = fixture();
    s.modelCosts = [
        { model: "movie", credits: 12 },
        { model: "movie", credits: 13 },
        { model: "movie", resolution: "768p", credits: 15 },
        { model: "movie", resolution: "768P", credits: 99 },
        { model: "picture", resolution: "4K", credits: 45 },
        { model: "speech", credits: 0 },
    ];
    const rows = buildModelCatalog(s);
    assert.deepEqual(rows.find((row) => row.id === "movie")?.prices, [
        { label: "默认", credits: 13 },
        { label: "768p", credits: 15 },
    ]);
    assert.deepEqual(rows.find((row) => row.id === "picture")?.prices, [{ label: "默认", credits: null }]);
    assert.equal(rows.find((row) => row.id === "speech")?.prices[0].credits, 0);
});

test("pending/syncing remain distinct and search combines category, channel and status", () => {
    const s = fixture();
    s.channels[0].modelMetadata = { movie: { name: "Vendor: Demo Film", generation_contract: { version: 1, status: "unadapted", reason: "等待适配" } }, picture: { generation_contract: { version: 1, status: "syncing" } } };
    const rows = buildModelCatalog(s);
    assert.equal(rows.find((row) => row.id === "picture")?.status, "syncing");
    const filtered = filterModelCatalog(rows, { keyword: " DEMO ", category: "video", channel: "a", status: "pending" });
    assert.deepEqual(
        filtered.map((row) => row.id),
        ["movie"],
    );
    assert.equal(filtered[0].reason, "等待适配");
    assert.deepEqual(filterModelCatalog(rows, { keyword: "missing", category: "all", channel: "all", status: "all" }), []);
});

test("official display fields survive pending status and are searchable", () => {
    const s = fixture();
    s.channels[0].modelMetadata = {
        movie: { name: "Demo Cinema", description: "Precise motion control", thumbnail_url: "https://example.com/cover.jpg", tags: ["cinematic", "fast", "fast"], category: "image-to-video", generation_contract: { version: 1, status: "unadapted" } },
        picture: { thumbnail_url: "javascript:alert(1)" },
    };
    const rows = buildModelCatalog(s);
    const row = rows.find((item) => item.id === "movie")!;
    assert.equal(row.name, "Demo Cinema");
    assert.equal(row.type, "图生视频");
    assert.equal(row.description, "Precise motion control");
    assert.equal(row.thumbnail, "https://example.com/cover.jpg");
    assert.deepEqual(row.tags, ["cinematic", "fast"]);
    assert.equal(rows.find((item) => item.id === "picture")!.thumbnail, "");
    assert.deepEqual(
        filterModelCatalog(rows, { keyword: "cinematic", category: "all", channel: "all", status: "all" }).map((item) => item.id),
        ["movie"],
    );
});

test("combines maker, media type, function and serving channel for image upscaling", () => {
    const settings = fixture();
    const upscale = "google/nano-banana-3/upsample";
    const edit = "google/nano-banana-3/edit";
    const video = "fal-ai/kling-video/v3/pro/image-to-video";
    settings.channels = [
        { ...settings.channels[0], id: "fal", name: "Fal", protocol: "fal", models: [upscale, edit, video], modelCapabilities: { [upscale]: "image", [edit]: "image", [video]: "video" }, modelMetadata: { [upscale]: { category: "image-to-image" } } },
        { ...settings.channels[0], id: "proxy", name: "MainAPIs", models: [upscale], modelCapabilities: { [upscale]: "image" } },
    ];
    const models = buildModelCatalog(settings);
    const filters = { keyword: "", category: "image", vendor: "Google", feature: "图片放大", channel: "fal", status: "all" };
    const [model] = filterModelCatalog(models, filters);
    assert.equal(model.id, upscale);
    assert.equal(model.vendor, "Google");
    assert.equal(model.channel, "Fal");
    assert.equal(filterModelCatalog(models, filters).length, 1);
    assert.equal(filterModelCatalog(models, { ...filters, category: "video" }).length, 0);
    assert.equal(filterModelCatalog(models, { ...filters, keyword: "图片放大", channel: "all" }).length, 2);
    assert.equal(filterModelCatalog(models, { ...filters, vendor: "Fal" }).length, 0);
    assert.equal(models.find((item) => item.id === video)?.vendor, "可灵");
});

test("catalog keeps each video resolution and its input-image fee together", () => {
    const s = fixture();
    s.modelCosts = [{ model: "movie", credits: 4.5, inputImageCredits: 1.5 }, { model: "movie", resolution: "480", credits: 3, inputImageCredits: 1.5 }, { model: "movie", resolution: "720", credits: 4.5, inputImageCredits: 1.5 }];
    assert.deepEqual(buildModelCatalog(s).find((row) => row.id === "movie")?.prices, [{ label: "默认", credits: 4.5, inputImageCredits: 1.5 }, { label: "480", credits: 3, inputImageCredits: 1.5 }, { label: "720", credits: 4.5, inputImageCredits: 1.5 }]);
});

test("catalog describes actual billing with the saved factor and input-token reference", () => {
    const s = fixture();
    s.modelCosts = [{ model: "movie", resolution: "720", credits: 15, billingMode: "fal_actual", billingMultiplier: 1.5, inputTokenCreditsPerMillion: 300 }];
    const model = buildModelCatalog(s).find((item) => item.id === "movie")!;
    assert.equal(model.billingMode, "fal_actual");
    assert.equal(model.billingMultiplier, 1.5);
    assert.equal(model.inputTokenCreditsPerMillion, 300);
    assert.deepEqual(model.prices, [{ label: "默认", credits: null }, { label: "720", credits: 15 }]);
});

test("catalog displays explicit billing units and only the effective price tiers", () => {
    const s = fixture();
    s.modelCosts = [
        { model: "movie", billingRule: "per_request", credits: 10 },
        { model: "movie", billingRule: "per_request", resolution: "720p", credits: 50 },
        { model: "picture", billingRule: "per_image", credits: 5 },
        { model: "picture", billingRule: "per_image", resolution: "4k", credits: 25 },
    ];
    const rows = buildModelCatalog(s);
    const movie = rows.find((row) => row.id === "movie")!;
    const picture = rows.find((row) => row.id === "picture")!;
    assert.equal(movie.priceUnit, "点 / 次");
    assert.deepEqual(movie.prices, [{ label: "默认", credits: 10 }]);
    assert.equal(picture.priceUnit, "点 / 张");
    assert.deepEqual(picture.prices, [{ label: "默认", credits: 5 }, { label: "4k", credits: 25 }]);

    s.modelCosts = [
        { model: "movie", billingRule: "per_second_plus_input_image", credits: 15, inputImageCredits: 2 },
        { model: "movie", billingRule: "per_second_plus_input_image", resolution: "720p", credits: 25, inputImageCredits: 3 },
    ];
    const tiered = buildModelCatalog(s).find((row) => row.id === "movie")!;
    assert.equal(tiered.priceUnit, "点 / 秒");
    assert.deepEqual(tiered.prices, [{ label: "720p", credits: 25, inputImageCredits: 3 }]);
});

test("catalog displays default reserve only when the official-bill rule can use it", () => {
    const s = fixture();
    const gemini = "google/gemini-omni-flash/v1.2/upscale";
    s.channels[0].models.push(gemini);
    s.channels[0].modelCapabilities = { ...s.channels[0].modelCapabilities, [gemini]: "video" };
    const rule = { billingRule: "fal_actual" as const, billingMode: "fal_actual" as const, billingMultiplier: 1.5 };
    s.modelCosts = [
        { ...rule, model: "movie", credits: 10 },
        { ...rule, model: "movie", resolution: "720", credits: 12 },
        { ...rule, model: gemini, credits: 14 },
        { ...rule, model: gemini, resolution: "720", credits: 16 },
    ];
    const rows = buildModelCatalog(s);
    assert.deepEqual(rows.find((row) => row.id === "movie")?.prices, [{ label: "720", credits: 12 }]);
    assert.deepEqual(rows.find((row) => row.id === gemini)?.prices, [{ label: "默认", credits: 14 }, { label: "720", credits: 16 }]);
});

test("catalog exposes a single source video reserve and the saved settlement multiplier", () => {
    const s = fixture();
    const id = "bytedance/seed-audio-1.5/video-translation";
    s.channels[0].protocol = "fal";
    s.channels[0].models = [id];
    s.channels[0].modelMetadata = { [id]: { generation_contract: { version: 1, status: "ready" } } };
    assert.equal(buildModelCatalog(s)[0].status, "pending");
    const rate = { model: id, credits: 2.25, billingRule: "fal_actual_source_video" as const, billingMode: "fal_actual" as const, billingMultiplier: 1.5 };
    s.modelCosts = [rate, { ...rate, resolution: "1080p", credits: 20 }];
    const [model] = buildModelCatalog(s);
    assert.equal(model.status, "ready");
    assert.equal(model.type, "视频翻译");
    assert.equal(model.priceUnit, "点 / 源视频秒");
    assert.equal(model.billingMultiplier, 1.5);
    assert.deepEqual(model.prices, [{ label: "统一秒价", credits: 2.25 }]);
});
