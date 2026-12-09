import { mediaContractError } from "@/lib/media-contract";
import { nativeImageContract, nativeImageFieldOptions, nativeImageLabels } from "@/lib/native-image";
import type { ProviderModelMetadata } from "@/lib/openrouter-catalog";

export function imageModelDisplayName(id: string, metadata?: ProviderModelMetadata) {
    if (metadata?.name) return metadata.name.replace(/^[^:]+:\s*/, "");
    const name = id.split(/[?#]/)[0].replace(/^[^/]+\//, "").replace(/\/(?:edit|image-to-image)$/, "");
    return name.replace(/[\/_]+/g, " · ").replace(/-/g, " ").replace(/\b[a-z]/g, (letter) => letter.toUpperCase()).replace(/\bFlux\b/g, "FLUX");
}

function referenceSupport(metadata?: ProviderModelMetadata) {
    const contract = metadata?.generation_contract;
    if (contract) return Boolean(contract.bindings?.images);
    const input = metadata?.architecture?.input_modalities;
    return input?.length ? input.includes("image") : undefined;
}

export function imageRatioSupport(metadata: ProviderModelMetadata | undefined, ratio: string) {
    const field = metadata?.generation_contract?.bindings?.ratio;
    const values = field?.values?.map(String) || metadata?.supported_aspect_ratios;
    if (values?.length) return values.includes(ratio);
    // A free-form string or a pixel-size object does not prove a particular ratio is supported.
    return undefined;
}

export function hasEnumImageSize(metadata?: ProviderModelMetadata) {
    const size = metadata?.generation_contract?.bindings?.size;
    return size?.type === "string" && Boolean(size.values?.length);
}

export function imageUpscaleContract(metadata?: ProviderModelMetadata) {
    const contract = metadata?.generation_contract;
    return contract?.status === "ready" && contract.mode === "image_upscale" ? contract : undefined;
}

export function imageUpscaleFormats(metadata?: ProviderModelMetadata) {
    return imageUpscaleContract(metadata)?.bindings?.output_format?.values?.map(String) || [];
}

export function imageUpscaleOptions(metadata?: ProviderModelMetadata) {
    return imageUpscaleContract(metadata)?.bindings?.resolution?.values?.map(String) || [];
}

export function imageUpscaleResolution(metadata: ProviderModelMetadata | undefined, selected?: string) {
    const resolution = imageUpscaleContract(metadata)?.bindings?.resolution;
    if (!resolution) return undefined;
    const available = resolution.values?.map(String) || [];
    return available.find((value) => value.toLowerCase() === selected?.trim().toLowerCase()) || String(resolution.default || available[0] || "");
}

export function imageModelPickerTags(metadata?: ProviderModelMetadata, panorama = false) {
    const contract = metadata?.generation_contract;
    if (contract && contract.status !== "ready") return [contract.status === "syncing" ? "规范同步中" : "待适配", contract.reason || "暂不可生成"];
    const fields = contract?.bindings || {};
    if (imageUpscaleContract(metadata)) return ["图片放大", imageUpscaleOptions(metadata).join(" / "), `最多 ${fields.images?.maxItems || 1} 张原图`];
    const native = nativeImageContract(metadata);
    if (native) return [nativeImageLabels[native.mode], native.mode === "video_to_image" ? "输入 1 段视频" : `最多 ${fields.images?.maxItems ?? native.maxReferences ?? 1} 张参考图`, nativeImageFieldOptions(native, "resolution").join(" / ")].filter(Boolean);
    const resolutions = (fields.resolution?.values || metadata?.supported_resolutions || []).map(String);
    const numeric = resolutions.filter((value) => /^\d+(?:\.\d+)?k$/i.test(value)).sort((a, b) => parseFloat(a) - parseFloat(b));
    const resolution = numeric.length ? `${numeric.length > 1 ? "最高 " : ""}${numeric.at(-1)!.toUpperCase()}` : resolutions.length ? resolutions.join(" / ") : fields.size?.type === "object" || fields.width && fields.height ? "可设像素尺寸" : "清晰度待确认";
    const support = referenceSupport(metadata);
    const max = fields.images?.maxItems;
    const reference = support === false ? "仅文生图" : support === true ? max ? `最多 ${max} 张参考` : "支持参考图" : "参考能力待确认";
    const ratios = fields.ratio?.values || metadata?.supported_aspect_ratios;
    const panoramaSupport = imageRatioSupport(metadata, "2:1");
    const ratio = panoramaSupport === true ? "支持 2:1" : panorama ? panoramaSupport === false ? "不支持 2:1" : "2:1 待确认" : ratios?.length ? `${ratios.filter((value) => !["auto", "adaptive"].includes(String(value))).length} 种比例` : "比例待确认";
    return [resolution, reference, ratio];
}

export function imageModelCapabilityError(metadata: ProviderModelMetadata | undefined, input: { hasReferences?: boolean; referenceCount?: number; panorama?: boolean; ratio?: string; forModelPicker?: boolean } = {}) {
    const unavailable = mediaContractError(metadata);
    if (unavailable) return unavailable;
    const field = metadata?.generation_contract?.bindings?.images;
    const upscale = imageUpscaleContract(metadata);
    const native = nativeImageContract(metadata);
    if (upscale && input.panorama) return "图片放大保留原图比例，请在普通图片节点中使用";
    if (native && input.panorama) return "请在普通图片节点中使用此模型";
    if (native && input.forModelPicker) return "";
    if (input.hasReferences && referenceSupport(metadata) === false) return "此模型不支持参考图片，请选择支持图生图的模型";
    if (!input.hasReferences && field?.required && !(upscale && input.forModelPicker)) return "此模型需要参考图片，请先添加图片";
    if (field?.maxItems && (input.referenceCount || 0) > field.maxItems) return `此模型最多支持 ${field.maxItems} 张参考图片`;
    const ratio = input.panorama ? "2:1" : input.ratio;
    if (ratio && imageRatioSupport(metadata, ratio) === false) return input.panorama ? "此模型不支持全景图所需的 2:1 比例，请更换模型" : `此模型不支持 ${ratio} 比例，请重新选择尺寸`;
    return "";
}

export function isNanoBanana21Edit(model: string, protocol: string) {
    return protocol === "fal" && model.split("?", 1)[0] === "google/nano-banana-2.1/edit";
}

export const nanoBanana21InputHint = "当前仅开放图片编辑，最多14张参考图；视频和 PDF 暂未开放。";

export function normalizeNanoBanana21ImageConfig<T extends { model: string; apiMode: string; imageOutputFormat?: string }>(config: T, protocol: string): T {
    if (!isNanoBanana21Edit(config.model, protocol)) return config;
    return { ...config, apiMode: "images", imageOutputFormat: ["", "png", "jpeg", "webp"].includes(config.imageOutputFormat || "") ? config.imageOutputFormat : "" };
}
