import { geminiVideoUsesSourceDuration } from "@/lib/gemini-omni-video";
import type { ComponentProps } from "react";
import { Zap } from "lucide-react";

import { normalizeVideoResolutionValue } from "@/components/video-settings-panel";

export function CreditSymbol({ className, ...props }: ComponentProps<"span">) {
    return (
        <span {...props} className={`inline-flex items-center justify-center ${className || ""}`}>
            <Zap className="size-[1em] fill-current" strokeWidth={2.4} />
        </span>
    );
}

export type ModelCreditCost = {
    model: string;
    resolution?: string;
    credits: number;
    inputImageCredits?: number;
    billingMode?: "fal_actual";
    billingMultiplier?: number;
    inputTokenCreditsPerMillion?: number;
};

export function modelCreditRate(modelCosts: ModelCreditCost[] | undefined, model: string, resolution = "") {
    const items = modelCosts?.filter((item) => item.model === model) || [];
    const value = resolution.trim() ? normalizeVideoResolutionValue(resolution).toLowerCase() : "";
    return items.find((item) => item.resolution && normalizeVideoResolutionValue(item.resolution).toLowerCase() === value)
        || items.filter((item) => !item.resolution).at(-1);
}

export function modelCreditCost(modelCosts: ModelCreditCost[] | undefined, model: string, resolution = "") {
    return modelCreditRate(modelCosts, model, resolution)?.credits ?? 0;
}

export const inputImageBillingModel = "xai/grok-imagine-video/v1.5/lite/image-to-video";

export function requestCreditCost(options: { channelMode: string; modelCosts?: ModelCreditCost[]; model: string; resolution?: string; count?: string | number; seconds?: string | number; inputImageCount?: number }) {
    if (options.channelMode !== "remote") return 0;
    const seconds = Number(options.seconds);
    const sourceDurationReserve = modelCreditRate(options.modelCosts, options.model, options.resolution)?.billingMode === "fal_actual" && geminiVideoUsesSourceDuration(options.model);
    const count = sourceDurationReserve ? 15 : options.seconds !== undefined && seconds === -1 ? 15 : Math.max(1, Math.floor(Math.abs(Number(options.seconds ?? options.count)) || 1));
    const rate = modelCreditRate(options.modelCosts, options.model, options.resolution);
    const images = options.model !== inputImageBillingModel || options.seconds === undefined || !Number.isFinite(options.inputImageCount) ? 0 : Math.min(1, Math.max(0, Math.floor(options.inputImageCount!)));
    return Math.round(((rate?.credits ?? 0) * count + (rate?.inputImageCredits ?? 0) * images) * 100) / 100;
}
