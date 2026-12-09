import { geminiVideoLabels, geminiVideoOperation } from "@/lib/gemini-omni-video";
import { isSeedAudioVideoTranslation } from "@/lib/seed-audio-video-translation";

export type ModelFacetCategory = "image" | "video" | "audio" | "text";

type ModelFacetMetadata = {
    name?: string;
    category?: string;
    generation_contract?: { mode?: string; bindings?: Record<string, unknown> };
};

// Identifies the model's maker independently of the channel serving it.
const makers: Array<[RegExp, string]> = [
    [/\b(?:google|gemini|nano[- ]banana|imagen|veo)(?:\b|\d)/i, "Google"],
    [/\b(?:bytedance|doubao|seedream|seedance|seed[- ]audio|dreamactor)(?:\b|\d)|字节|豆包/i, "字节跳动"],
    [/\b(?:alibaba|qwen|happy[- ]wan|wan[- ]video|tongyi)\b|\b(?:qwen|wan)[- ]?\d|阿里巴巴|通义/i, "阿里巴巴"],
    [/\b(?:kling|kuaishou|kwaivgi)(?:\b|\d)|可灵|快手/i, "可灵"],
    [/\b(?:minimax|hailuo)(?:\b|\d)|海螺/i, "MiniMax"],
    [/\b(?:openai|gpt|sora)(?:\b|\d)/i, "OpenAI"],
    [/\b(?:anthropic|claude)(?:\b|\d)/i, "Anthropic"],
    [/\b(?:xai|grok)(?:\b|\d)/i, "xAI"],
    [/\bdeepseek\b/i, "DeepSeek"],
    [/\b(?:black[- ]forest[- ]labs|flux)(?:\b|\d)/i, "Black Forest Labs"],
    [/\b(?:runway|gen-4)(?:\b|\d)/i, "Runway"],
    [/\belevenlabs\b/i, "ElevenLabs"],
    [/\b(?:stability[- ]ai|stable[- ]diffusion)(?:\b|\d)/i, "Stability AI"],
];

export function modelVendor(id: string, metadata?: ModelFacetMetadata): string {
    const modelID = id.split(/[?#]/, 1)[0].replaceAll("_", "-");
    return makers.find(([pattern]) => pattern.test(modelID))?.[1]
        ?? makers.find(([pattern]) => pattern.test(metadata?.name || ""))?.[1]
        ?? "";
}

const operationLabels = new Map([
    ["text-to-image", "文生图"],
    ["image-to-image", "图片编辑"],
    ["image-editing", "图片编辑"],
    ["image-upscale", "图片放大"],
    ["image-upscaling", "图片放大"],
    ["text-to-video", "文生视频"],
    ["image-to-video", "图生视频"],
    ["video-to-video", "视频编辑"],
    ["reference-to-video", "参考生视频"],
    ["keyframes-to-video", "关键帧生视频"],
    ["text-to-audio", "音频生成"],
    ["text-to-speech", "语音合成"],
    ["audio-to-audio", "音频处理"],
    ["speech-to-text", "语音转文字"],
]);
const fallbackLabels = { image: "图片生成", video: "视频生成", audio: "音频生成", text: "文本问答" };

export function modelFunction(id: string, category: ModelFacetCategory, metadata?: ModelFacetMetadata): string {
    const path = id.split(/[?#]/, 1)[0].toLowerCase();
    const operation = path.split("/").at(-1) || "";
    const official = metadata?.category?.trim().toLowerCase() || "";
    const contract = metadata?.generation_contract;
    if (category === "image") {
        if (contract?.mode === "image_upscale" || /(?:^|[-/])(?:upsample|upscale|upscaler|super-resolution)(?:[-/]|$)/.test(path)) return "图片放大";
        if (contract?.mode === "dense_perception") return "图像分析";
        if (contract?.mode === "video_to_image") return "视频转图片";
        if (contract?.mode === "image_edit") return "图片编辑";
        if (operation === "layerize" || operation === "layer-decomposition") return "图片分层";
        if (operation === "svg-layering") return "SVG 分层";
        if (operation === "segment") return "图片分割";
        if (operation === "dense-perception") return "图像分析";
        if (operation === "video-to-image") return "视频转图片";
        if (operation === "edit") return "图片编辑";
    }
    if (category === "video") {
        if (contract?.mode === "motion_transfer" || operation === "motion-control") return "动作迁移";
        if (contract?.mode === "reference_video") return "参考生视频";
        if (contract?.mode === "edit_video") return "视频编辑";
        if (contract?.mode === "extend_video") return "视频延长";
        if (isSeedAudioVideoTranslation(path)) return "视频翻译";
        const geminiOperation = geminiVideoOperation(path);
        if (geminiOperation) return geminiVideoLabels[geminiOperation];
        if (operation === "upscale") return "视频超分";
        if (operation === "edit" || operation === "edit-video") return "视频编辑";
        if (operation === "extend" || operation === "extend-video") return "视频延长";
    }
    return operationLabels.get(operation) || operationLabels.get(official)
        || (category === "image" && contract?.bindings?.images ? "图片编辑" : fallbackLabels[category]);
}

export function modelFacetOptions(values: Iterable<string>): Array<{ value: string; label: string }> {
    return [...new Set(values)].filter(Boolean).sort((first, second) => first.localeCompare(second, "zh-CN"))
        .map((value) => ({ value, label: value }));
}
