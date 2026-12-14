import assert from "node:assert/strict";
import test from "node:test";
import { directAIProviderForProtocol, modelChannelApiKeyUrls, modelChannelDefaultBaseUrls, modelChannelProtocolOptions } from "./model-channel";

test("built-in protocol options retain both settings panels' labels and order", () => {
    assert.deepEqual(modelChannelProtocolOptions, [
        { label: "OpenRouter（多媒体）", value: "openrouter" },
        { label: "OpenAI", value: "openai" },
        { label: "Gemini", value: "gemini" },
        { label: "Grok2API", value: "grok2api" },
        { label: "MiniMax & METASO", value: "minimax" },
        { label: "UCloud", value: "ucloud" },
        { label: "APIMart", value: "apimart" },
        { label: "88API", value: "88api" },
        { label: "TokenDance", value: "tokendance" },
        { label: "RunningHub", value: "runninghub" },
        { label: "ComfyUI", value: "comfyui" },
        { label: "AutoDL", value: "autodl" },
        { label: "火山方舟", value: "ark" },
        { label: "Fal.ai", value: "fal" },
        { label: "Replicate", value: "replicate" },
        { label: "KIE", value: "kie" },
        { label: "MiMo", value: "mimo" },
    ]);
});

test("built-in protocols retain all existing default URLs and API Key links", () => {
    assert.deepEqual(modelChannelDefaultBaseUrls, {
        openrouter: "https://openrouter.ai/api/v1",
        openai: "https://api.openai.com",
        gemini: "https://generativelanguage.googleapis.com",
        grok2api: "",
        minimax: "https://metaso.cn/api/minimax",
        ucloud: "https://cp.compshare.cn",
        apimart: "https://api.apimart.ai",
        runninghub: "https://www.runninghub.cn",
        comfyui: "",
        autodl: "https://autodl.art",
        ark: "https://ark.cn-beijing.volces.com/api/v3",
        fal: "https://queue.fal.run",
        replicate: "https://api.replicate.com/v1",
        "88api": "https://88api.net",
        kie: "https://api.kie.ai/api",
        mimo: "https://api.xiaomimimo.com",
        tokendance: "https://tokendance.space/gateway",
    });
    assert.deepEqual(modelChannelApiKeyUrls, {
        openrouter: "https://openrouter.ai/settings/keys",
        ucloud: "https://www.compshare.cn/video-studio?ytag=GPU_YY_YX_git-tigerowo/infinite-canvas",
        minimax: "https://metaso.cn/minimax-h3/?s=tt",
        apimart: "https://apimart.ai/register?aff=fWMrEv",
        fal: "https://fal.ai/dashboard/keys",
        replicate: "https://replicate.com/account/api-tokens",
        mimo: "https://platform.xiaomimimo.com/?ref=JFZQR2",
        "88api": "https://88api.net/sign-up?aff=25ty",
    });
});

test("public parameter translation eligibility keeps exact protocol matching", () => {
    assert.equal(directAIProviderForProtocol("kie"), "kie");
    assert.equal(directAIProviderForProtocol("apimart"), "apimart");
    assert.equal(directAIProviderForProtocol("autodl"), "autodl");
    assert.equal(directAIProviderForProtocol("ark"), "ark");
    assert.equal(directAIProviderForProtocol("fal"), "fal");
    assert.equal(directAIProviderForProtocol("replicate"), "replicate");
    assert.equal(directAIProviderForProtocol("tokendance"), "tokendance");
    for (const protocol of ["openai", "gemini", "grok2api", "metaso", "mimo", "88api", "KIE", " kie ", "APIMart", "ARK", " ark ", "FAL", " fal ", "Replicate", "", "unknown"]) {
        assert.equal(directAIProviderForProtocol(protocol), null, protocol);
    }
});
