import { geminiVideoInputError, geminiVideoOperation } from "@/lib/gemini-omni-video";
import { normalizeLocalChannels, type AiConfig } from "@/stores/use-config-store";
import type { NormalizedVideoReferenceInput } from "@/services/api/video";
import { configuredVideoContract } from "@/lib/media-contract";
import type { ProviderModelMetadata } from "@/lib/openrouter-catalog";

export const VIDEO_EDIT_MODELS = [
    "fal-ai/kling-video/o3/pro/video-to-video/edit",
    "fal-ai/kling-video/o3/standard/video-to-video/edit",
    "google/gemini-omni-flash/v1.2/edit",
];

export function supportsVideoEditing(model: string, protocol: string, metadata?: ProviderModelMetadata) {
    return protocol === "fal" && (VIDEO_EDIT_MODELS.includes(model) || configuredVideoContract(metadata)?.mode === "edit_video");
}

export function videoEditingOptions(config: AiConfig) {
    const channels = config.channelMode === "remote" ? config.publicChannels : normalizeLocalChannels(config);
    return channels.flatMap((channel) => (channel.models || []).filter((model) => supportsVideoEditing(model, channel.protocol || "", channel.modelMetadata?.[model])).map((model) => ({ model, channelId: channel.id || "" })));
}

export function preferredVideoEditor(config: AiConfig) {
    const options = videoEditingOptions(config);
    return options.find((item) => item.model === config.videoModel && item.channelId === config.videoChannelId) || options[0];
}

export function videoEditingInputError(input: NormalizedVideoReferenceInput, model = "") {
    if (geminiVideoOperation(model) === "edit") return geminiVideoInputError("edit", { vquality: "720p" }, input);
    if (input.videoReferences.length !== 1) return "视频编辑需要且只支持一段原视频";
    if (input.references.length > 4) return "Kling O3 编辑最多支持 4 张参考图";
    if (input.audioReferences.length || input.firstFrame || input.lastFrame) return "视频编辑使用原视频和参考图片，请移除音频及首尾帧设置";
    const video = input.videoReferences[0];
    if (!video.durationMs) return "无法读取原视频实际长度，请重新载入原视频";
    if (video.durationMs < 3000) return `原视频实际为 ${(video.durationMs / 1000).toFixed(3)} 秒，短于 3 秒，请换用更长的原视频`;
    if (video.durationMs > 15000) return `原视频实际为 ${((video.durationMs || 0) / 1000).toFixed(3)} 秒，Kling O3 编辑需 3–15 秒。请点击「裁剪原视频」另存有效片段后重试`;
    if (video.width && video.height && (Math.min(video.width, video.height) < 720 || Math.max(video.width, video.height) > 3840)) return "Kling O3 编辑的原视频尺寸需在 720–3840 像素范围内";
    return "";
}

export function videoEditingPrompt(prompt: string) {
    return prompt.replace(/@?视频\s*(\d+)/g, "@Video$1").replace(/@?图片\s*(\d+)/g, "@Image$1");
}
