import { geminiVideoOperation, geminiVideoUsesSourceDuration } from "@/lib/gemini-omni-video";
import { isNanoBanana21Edit } from "@/lib/image-model-capabilities";
import { isSeedAudioVideoTranslation } from "@/lib/seed-audio-video-translation";
import { modelMetadataForConfig, type MediaContract } from "@/lib/openrouter-catalog";
import { supportsVideoFrameReferences } from "@/lib/video-model-capabilities";
import { omniReferenceLimits } from "@/lib/video-reference-mode";
import { channelProtocolForConfig, type AiConfig } from "@/stores/use-config-store";
import type { ComponentProps } from "react";
import { Zap } from "lucide-react";
import type { AdminBillingRule, AdminModelCost } from "@/services/api/admin";

import { normalizeVideoResolutionValue } from "@/components/video-settings-panel";

export function CreditSymbol({ className, ...props }: ComponentProps<"span">) {
    return (
        <span {...props} className={`inline-flex items-center justify-center ${className || ""}`}>
            <Zap className="size-[1em] fill-current" strokeWidth={2.4} />
        </span>
    );
}

export type ModelCreditCost = AdminModelCost;

export function billingRuleUsesResolution(rule: AdminBillingRule | undefined) {
    return rule === "per_image" || rule === "per_second_by_resolution" || rule === "per_second_plus_input_image" || rule === "fal_actual" || rule === "fal_actual_image";
}

function usesReviewedGeminiReserve(model: string) {
    return Boolean(geminiVideoOperation(model)) || model === "google/gemini-omni-flash/v1.2/image-to-video";
}

export function billingRuleRequiresResolution(rule: AdminBillingRule | undefined, hasTiers: boolean, model: string) {
    return rule === "per_second_by_resolution" || hasTiers && (rule === "per_second_plus_input_image" || (rule === "fal_actual" && !usesReviewedGeminiReserve(model)));
}

function configuredBillingRule(items: ModelCreditCost[]) {
    return items.find((item) => item.billingRule)?.billingRule;
}

export function modelCreditRate(modelCosts: ModelCreditCost[] | undefined, model: string, resolution = "", motionTransfer = false) {
    const items = modelCosts?.filter((item) => item.model === model) || [];
    const rule = configuredBillingRule(items);
    const fallback = items.filter((item) => !item.resolution).at(-1);
    if (motionTransfer) return fallback?.billingMode === "fal_actual" && fallback.billingRule === "fal_actual" ? fallback : undefined;
    if (rule) {
        if (!billingRuleUsesResolution(rule)) return fallback;
        const normalize = (value: string) => value.trim().toLowerCase().replace(/p$/, "");
        const tiers = items.filter((item) => item.resolution);
        const key = normalize(resolution);
        if (rule === "fal_actual" && !usesReviewedGeminiReserve(model) && !/^(?:[1-9][0-9]*(?:p|k)?|[1-9][0-9]*x[1-9][0-9]*)$/i.test(resolution.trim())) return;
        const rate = tiers.find((item) => normalize(item.resolution!) === key);
        if (billingRuleRequiresResolution(rule, tiers.length > 0, model)) return rate;
        return rate ?? fallback;
    }
    const value = resolution.trim() ? normalizeVideoResolutionValue(resolution).toLowerCase() : "";
    return items.find((item) => item.resolution && normalizeVideoResolutionValue(item.resolution).toLowerCase() === value) ?? fallback;
}

export function modelCreditCost(modelCosts: ModelCreditCost[] | undefined, model: string, resolution = "") {
    return modelCreditRate(modelCosts, model, resolution)?.credits ?? 0;
}

export const inputImageBillingModel = "xai/grok-imagine-video/v1.5/lite/image-to-video";

type CreditEstimateOptions = {
    channelMode: string;
    modelCosts?: ModelCreditCost[];
    model: string;
    resolution?: string;
    imageResolution?: string;
    imageUpscaleMaxInputs?: number;
    count?: string | number;
    requestCount?: string | number;
    seconds?: string | number;
    sourceVideoSeconds?: number;
    inputVideoDurationsMs?: Array<number | undefined>;
    videoPolicy?: Pick<MediaContract, "autoOutputSeconds" | "videoInputMultiplier" | "mediaLimits" | "mode" | "prechargeBasis" | "outputDurationOffsetSeconds">;
    inputVideoCount?: number;
    inputImageCount?: number;
    templateInputImageCount?: number | (() => number);
};

export function requestCreditCost(options: CreditEstimateOptions) {
    if (options.channelMode !== "remote") return 0;
    const rule = configuredBillingRule(options.modelCosts?.filter((item) => item.model === options.model) || []);
    if (isSeedAudioVideoTranslation(options.model) && rule !== "fal_actual_source_video") return null;
    const motionTransfer = options.videoPolicy?.mode === "motion_transfer";
    const rate = modelCreditRate(options.modelCosts, options.model, rule === "per_image" || rule === "fal_actual_image" ? options.imageResolution ?? options.resolution : options.resolution, motionTransfer);
    if (motionTransfer) {
        if (!rate || !options.sourceVideoSeconds || !Number.isFinite(options.sourceVideoSeconds) || options.sourceVideoSeconds <= 0) return null;
        const offset = options.videoPolicy?.prechargeBasis === "estimated_output_duration" ? options.videoPolicy.outputDurationOffsetSeconds ?? 0 : 0;
        const seconds = Math.max(Math.min(1, options.sourceVideoSeconds), options.sourceVideoSeconds + offset);
        const estimate = Math.round(rate.credits * seconds * 100) / 100;
        return estimate > 0 && Number.isFinite(estimate) ? estimate : null;
    }
    const seconds = Number(options.seconds);
    if (rule) {
        if (!rate) return null;
        const round = (credits: number) => {
            const rounded = Math.round(credits * 100) / 100;
            return rounded > 0 && Number.isFinite(rounded) ? rounded : null;
        };
        if (rule === "fal_actual_image") return round(rate.credits);
        const configuredMode = options.videoPolicy?.mode;
        if (rule === "fal_actual" && (configuredMode === "reference_video" || configuredMode === "edit_video" || configuredMode === "extend_video")) {
            const inputs = options.inputVideoDurationsMs;
            const inputRate = rate.inputVideoCreditsPerSecond;
            const source = options.sourceVideoSeconds;
            if (!inputs || !Number.isFinite(inputRate) || inputRate! <= 0 || inputs.some((value) => !Number.isFinite(value) || value! <= 0) || (configuredMode !== "reference_video" && (!Number.isFinite(source) || source! <= 0))) return null;
            const output = configuredMode === "edit_video" ? options.sourceVideoSeconds : options.seconds === "auto" || seconds === -1 ? options.videoPolicy?.autoOutputSeconds : seconds;
            if (!Number.isFinite(output) || output! <= 0) return null;
            const inputSeconds = inputs.reduce<number>((sum, duration) => sum + (duration || 0) / 1000, 0);
            return round(rate.credits * output! + inputRate! * inputSeconds);
        }
        if (rule === "per_request" || rule === "per_image") {
            if (options.imageUpscaleMaxInputs !== undefined) {
                const inputCount = Number(options.count);
                if (!Number.isInteger(inputCount) || inputCount < 1 || inputCount > options.imageUpscaleMaxInputs) return null;
                return round(rate.credits * (rule === "per_image" ? inputCount : 1));
            }
            const quantity = Math.floor(Math.abs(Number(rule === "per_request" ? options.requestCount : options.count)));
            const count = Number.isFinite(quantity) ? Math.max(1, Math.min(15, quantity)) : 1;
            return round(rate.credits * count);
        }
        let duration = rule === "fal_actual_source_video" ? Number(options.sourceVideoSeconds)
            : rule === "fal_actual" && geminiVideoUsesSourceDuration(options.model) ? 15 : seconds;
        const policy = rule === "fal_actual" && (options.videoPolicy?.mediaLimits || options.videoPolicy?.autoOutputSeconds) ? options.videoPolicy : undefined;
        if (policy && (options.seconds === "auto" || seconds === -1)) duration = policy.autoOutputSeconds ?? NaN;
        if (!Number.isFinite(duration) || duration <= 0) return null;
        if (policy && options.inputVideoCount) {
            const limits = policy.mediaLimits?.videos;
            if (!limits?.maxItems || !limits.totalSeconds || !limits.maxSeconds || options.inputVideoCount > limits.maxItems) return null;
            duration = (duration + Math.min(limits.totalSeconds, options.inputVideoCount * limits.maxSeconds)) * (policy.videoInputMultiplier || 1);
        }
        if (rule !== "per_second_plus_input_image") return round(rate.credits * duration);
        const images = typeof options.templateInputImageCount === "function" ? options.templateInputImageCount() : options.templateInputImageCount ?? options.inputImageCount ?? 0;
        return round(rate.credits * duration + (rate.inputImageCredits ?? 0) * images);
    }
    const sourceDurationReserve = rate?.billingMode === "fal_actual" && geminiVideoUsesSourceDuration(options.model);
    const count = sourceDurationReserve ? 15 : options.seconds !== undefined && seconds === -1 ? 15 : Math.max(1, Math.floor(Math.abs(Number(options.seconds ?? options.count)) || 1));
    const images = options.model !== inputImageBillingModel || options.seconds === undefined || !Number.isFinite(options.inputImageCount) ? 0 : Math.min(1, Math.max(0, Math.floor(options.inputImageCount!)));
    return Math.round(((rate?.credits ?? 0) * count + (rate?.inputImageCredits ?? 0) * images) * 100) / 100;
}

export function imageCreditResolution(config: AiConfig): string | undefined {
    if (isNanoBanana21Edit(config.model, channelProtocolForConfig(config))) {
        if (config.quality === "low") return "1k";
        if (config.quality === "medium") return "2k";
        if (config.quality === "high") return "4k";
        if (["2048x2048", "2048x1152", "1152x2048", "3136x1344"].includes(config.size)) return "2k";
        if (["3840x2160", "2160x3840", "6272x2688"].includes(config.size)) return "4k";
    }
    const resolution = modelMetadataForConfig(config, config.model, "image")?.generation_contract?.bindings?.resolution?.default;
    if (typeof resolution === "string" || typeof resolution === "number") return String(resolution);
    return /^\d+x\d+$/i.test(config.size) ? config.size : undefined;
}

export type VideoBillingInput = { referenceImages: unknown[]; firstFrame?: unknown; lastFrame?: unknown };

export function estimateCanvasVideoInputImages(config: AiConfig, input: VideoBillingInput) {
    const frames = Number(Boolean(input.firstFrame)) + Number(Boolean(input.lastFrame));
    if (omniReferenceLimits(config)) {
        const referenceMode = config.videoReferenceMode || (frames ? "frames" : "omni");
        return referenceMode === "frames" ? frames : Math.min(input.referenceImages.length, 10);
    }
    const sendsFramesSeparately = supportsVideoFrameReferences(config.model, channelProtocolForConfig(config));
    return sendsFramesSeparately ? Math.min(input.referenceImages.length, 10) + frames : Math.min(input.referenceImages.length + frames, 10);
}
