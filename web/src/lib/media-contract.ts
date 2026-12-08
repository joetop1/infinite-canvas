import type { MediaContract, ProviderModelMetadata } from "@/lib/openrouter-catalog";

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

export function mediaContractReferenceError(metadata: ProviderModelMetadata | undefined, input: { references: unknown[]; videoReferences: Array<{ durationMs?: number }>; audioReferences: Array<{ durationMs?: number }>; firstFrame?: unknown; lastFrame?: unknown }) {
    const contract = metadata?.generation_contract;
    if (!contract) return "";
    if (contract.mode === "motion_transfer") {
        const error = motionTransferInputError(input);
        if (error) return error;
    }
    const error = mediaContractError(metadata) || mediaContractReferences(contract, { hasImageReferences: input.references.length > 0, hasVideoReferences: input.videoReferences.length > 0, hasAudioReferences: input.audioReferences.length > 0 });
    if (error) return error;
    const fields = contract.bindings || {};
    const count = input.references.length + input.videoReferences.length + input.audioReferences.length;
    if (contract.requiresReference && count === 0 && !input.firstFrame) return "此模型需要至少一份参考素材";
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
        if (max && items.some((item) => !item.durationMs ? contract.mode !== "motion_transfer" : item.durationMs < min * 1000 || item.durationMs > max * 1000)) return `${label}每段需要在 ${min}–${max} 秒之间`;
        if (total && items.reduce((sum, item) => sum + (item.durationMs || 0), 0) > total * 1000) return `${label}总时长不能超过 ${total} 秒`;
    }
    if (input.lastFrame && !fields.last_frame) return "此模型没有已适配的尾帧参数";
    return "";
}
