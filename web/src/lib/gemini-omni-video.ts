import type { MediaContract } from "@/lib/openrouter-catalog";

type GeminiVideoOperation = "edit" | "extend" | "reference-to-video" | "upscale";
const prefix = "google/gemini-omni-flash/v1.2/";
const operations = ["edit", "extend", "reference-to-video", "upscale"] as const;
export const geminiVideoLabels = { edit: "视频编辑", extend: "视频延长", "reference-to-video": "参考生视频", upscale: "视频超分" };

export function geminiVideoOperation(model: string, protocol = "fal"): GeminiVideoOperation | undefined {
    if (protocol !== "fal") return undefined;
    return operations.find((operation) => model === prefix + operation);
}
export function geminiVideoUsesSourceDuration(model: string) {
    const operation = geminiVideoOperation(model);
    return operation === "edit" || operation === "upscale";
}
export function geminiVideoResolutions(operation: GeminiVideoOperation) {
    return operation === "upscale" ? ["720p", "1080p", "4k"] : ["360p", "720p", "1080p", "4k"];
}
export function geminiVideoHint(operation: GeminiVideoOperation) {
    if (operation === "edit") return "仅使用一段不超过15秒的原视频和编辑指令；时长跟随原片。不使用参考图片、参考音频或首尾帧。";
    if (operation === "extend") return "使用一段原视频，仅参考末尾10秒，新增3～10秒片段；原片不设时长上限。不使用参考图片、音频或首尾帧。";
    if (operation === "upscale") return "原片不超过15秒，无需提示词；仅支持标准横竖视频的360→720/1080、720→1080/4K、1080→4K，不使用参考图片、音频或首尾帧。";
    return "最多10张图片、3段视频，每段视频不超过15秒；至少添加一份图片或视频。图片1/视频1会按列表顺序对应<IMAGE_REF_0>/<VIDEO_REF_0>；不使用参考音频或首尾帧。";
}

// Reviewed controls only; this never changes the published server adapter status.
export function geminiVideoSettingsContract(operation: GeminiVideoOperation): MediaContract {
    return { version: 1, status: "ready", bindings: {
        resolution: { name: "resolution", type: "string", values: geminiVideoResolutions(operation), default: operation === "upscale" ? "1080p" : "720p" },
        ...(operation === "extend" || operation === "reference-to-video" ? { duration: { name: "duration", type: "integer", min: 3, max: operation === "extend" ? 10 : 15, default: 8 } } : {}),
        ...(operation === "reference-to-video" ? { ratio: { name: "aspect_ratio", type: "string", values: ["16:9", "9:16"], default: "16:9" } } : {}),
    } };
}
export function geminiVideoRatio(value = "") {
    if (!value) return "16:9";
    if (value === "16:9" || value === "9:16") return value;
    const size = value.match(/^(\d+)x(\d+)$/);
    if (!size) return "";
    const ratio = Number(size[1]) / Number(size[2]);
    return Math.abs(ratio - 16 / 9) < .01 ? "16:9" : Math.abs(ratio - 9 / 16) < .01 ? "9:16" : "";
}
export function geminiReferencePrompt(prompt: string) {
    return prompt.replace(/@?图片\s*(\d+)/g, (_, n) => `<IMAGE_REF_${Number(n) - 1}>`).replace(/@?视频\s*(\d+)/g, (_, n) => `<VIDEO_REF_${Number(n) - 1}>`);
}
export function geminiUpscaleSource(width?: number, height?: number) {
    const short = Math.min(width || 0, height || 0), long = Math.max(width || 0, height || 0);
    return [[360, 640], [720, 1280], [1080, 1920]].find(([s, l]) => short === s && long === l)?.[0];
}

export function geminiVideoInputError(operation: GeminiVideoOperation, config: { vquality?: string; videoSeconds?: string; size?: string }, input: { references: unknown[]; videoReferences: Array<{ durationMs?: number; width?: number; height?: number }>; audioReferences: unknown[]; firstFrame?: unknown; lastFrame?: unknown }, prompt?: string) {
    if (operation !== "upscale" && prompt !== undefined && (!prompt.trim() || prompt.length > 20000)) return "Gemini Omni 的提示词不能为空且不能超过20000个字符";
    if (input.audioReferences.length || input.firstFrame || input.lastFrame) return "此Gemini端点不支持参考音频或首尾帧，请移除后重试";
    const resolution = (config.vquality || (operation === "upscale" ? "1080p" : "720p")).toLowerCase().replace(/p$/, "");
    if (!geminiVideoResolutions(operation).some((value) => value.replace(/p$/, "") === resolution)) return "请选择此Gemini端点支持的输出分辨率";
    if (operation === "reference-to-video") {
        if (!input.references.length && !input.videoReferences.length) return "参考生视频需要至少一张图片或一段视频";
        if (input.references.length > 10 || input.videoReferences.length > 3) return "Gemini参考生视频最多支持10张图片和3段视频";
        if (!geminiVideoRatio(config.size)) return "Gemini参考生视频的比例仅支持16:9或9:16";
        for (const match of (prompt || "").matchAll(/<(IMAGE|VIDEO)_REF_(\d+)>/g)) {
            if (Number(match[2]) >= (match[1] === "IMAGE" ? input.references.length : input.videoReferences.length)) return "提示词中的图片或视频引用超出已添加素材范围，请检查引用编号";
        }
    } else if (input.references.length || input.videoReferences.length !== 1) return "此Gemini端点需要且只支持一段原视频，不支持参考图片";
    if (input.videoReferences.some((video) => !Number.isFinite(video.durationMs) || !video.durationMs || video.durationMs <= 0)) return "无法读取原视频实际时长，请重新载入视频";
    if (operation !== "extend" && input.videoReferences.some((video) => video.durationMs! > 15000)) return "Gemini输入视频每段不能超过15秒，请裁剪另存后重试";
    if (operation === "upscale") {
        const video = input.videoReferences[0], source = geminiUpscaleSource(video.width, video.height);
        if (!source || !["360:720", "360:1080", "720:1080", "720:4k", "1080:4k"].includes(`${source}:${resolution}`)) return "暂仅支持标准横竖视频的360→720/1080、720→1080/4K、1080→4K超分组合，请检查原片尺寸和目标分辨率";
    }
    if (operation === "extend" || operation === "reference-to-video") {
        const seconds = Number(config.videoSeconds || 8), max = operation === "extend" ? 10 : 15;
        if (!Number.isInteger(seconds) || seconds < 3 || seconds > max) return `Gemini${operation === "extend" ? "新增片段" : "生成视频"}时长需为3～${max}秒的整数`;
    }
    return "";
}
