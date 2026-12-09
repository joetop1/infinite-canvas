import { geminiVideoLabels, geminiVideoOperation } from "@/lib/gemini-omni-video";
import { isSeedAudioVideoTranslation } from "@/lib/seed-audio-video-translation";
import { supportsVideoEditing } from "@/lib/video-editing";
import { configuredVideoContract, configuredVideoLabels, mediaContractError, mediaContractReferences, videoNeedsSource } from "@/lib/media-contract";
import { openRouterOmniReferences, type ProviderModelMetadata } from "@/lib/openrouter-catalog";
import { isFalTextToVideoModel, modelKey, supportsVideoFrameReferences, videoModelSummary } from "@/lib/video-model-capabilities";

export type PickerReferences = { hasImageReferences?: boolean; hasVideoReferences?: boolean; hasAudioReferences?: boolean };

// Display names never replace the provider ID used to submit a request.
export function videoModelDisplayName(id: string) {
    if (isSeedAudioVideoTranslation(id)) return "Seed Audio 1.5 · 视频翻译";
    const gemini = geminiVideoOperation(id);
    if (gemini) return `Gemini Omni Flash 1.2 · ${geminiVideoLabels[gemini]}`;
    const edit = id.match(/^fal-ai\/kling-video\/o3\/(pro|standard)\/video-to-video\/edit$/);
    if (edit) return `Kling O3 ${edit[1] === "pro" ? "Pro" : "Standard"} · 编辑`;
    const key = modelKey(id.split(/[?#]/)[0]);
    const families: [RegExp, string][] = [
        [/seedance-(\d+)-(\d+)/, "Seedance"], [/seedance-(\d+)(?!\d)/, "Seedance"],
        [/kling(?:-video)?-v?(\d+)-(\d+)/, "Kling"], [/veo-?(\d+)(?:-(\d+))?/, "Veo"],
        [/hailuo-(\d+)/, "Hailuo"], [/minimax-h(\d+)/, "MiniMax H"],
        [/wan-?(\d+)-(\d+)/, "Wan"], [/flux-(\d+)-(\d+)/, "FLUX"],
    ];
    for (const [pattern, family] of families) {
        const match = key.match(pattern);
        if (!match) continue;
        const version = match[2] ? `${match[1]}.${match[2]}` : match[1];
        const variants = ["master", "standard", "pro", "fast", "mini", "max", "turbo", "light"].filter((word) => new RegExp(`(?:^|-)${word}(?:-|$)`).test(key));
        return `${family}${family.endsWith("H") ? "" : " "}${version}${variants.length ? ` ${variants.map((word) => word[0].toUpperCase() + word.slice(1)).join(" ")}` : ""}`;
    }
    return id.replace(/^(?:fal-ai|bytedance|black-forest-labs|google|minimax|wan-video)\//i, "").replace(/\/(?:text-to-video|image-to-video|reference-to-video|video-to-video)$/i, "").replace(/[\/_]+/g, " · ");
}

function videoReferenceSupport(id: string, protocol: string, metadata?: ProviderModelMetadata) {
    if (isSeedAudioVideoTranslation(id, protocol)) return { image: false, video: true, audio: false, label: "视频翻译" };
    const gemini = geminiVideoOperation(id, protocol);
    if (gemini) return { image: gemini === "reference-to-video", video: true, audio: false, label: geminiVideoLabels[gemini] };
    const contract = metadata?.generation_contract;
    if (contract) {
        const fields = contract.bindings || {};
        return { image: Boolean(fields.images || fields.first_frame), video: Boolean(fields.videos), audio: Boolean(fields.audios), label: fields.videos && fields.images ? "多媒体参考" : fields.images ? "图片参考" : "文生视频" };
    }
    const key = modelKey(id);
    if (supportsVideoEditing(id, protocol)) return { image: true, video: true, audio: false, label: "视频编辑" };
    if (protocol === "fal" && id.split(/[?#]/)[0] === "minimax/h3-max/reference-to-video") return { image: true, video: true, audio: true, label: "全能参考" };
    if (protocol === "openrouter") {
        if (openRouterOmniReferences(id)) return { image: true, video: true, audio: true, label: "全能参考" };
        return { image: metadata?.supported_frame_images?.length ? true : undefined, video: false, audio: false, label: metadata?.supported_frame_images?.includes("last_frame") ? "首尾帧" : metadata?.supported_frame_images?.includes("first_frame") ? "首帧参考" : "参考能力待确认" };
    }
    const omni = /^(?:doubao-)?seedance-2-(?:0|5)(?:-|$)/.test(key) && ["ark", "openai"].includes(protocol);
    if (omni) return { image: true, video: true, audio: true, label: "全能参考" };
    if (isFalTextToVideoModel(id, protocol) || key.includes("text-to-video") || /(?:^|-)t2v(?:-|$)/.test(key)) return { image: false, video: false, audio: false, label: "文生视频" };
    if (key.includes("motion-control")) return { image: true, video: true, audio: false, label: "动作参考" };
    if (key.includes("video-to-video")) return { video: true, label: "视频参考" };
    if (key.includes("image-to-video") || /(?:^|-)i2v(?:-|$)/.test(key)) return { image: true, video: false, audio: false, label: "图生视频" };
    if (key.includes("reference-to-video")) return { image: true, label: "图片参考" };
    if (supportsVideoFrameReferences(id, protocol)) return { image: true, label: "图片参考" };
    return { label: "参考能力待确认" };
}

export function videoModelPickerTags(id: string, protocol: string, metadata?: ProviderModelMetadata) {
    const contract = metadata?.generation_contract;
    if (contract && contract.status !== "ready") return [contract.status === "syncing" ? "规范同步中" : "待适配", contract.reason || "暂不可生成"];
    const configured = configuredVideoContract(metadata);
    if (configured) return [configuredVideoLabels[configured.mode], configured.bindings?.resolution?.values?.join(" / ") || "", configured.mode === "edit_video" ? "时长跟随原片" : videoNeedsSource(configured) ? "需要原视频" : ""].filter(Boolean);
    if (contract?.mode === "motion_transfer") {
        const maxSeconds = contract.mediaLimits?.videos?.maxSeconds;
        return maxSeconds ? ["角色图＋驱动视频", `驱动视频最多 ${maxSeconds} 秒`] : ["角色图＋驱动视频"];
    }
    const gemini = geminiVideoOperation(id, protocol);
    if (gemini) return [gemini === "upscale" ? "720p–4K" : "360p–4K", gemini === "extend" ? "新增3–10秒" : gemini === "reference-to-video" ? "3–15秒 · 最多10图/3视频" : "原片≤15秒", geminiVideoLabels[gemini]];
    if (supportsVideoEditing(id, protocol)) return [id.includes("/pro/") ? "1080p" : "720p", "原视频 3–15秒", "保留原声", "视频编辑"];
    if (isSeedAudioVideoTranslation(id, protocol)) return ["原片 4–360 秒", "30 种目标语言", "视频翻译"];
    const summary = videoModelSummary(id, protocol, metadata);
    const referenceLabel = videoReferenceSupport(id, protocol, metadata).label;
    return summary ? [summary.resolution, summary.duration, !summary.audioKnown ? "音频待确认" : summary.supportsAudio ? "有声" : "无声", referenceLabel] : ["分辨率／时长／音频待确认", referenceLabel];
}

export function videoModelReferenceError(id: string, protocol: string, references: PickerReferences, metadata?: ProviderModelMetadata) {
    if (metadata?.generation_contract) return mediaContractError(metadata) || mediaContractReferences(metadata.generation_contract, references);
    const support = videoReferenceSupport(id, protocol, metadata);
    if (references.hasImageReferences && support.image === false) return "此模型不支持参考图片，请选择图生视频或全能参考模型";
    if (references.hasVideoReferences && support.video === false) return "此模型不支持参考视频，请选择支持视频参考的模型";
    if (references.hasAudioReferences && support.audio === false) return "此模型不支持参考音频，请选择全能参考模型";
    return "";
}
