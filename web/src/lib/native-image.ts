import type { MediaContract, NativeImageMode, ProviderModelMetadata } from "@/lib/openrouter-catalog";

export const nativeImageLabels = {
    image_edit: "图片编辑",
    dense_perception: "图像分析",
    video_to_image: "视频生图",
} satisfies Record<NativeImageMode, string>;

export type NativeImageContract = MediaContract & { mode: NativeImageMode };
type NativeVideoInput = { type: string; name: string; bytes?: number };
type NativeImageField = "task" | "resolution" | "aspect_ratio" | "output_format";
type NativeImageSettings = { quality?: string; imageTask?: string; imageTarget?: string; imageAspectRatio?: string; imageOutputFormat?: string };

export function nativeImageContract(metadata?: ProviderModelMetadata): NativeImageContract | undefined {
    const contract = metadata?.generation_contract;
    const mode = contract?.mode;
    if (contract?.status === "ready" && (mode === "image_edit" || mode === "dense_perception" || mode === "video_to_image")) return { ...contract, mode };
}

export function nativeImageFieldOptions(contract: NativeImageContract, field: NativeImageField) {
    return (contract.bindings?.[field]?.values ?? []).map(String);
}

export function nativeImageFieldValue(contract: NativeImageContract, field: NativeImageField, selected?: string) {
    const binding = contract.bindings?.[field];
    if (!binding) return "";
    const values = nativeImageFieldOptions(contract, field);
    const value = selected?.trim();
    return values.find((item) => item.toLowerCase() === value?.toLowerCase()) ?? String(binding.default ?? (binding.required ? values[0] : "") ?? "");
}

export function nativeImageAllowsTarget(contract: NativeImageContract, selected?: string) {
    return Boolean(contract.bindings?.target) && nativeImageFieldValue(contract, "task", selected).replaceAll("-", "_") === "instance_segmentation";
}

export function nativeImageVideoError(contract: NativeImageContract, video: NativeVideoInput) {
    const limits = contract.mediaLimits?.videos;
    const maxBytes = limits?.maxBytes;
    if (maxBytes && video.bytes && video.bytes > maxBytes) return `原视频不能超过 ${maxBytes / 1_000_000} MB`;
    const type = video.type.toLowerCase();
    const ext = video.name.toLowerCase().split(".").at(-1);
    if (limits?.formats?.length) {
        const formats = limits.formats.map((format) => format.toLowerCase().replace(/^\./, ""));
        if (!formats.includes(type) && !formats.includes(type.replace(/^video\//, "").replace("quicktime", "mov")) && (!ext || !formats.includes(ext))) return `请选择 ${limits.formats.join("、")} 格式的视频`;
    } else if (!type.startsWith("video/") && !["mp4", "mov", "webm", "m4v"].includes(ext || "")) return "请选择视频文件";
    return "";
}

export function nativeImageInputError(contract: NativeImageContract, input: { prompt?: string; imageCount: number; videos?: NativeVideoInput[]; task?: string }) {
    if (contract.mode === "video_to_image") {
        if (input.videos?.length !== 1) return "请添加一段原视频";
        const videoError = nativeImageVideoError(contract, input.videos[0]);
        if (videoError) return videoError;
        if (input.imageCount) return "视频生图仅接受原视频，请移除参考图";
    } else {
        const max = contract.bindings?.images?.maxItems ?? contract.maxReferences ?? 1;
        if (input.imageCount < 1) return contract.mode === "image_edit" ? "请添加至少一张参考图" : "请上传一张待分析图片";
        if (input.imageCount > max) return `此模型最多支持 ${max} 张参考图片`;
    }
    if (contract.bindings?.prompt?.required && !input.prompt?.trim()) return "请输入提示词";
    if (contract.bindings?.task?.required && !nativeImageFieldValue(contract, "task", input.task)) return "请选择分析任务";
    return "";
}

export function nativeImageRequestFields(contract: NativeImageContract, settings: NativeImageSettings, prompt: string) {
    const task = nativeImageFieldValue(contract, "task", settings.imageTask);
    const target = nativeImageAllowsTarget(contract, task) ? settings.imageTarget?.trim() : "";
    const resolution = nativeImageFieldValue(contract, "resolution", settings.quality);
    const aspectRatio = nativeImageFieldValue(contract, "aspect_ratio", settings.imageAspectRatio);
    const format = nativeImageFieldValue(contract, "output_format", settings.imageOutputFormat);
    return {
        ...(prompt.trim() && contract.bindings?.prompt ? { prompt: prompt.trim() } : {}),
        ...(task ? { image_task: task } : {}),
        ...(target ? { image_target: target } : {}),
        ...(resolution ? { resolution_name: resolution } : {}),
        ...(aspectRatio ? { aspect_ratio: aspectRatio } : {}),
        ...(format ? { output_format: format } : {}),
    };
}
