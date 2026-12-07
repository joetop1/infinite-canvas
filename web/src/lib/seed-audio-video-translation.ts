import type { ReferenceVideo } from "@/types/media";

export const seedAudioVideoTranslationModel = "bytedance/seed-audio-1.5/video-translation";
export const seedAudioTranslationHint = "添加 1 段含中文或英文对白的 MP4／MOV 原视频（4–360 秒，最多 200 MB），选择目标语言。";
export const seedAudioTranslationMaxBytes = 200 * 1024 * 1024;

export const seedAudioTranslationLanguages = [
    ["zh", "中文"], ["en", "英语"], ["ja", "日语"], ["ko", "韩语"], ["de", "德语"], ["fr", "法语"],
    ["pt-BR", "葡萄牙语（巴西）"], ["th", "泰语"], ["id", "印度尼西亚语"], ["vi", "越南语"],
    ["ms", "马来语"], ["fil", "菲律宾语"], ["it", "意大利语"], ["ru", "俄语"], ["nl", "荷兰语"],
    ["pl", "波兰语"], ["tr", "土耳其语"], ["sv", "瑞典语"], ["es-ES", "西班牙语（西班牙）"],
    ["es-MX", "西班牙语（墨西哥）"], ["ar", "阿拉伯语"], ["pt-PT", "葡萄牙语（葡萄牙）"],
    ["fi", "芬兰语"], ["da", "丹麦语"], ["no", "挪威语"], ["cs", "捷克语"], ["hu", "匈牙利语"],
    ["el", "希腊语"], ["ro", "罗马尼亚语"], ["hi", "印地语"],
].map(([value, label]) => ({ value, label }));

export function isSeedAudioVideoTranslation(model: string, protocol = "fal") {
    return protocol === "fal" && model === seedAudioVideoTranslationModel;
}

export function supportsSeedAudioTargetLanguage(value?: string): value is string {
    return seedAudioTranslationLanguages.some((language) => language.value === value);
}

export function isSeedAudioTranslationVideo(file: Pick<ReferenceVideo, "type" | "name">) {
    const type = file.type.toLowerCase().trim();
    if (type === "video/mp4" || type === "video/quicktime") return true;
    return (!type || type === "application/octet-stream") && /\.(?:mp4|mov)$/i.test(file.name);
}

export function seedAudioTranslationInputError(language: string | undefined, input: {
    videoReferences: ReferenceVideo[];
    references: unknown[];
    audioReferences: unknown[];
    firstFrame?: unknown;
    lastFrame?: unknown;
}) {
    if (!supportsSeedAudioTargetLanguage(language)) return "请选择目标语言";
    if (input.references.length || input.audioReferences.length || input.firstFrame || input.lastFrame) return "视频翻译仅接受原视频，请移除图片、音频和首尾帧";
    if (input.videoReferences.length !== 1) return "视频翻译需要且只接受一段原视频";
    const video = input.videoReferences[0];
    if (video.type && video.type !== "application/octet-stream" && !isSeedAudioTranslationVideo(video)) return "原视频须为 MP4 或 MOV";
    if (video.bytes && video.bytes > seedAudioTranslationMaxBytes) return "原视频不得超过 200 MB";
    if (video.durationMs !== undefined && (video.durationMs < 4000 || video.durationMs > 360000)) return "原视频时长须为 4–360 秒";
    const { width, height } = video;
    if (width && height && (width / height < 0.4 || width / height > 2.5 || width * height < 172800 || width * height > 2086876)) return "原视频的宽高比或像素数超出视频翻译支持范围";
    return "";
}

export function seedAudioTranslationRequest(videoURL: string, language?: string) {
    if (!supportsSeedAudioTargetLanguage(language)) throw new Error("请选择目标语言");
    if (!videoURL) throw new Error("原视频地址不可用");
    return { model: seedAudioVideoTranslationModel, "video_reference[]": [videoURL], target_language: language };
}
