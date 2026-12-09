import type { ConfiguredVideoMode, MediaContract, ProviderModelMetadata } from "@/lib/openrouter-catalog";
import type { ReferenceVideo } from "@/types/media";

export type ConfiguredVideoContract = MediaContract & { mode: ConfiguredVideoMode };
export const configuredVideoLabels = { reference_video: "参考生视频", edit_video: "视频编辑", extend_video: "视频延长" } as const;

export function configuredVideoContract(metadata?: ProviderModelMetadata): ConfiguredVideoContract | undefined {
    const contract = metadata?.generation_contract;
    const mode = contract?.mode;
    if (contract?.status === "ready" && (mode === "reference_video" || mode === "edit_video" || mode === "extend_video")) return { ...contract, mode };
}

export function videoNeedsSource(contract?: ConfiguredVideoContract) {
    return contract?.mode === "edit_video" || contract?.mode === "extend_video";
}

export function splitVideoSource(contract: ConfiguredVideoContract | undefined, videos: ReferenceVideo[], selectedId?: string) {
    if (!videoNeedsSource(contract)) return { sourceVideo: undefined, videoReferences: videos };
    const sourceVideo = selectedId ? videos.find((video) => video.id === selectedId) : videos.length === 1 ? videos[0] : undefined;
    return { sourceVideo, videoReferences: videos.filter((video) => video.id !== sourceVideo?.id) };
}

export function configuredVideoResolution(contract: ConfiguredVideoContract, selected?: string) {
    const binding = contract.bindings?.resolution;
    const values = binding?.values?.map(String) ?? [];
    const normalize = (value?: string) => value?.trim().toLowerCase().replace(/p$/, "");
    return values.find((value) => normalize(value) === normalize(selected)) ?? String(binding?.default ?? values[0] ?? "");
}

export function configuredVideoDuration(contract: ConfiguredVideoContract, selected?: string) {
    if (contract.mode === "edit_video") return "";
    const binding = contract.bindings?.duration;
    if (!binding) return "";
    const values = binding.values?.map(String) ?? [];
    const number = Number(selected);
    const valid = selected && (values.length ? values.includes(selected) : Number.isFinite(number) && (binding.type !== "integer" || Number.isInteger(number)) && number >= (binding.min ?? 1) && number <= (binding.max ?? Infinity));
    return valid ? selected : String(binding.default ?? values[0] ?? binding.min ?? "");
}

export function configuredVideoInputDurations(sourceVideo: Pick<ReferenceVideo, "durationMs"> | null | undefined, videoReferences: Array<Pick<ReferenceVideo, "durationMs">>) {
    return [...(sourceVideo ? [sourceVideo] : []), ...videoReferences].map((video) => video.durationMs);
}

export function motionTransferInputError(input: { references: unknown[]; videoReferences: unknown[]; audioReferences: unknown[]; firstFrame?: unknown; lastFrame?: unknown }) {
    if (input.firstFrame || input.lastFrame) return "请移除首尾帧，将角色图添加到参考素材";
    if (input.audioReferences.length) return "动作迁移无需参考音频，请移除音频";
    if (input.references.length !== 1 || input.videoReferences.length !== 1) return "请添加一张角色图和一段驱动视频";
    return "";
}

export function motionTransferUploadTypes(contract: MediaContract) {
    const images = contract.mediaLimits?.images?.formats?.map((format) => `image/${format}`).join(",") || "image/*";
    const videos = contract.mediaLimits?.videos?.formats?.map((format) => format === "mov" ? "video/quicktime" : `video/${format}`).join(",") || "video/*";
    return `${images},${videos}`;
}

export function mediaContractError(metadata?: ProviderModelMetadata) {
    const contract = metadata?.generation_contract;
    if (!contract || contract.status === "ready") return "";
    return contract.reason || "此模型尚未完成适配，请在渠道中同步模型规范";
}

export function mediaContractReferences(contract: MediaContract, references: { hasImageReferences?: boolean; hasVideoReferences?: boolean; hasAudioReferences?: boolean }) {
    const fields = contract.bindings || {};
    if (references.hasImageReferences && !fields.images && !fields.first_frame) return "此模型不支持已适配的参考图片输入";
    if (references.hasVideoReferences && !fields.videos) return "此模型不支持已适配的参考视频输入";
    if (references.hasAudioReferences && !fields.audios) return "此模型不支持已适配的参考音频输入";
    return "";
}

export function mediaContractReferenceError(metadata: ProviderModelMetadata | undefined, input: { references: unknown[]; videoReferences: Array<{ durationMs?: number }>; audioReferences: Array<{ durationMs?: number }>; firstFrame?: unknown; lastFrame?: unknown; sourceVideo?: Pick<ReferenceVideo, "bytes" | "durationMs"> | null }) {
    const contract = metadata?.generation_contract;
    if (!contract) return "";
    if (contract.mode === "motion_transfer") {
        const error = motionTransferInputError(input);
        if (error) return error;
    }
    const configured = configuredVideoContract(metadata);
    if (configured) {
        if (videoNeedsSource(configured) && !input.sourceVideo) return "请选择一段原视频";
        if (!videoNeedsSource(configured) && input.sourceVideo) return "此模型使用参考素材，请将原视频添加为参考视频";
        if (input.firstFrame || input.lastFrame) return "此模型使用参考素材，请移除首尾帧";
        const sourceLimits = contract.mediaLimits?.source_video;
        const source = input.sourceVideo;
        if (source && sourceLimits) {
            if (sourceLimits.maxBytes && source.bytes && source.bytes > sourceLimits.maxBytes) return `原视频不能超过 ${sourceLimits.maxBytes / 1_000_000} MB`;
            if (source.durationMs && sourceLimits.minSeconds && source.durationMs < sourceLimits.minSeconds * 1000) return `原视频至少 ${sourceLimits.minSeconds} 秒`;
            if (source.durationMs && sourceLimits.maxSeconds && source.durationMs > sourceLimits.maxSeconds * 1000) return `原视频不能超过 ${sourceLimits.maxSeconds} 秒`;
        }
        const knownDuration = configuredVideoInputDurations(source, input.videoReferences).reduce<number>((total, duration) => total + (duration || 0), 0);
        if (contract.videoTotalSeconds && knownDuration > contract.videoTotalSeconds * 1000) return `原视频和参考视频合计不能超过 ${contract.videoTotalSeconds} 秒`;
    }
    const error = mediaContractError(metadata) || mediaContractReferences(contract, { hasImageReferences: input.references.length > 0, hasVideoReferences: input.videoReferences.length > 0, hasAudioReferences: input.audioReferences.length > 0 });
    if (error) return error;
    const fields = contract.bindings || {};
    const count = input.references.length + input.videoReferences.length + input.audioReferences.length + Number(Boolean(configured && input.sourceVideo));
    if (contract.requiresReference && count === 0 && !input.firstFrame && !input.sourceVideo) return "此模型需要至少一份参考素材";
    if (contract.maxReferences && count > contract.maxReferences) return `参考素材总数不能超过 ${contract.maxReferences}`;
    for (const [role, label, items] of [["images", "参考图片", input.references], ["videos", "参考视频", input.videoReferences], ["audios", "参考音频", input.audioReferences]] as const) {
        const max = fields[role]?.maxItems;
        if (max && items.length > max) return `${label}最多支持 ${max} 份`;
    }
    const imageCap = contract.mediaLimits?.images?.maxItems;
    if (imageCap && input.references.length + Number(Boolean(input.firstFrame)) + Number(Boolean(input.lastFrame)) > imageCap) return `参考图片（含首尾帧）最多支持 ${imageCap} 份`;
    for (const [role, label, items] of [["videos", "参考视频", input.videoReferences], ["audios", "参考音频", input.audioReferences]] as const) {
        const limits = contract.mediaLimits?.[role];
        const min = limits?.minSeconds ?? contract.referenceMinSeconds ?? 0;
        const max = limits?.maxSeconds ?? contract.referenceMaxSeconds;
        const total = limits?.totalSeconds ?? contract.referenceTotalSeconds;
        if (max && items.some((item) => !item.durationMs ? !configured && contract.mode !== "motion_transfer" : item.durationMs < min * 1000 || item.durationMs > max * 1000)) return `${label}每段需要在 ${min}–${max} 秒之间`;
        if (total && items.reduce((sum, item) => sum + (item.durationMs || 0), 0) > total * 1000) return `${label}总时长不能超过 ${total} 秒`;
    }
    if (input.lastFrame && !fields.last_frame) return "此模型没有已适配的尾帧参数";
    return "";
}
