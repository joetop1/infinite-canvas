"use client";

import { configuredVideoContract, configuredVideoDuration, configuredVideoInputDurations, configuredVideoResolution, mediaContractReferenceError, motionTransferInputError, videoNeedsSource } from "@/lib/media-contract";
import { isSeedAudioVideoTranslation, supportsSeedAudioTargetLanguage } from "@/lib/seed-audio-video-translation";
import { configuredCanvasVideoInput, type NodeGenerationContext } from "./canvas-node-generation";
import { geminiVideoUsesSourceDuration } from "@/lib/gemini-omni-video";
import { imageUpscaleContract, imageUpscaleResolution } from "@/lib/image-model-capabilities";
import { nativeImageContract, nativeImageFieldValue, nativeImageInputError } from "@/lib/native-image";
import { modelMetadataForConfig } from "@/lib/openrouter-catalog";
import { imagePricingRuleForModel, imagePricingSummary } from "@/lib/image-pricing";

import type { CSSProperties } from "react";
import { Image as ImageIcon, LoaderCircle, MessageSquare, Music2, Play, Settings2, Video } from "lucide-react";
import { Button, Segmented } from "antd";

import { ModelPicker } from "@/components/model-picker";
import { isAutoDLConfig } from "@/lib/autodl";
import { channelProtocolForConfig, defaultConfig, useConfigStore, useEffectiveConfig, type AiConfig } from "@/stores/use-config-store";
import { isFalTextToVideoModel } from "@/lib/video-model-capabilities";
import { CreditSymbol, estimateCanvasVideoInputImages, imageCreditResolution, modelCreditRate, requestCreditCost, } from "@/constant/credits";
import { canvasThemes } from "@/lib/canvas-theme";
import { useThemeStore } from "@/stores/use-theme-store";
import { CanvasImageSettingsPopover } from "./canvas-image-settings-popover";
import { CanvasCameraControl } from "./canvas-camera-control";
import { CanvasAudioSettingsPopover, type CanvasAudioSettingKey } from "./canvas-audio-settings-popover";
import { CanvasVideoSettingsPopover, type CanvasVideoFrameOption, type CanvasVideoResourceOption } from "./canvas-video-settings-popover";
import type { CanvasGenerationMode, CanvasNodeData, CanvasNodeMetadata } from "../types";

type CanvasConfigNodePanelProps = {
    node: CanvasNodeData;
    isRunning: boolean;
    inputSummary: { textCount: number; imageCount: number; videoCount: number; audioCount: number };
    videoFrameOptions?: CanvasVideoFrameOption[];
    videoResourceOptions?: CanvasVideoResourceOption[];
    readVideoBillingInput: (prompt: string, motionTransfer?: boolean, allImageMedia?: boolean) => NodeGenerationContext;
    onConfigChange: (nodeId: string, patch: Partial<CanvasNodeMetadata>) => void;
    onGenerate: (nodeId: string) => void;
    onComposerToggle: () => void;
};

export function CanvasConfigNodePanel({ node, isRunning, inputSummary, videoFrameOptions = [], videoResourceOptions = [], readVideoBillingInput, onConfigChange, onGenerate, onComposerToggle }: CanvasConfigNodePanelProps) {
    const globalConfig = useEffectiveConfig();
    const modelCosts = useConfigStore((state) => state.publicSettings?.modelChannel.modelCosts);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const mode = node.metadata?.generationMode || "image";
    const config = buildNodeConfig(globalConfig, node, mode);
    const imagePricing = mode === "image" && config.channelMode === "remote" ? imagePricingRuleForModel(modelCosts, config.model) : undefined;
    const videoTranslation = mode === "video" && !node.metadata?.workflowRef && isSeedAudioVideoTranslation(config.model, channelProtocolForConfig(config));
    const count = Math.max(1, Math.min(15, Math.floor(Math.abs(Number(config.count)) || 1)));
    const imageMetadata = mode === "image" && !node.metadata?.workflowRef ? modelMetadataForConfig(config, config.model, "image") : undefined;
    const imageUpscale = imageUpscaleContract(imageMetadata);
    const nativeImage = nativeImageContract(imageMetadata);
    const nativeResolution = nativeImage ? nativeImageFieldValue(nativeImage, "resolution", config.quality) : undefined;
    const nativeRate = nativeImage && config.channelMode === "remote" ? modelCreditRate(modelCosts, config.model, nativeResolution) : undefined;
    const nativeActualBilling = nativeRate?.billingRule === "fal_actual_image";
    const nativeInput = nativeImage ? readVideoBillingInput(node.metadata?.composerContent ?? node.metadata?.prompt ?? "", false, true) : undefined;
    const nativeError = nativeImage && nativeInput ? nativeImageInputError(nativeImage, { prompt: nativeInput.prompt, imageCount: nativeInput.referenceImages.length, videos: nativeInput.referenceVideos, task: config.imageTask }) : "";
    const videoMetadata = mode === "video" && !node.metadata?.workflowRef ? modelMetadataForConfig(config, config.model) : undefined;
    const videoPolicy = videoMetadata?.generation_contract;
    const configuredVideo = configuredVideoContract(videoMetadata);
    const configuredContext = configuredVideo ? readVideoBillingInput(node.metadata?.composerContent ?? node.metadata?.prompt ?? "", false, true) : undefined;
    const configuredInput = configuredVideo && configuredContext ? configuredCanvasVideoInput(configuredVideo, configuredContext, node.metadata?.videoSourceNodeId) : undefined;
    const configuredError = configuredInput ? mediaContractReferenceError(videoMetadata, configuredInput) || (configuredVideo?.bindings?.prompt?.required && !configuredContext?.prompt.trim() ? "请输入视频提示词" : "") : "";
    const motionTransfer = videoPolicy?.mode === "motion_transfer";
    const motionInput = motionTransfer ? readVideoBillingInput("", true) : undefined;
    const motionError = motionInput ? motionTransferInputError({ ...motionInput, references: motionInput.referenceImages, videoReferences: motionInput.referenceVideos, audioReferences: motionInput.referenceAudios }) : "";
    const sourceVideos = motionInput?.referenceVideos ?? (videoTranslation ? readVideoBillingInput("").referenceVideos : undefined);
    const sourceDurationMs = configuredInput ? configuredInput.sourceVideo?.durationMs : sourceVideos?.length === 1 ? sourceVideos[0].durationMs : undefined;
    const videoResolution = configuredVideo ? configuredVideoResolution(configuredVideo, config.vquality) : config.vquality;
    const credits = requestCreditCost({
        channelMode: config.channelMode,
        modelCosts,
        model: config.model,
        resolution: mode === "video" ? videoResolution : undefined,
        imageResolution: mode === "image" ? nativeResolution || imageUpscaleResolution(imageMetadata, config.quality) || imageCreditResolution(config) : undefined,
        imageUpscaleMaxInputs: imageUpscale ? imageUpscale.maxReferences ?? 1 : undefined,
        count: mode === "image" ? imageUpscale ? inputSummary.imageCount : count : 1,
        requestCount: mode === "image" && !imageUpscale && !nativeImage ? count : 1,
        seconds: mode === "video" ? configuredVideo ? configuredVideoDuration(configuredVideo, config.videoSeconds) : config.videoSeconds : undefined,
        sourceVideoSeconds: sourceDurationMs ? sourceDurationMs / 1000 : undefined,
        inputVideoDurationsMs: configuredInput ? configuredVideoInputDurations(configuredInput.sourceVideo, configuredInput.videoReferences) : undefined,
        videoPolicy,
        inputVideoCount: videoPolicy?.mediaLimits?.videos ? readVideoBillingInput(node.metadata?.composerContent ?? node.metadata?.prompt ?? "").referenceVideos.length : undefined,
        inputImageCount: Number(inputSummary.imageCount > 0 || Boolean(node.metadata?.firstFrameNodeId)),
        templateInputImageCount: () => estimateCanvasVideoInputImages({ ...config, videoReferenceMode: node.metadata?.videoReferenceMode }, readVideoBillingInput(node.metadata?.composerContent ?? node.metadata?.prompt ?? "")),
    });
    const billingRate = mode === "video" && !node.metadata?.workflowRef && config.channelMode === "remote" ? modelCreditRate(modelCosts, config.model, videoResolution, motionTransfer) : undefined;
    const actualBilling = billingRate?.billingMode === "fal_actual";
    const sourceBilling = billingRate?.billingRule === "fal_actual_source_video";
    const chipStyle = { background: theme.node.fill, borderColor: theme.node.stroke, color: theme.node.text };
    const hasAnyInput = Boolean(inputSummary.textCount || inputSummary.imageCount || inputSummary.videoCount || inputSummary.audioCount);
    const hasComposerContent = Boolean((node.metadata?.composerContent ?? node.metadata?.prompt ?? "").trim());
    const canGenerate = configuredVideo ? !configuredError : nativeImage ? !nativeError : imageUpscale ? inputSummary.imageCount > 0 && inputSummary.imageCount <= (imageUpscale.maxReferences || 1) : motionTransfer ? !motionError : videoTranslation ? sourceVideos?.length === 1 && supportsSeedAudioTargetLanguage(config.videoTargetLanguage) : (mode !== "text" && Boolean(node.metadata?.workflowRef)) || hasComposerContent || (mode === "audio" ? inputSummary.textCount > 0 : hasAnyInput);
    const falTextVideoBlocked = mode === "video" && !node.metadata?.workflowRef && inputSummary.imageCount > 0 && isFalTextToVideoModel(config.model, channelProtocolForConfig({ ...config, model: config.model, videoModel: config.model }));

    return (
        <div className="flex h-full w-full cursor-move flex-col px-3 pb-3 pt-7 text-sm" style={{ color: theme.node.text }} onWheel={(event) => event.stopPropagation()}>
            <div className="mb-2 flex items-center justify-between gap-3">
                <div className="shrink-0 text-sm font-semibold">生成配置</div>
                <div className="cursor-default" onMouseDown={(event) => event.stopPropagation()}>
                    <Segmented
                        size="small"
                        className="canvas-config-mode !rounded-md !p-0.5"
                        value={mode}
                        onChange={(value) => onConfigChange(node.id, modePatch(globalConfig, value as CanvasGenerationMode))}
                        options={[
                            {
                                value: "image",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <ImageIcon className="size-3.5" />
                                        生图
                                    </span>
                                ),
                            },
                            {
                                value: "text",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <MessageSquare className="size-3.5" />
                                        文本
                                    </span>
                                ),
                            },
                            {
                                value: "video",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <Video className="size-3.5" />
                                        视频
                                    </span>
                                ),
                            },
                            {
                                value: "audio",
                                label: (
                                    <span className="inline-flex items-center gap-1">
                                        <Music2 className="size-3.5" />
                                        音频
                                    </span>
                                ),
                            },
                        ]}
                    />
                </div>
            </div>

            <div className="mb-2 flex flex-wrap gap-1.5">
                {motionTransfer ? <><InputChip label="角色图" value={`${motionInput?.referenceImages.length ?? 0} 张`} style={chipStyle} /><InputChip label="驱动视频" value={`${sourceVideos?.length ?? 0} 段`} style={chipStyle} /></> : videoTranslation ? <InputChip label="原视频" value={`${sourceVideos?.length || 0} 个`} style={chipStyle} /> : <>
                <InputChip label="提示词" value={`${inputSummary.textCount} 个`} style={chipStyle} />
                <InputChip label="参考图" value={`${inputSummary.imageCount} 张`} style={chipStyle} />
                {videoNeedsSource(configuredVideo) && <InputChip label="原视频" value={configuredInput?.sourceVideo ? "已选择" : "待选择"} style={chipStyle} />}
                <InputChip label="参考视频" value={`${configuredInput?.videoReferences.length ?? inputSummary.videoCount} 个`} style={chipStyle} />
                <InputChip label="参考音频" value={`${inputSummary.audioCount} 个`} style={chipStyle} />
                <button type="button" className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px]" style={chipStyle} onMouseDown={(event) => event.stopPropagation()} onClick={onComposerToggle}>
                    <Settings2 className="size-3.5" />
                    组装提示词
                </button>
                </>}
            </div>

            <div className={`mb-2 grid min-w-0 cursor-default items-center gap-2 ${nativeImage ? "grid-cols-[minmax(0,1fr)_148px]" : mode === "image" || (mode === "video" && !videoTranslation && !motionTransfer) ? "grid-cols-[minmax(0,1fr)_148px_92px]" : mode === "audio" || videoTranslation || motionTransfer ? "grid-cols-[minmax(0,1fr)_148px]" : "grid-cols-1"}`} onMouseDown={(event) => event.stopPropagation()}>
                <ModelPicker className="canvas-compact-control h-10" config={config} value={config.model} channelId={modelChannelId(config, mode)} workflowRef={node.metadata?.workflowRef} onWorkflowChange={mode === "text" ? undefined : (workflowRef) => onConfigChange(node.id, { workflowRef })} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability={mode} hasImageReferences={(mode === "video" || mode === "image") && inputSummary.imageCount > 0} hasVideoReferences={mode === "video" && inputSummary.videoCount > 0} hasAudioReferences={mode === "video" && inputSummary.audioCount > 0} onMissingConfig={() => openConfigDialog(true)} fullWidth />
                {mode === "video" ? (
                    <CanvasVideoSettingsPopover config={config} placement="topRight" buttonClassName="canvas-compact-control !h-10 !w-full !justify-start !rounded-lg !px-2" frameOptions={videoFrameOptions} resourceOptions={videoResourceOptions} metadata={node.metadata} firstFrameNodeId={node.metadata?.firstFrameNodeId} lastFrameNodeId={node.metadata?.lastFrameNodeId} onFrameChange={(patch) => onConfigChange(node.id, patch)} onMetadataChange={(patch) => onConfigChange(node.id, patch)} onConfigChange={(key, value) => onConfigChange(node.id, videoConfigPatch(key, value))} />
                ) : mode === "image" ? (
                    <CanvasImageSettingsPopover config={node.metadata?.workflowRef ? { ...config, model: "" } : config} placement="topRight" autoAdjustOverflow={false} buttonClassName="canvas-compact-control !h-10 !w-full !justify-start !rounded-lg !px-2" onConfigChange={(key, value) => onConfigChange(node.id, key === "count" ? { count: Number(value) || 1 } : { [key]: value })} />
                ) : mode === "audio" ? (
                    <CanvasAudioSettingsPopover config={config} resourceOptions={videoResourceOptions} metadata={node.metadata} onMetadataChange={(patch) => onConfigChange(node.id, patch)} placement="topRight" buttonClassName="canvas-compact-control !h-10 !w-full !justify-start !rounded-lg !px-2" onConfigChange={(key, value) => onConfigChange(node.id, audioConfigPatch(key, value))} />
                ) : null}
                {(mode === "image" && !nativeImage) || (mode === "video" && !videoTranslation && !motionTransfer) ? (
                    <CanvasCameraControl value={node.metadata?.cameraControl} onChange={(cameraControl) => onConfigChange(node.id, { cameraControl })} buttonClassName="canvas-compact-control !h-10 !w-full !justify-start !rounded-lg !px-2" />
                ) : null}
            </div>

            <Button
                type="primary"
                className="mt-auto !h-9 !w-full !cursor-pointer !rounded-lg"
                disabled={isRunning || !canGenerate || falTextVideoBlocked}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={() => onGenerate(node.id)}
            >
                <span className="inline-flex items-center gap-1.5">
                    <span className="inline-flex items-center gap-1">
                        {node.metadata?.workflowRef ? "工作流" : imagePricing ? (imagePricing === "image_result_count" ? "预扣" : "按档计费") : <>{actualBilling || nativeActualBilling ? "预扣" : null}{credits === null ? "估价待确认" : <><CreditSymbol />{credits.toLocaleString()}</>}</>}
                    </span>
                    {isRunning ? <LoaderCircle className="size-4 animate-spin" /> : <Play className="size-4" />}
                    <span>开始生成</span>
                </span>
            </Button>
            {nativeError && <div className="mt-1 text-[11px] opacity-70">{nativeError}</div>}
            {configuredError && <div className="mt-1 text-[11px] opacity-70">{configuredError}</div>}
            {nativeActualBilling && <div className="mt-1 text-[11px] opacity-70">按 Fal 实际账单 × {nativeRate.billingMultiplier ?? 1.5} 结算，多退少补。</div>}
            {imagePricing && !node.metadata?.workflowRef ? <div className="mt-1 text-[11px] opacity-70">{imagePricingSummary(imagePricing)}</div> : null}
            {actualBilling ? <div className="mt-1 text-[11px] opacity-70">{configuredVideo ? credits === null ? "输入与输出分项预扣，以服务端核验时长后计算为准" : "输入与输出分项预扣估算" : sourceBilling && billingRate ? `按原视频时长预扣（${billingRate.credits} 点／秒）` : motionTransfer ? videoPolicy?.prechargeBasis === "estimated_output_duration" ? "按预计成片时长预扣" : "按驱动视频时长预扣" : geminiVideoUsesSourceDuration(config.model) ? "按15秒保守预扣视频费用" : "视频部分预扣估算"}，待官方完整账单 × {billingRate?.billingMultiplier} 倍结算，多退少补{!billingRate?.billingRule || billingRate.inputTokenCreditsPerMillion !== undefined ? "，输入 Token 用量另以账单为准" : ""}。</div> : null}
            {motionError ? <div className="mt-1 text-xs opacity-70">{motionError}</div> : null}
            {falTextVideoBlocked ? <div className="mt-1 text-xs text-red-500">当前文生视频模型不支持参考图，已阻止生成；请改选图生视频或参考图生视频模型。</div> : null}
        </div>
    );
}

function InputChip({ label, value, style }: { label: string; value: string; style: CSSProperties }) {
    return (
        <div className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[11px]" style={style}>
            <span>{label}</span>
            <span className="font-medium">{value}</span>
        </div>
    );
}

function buildNodeConfig(globalConfig: AiConfig, node: CanvasNodeData, mode: CanvasGenerationMode): AiConfig {
    const defaultModel = mode === "image" ? globalConfig.imageModel : mode === "video" ? globalConfig.videoModel : mode === "audio" ? globalConfig.audioModel : globalConfig.textModel;
    const channelId = node.metadata?.channelId || "";
    const imageChannelId = mode === "image" ? channelId || globalConfig.imageChannelId : globalConfig.imageChannelId;
    const videoChannelId = mode === "video" ? channelId || globalConfig.videoChannelId : globalConfig.videoChannelId;
    const textChannelId = mode === "text" ? channelId || globalConfig.textChannelId : globalConfig.textChannelId;
    const audioChannelId = mode === "audio" ? channelId || globalConfig.audioChannelId : globalConfig.audioChannelId;
    const activeChannelId = mode === "image" ? imageChannelId : mode === "video" ? videoChannelId : mode === "text" ? textChannelId : mode === "audio" ? audioChannelId || globalConfig.activeChannelId : globalConfig.activeChannelId;
    return {
        ...globalConfig,
        model: node.metadata?.model || defaultModel || (mode === "audio" ? defaultConfig.audioModel : globalConfig.model || defaultConfig.model),
        activeChannelId,
        imageChannelId,
        videoChannelId,
        textChannelId,
        audioChannelId,
        quality: node.metadata?.quality || globalConfig.quality || defaultConfig.quality,
        imageTask: node.metadata?.imageTask ?? globalConfig.imageTask,
        imageTarget: node.metadata?.imageTarget ?? globalConfig.imageTarget,
        imageAspectRatio: node.metadata?.imageAspectRatio ?? globalConfig.imageAspectRatio,
        imageOutputFormat: node.metadata?.imageOutputFormat ?? globalConfig.imageOutputFormat,
        size: node.metadata?.size || (mode === "video" ? globalConfig.videoSize || defaultConfig.videoSize : globalConfig.size || defaultConfig.size),
        videoTargetLanguage: node.metadata?.videoTargetLanguage ?? globalConfig.videoTargetLanguage,
        videoSeconds: isAutoDLConfig({ ...globalConfig, activeChannelId, videoChannelId }, node.metadata?.model || defaultModel) ? node.metadata?.seconds ?? globalConfig.videoSeconds : node.metadata?.seconds || globalConfig.videoSeconds || defaultConfig.videoSeconds,
        vquality: node.metadata?.vquality || globalConfig.vquality || defaultConfig.vquality,
        videoMode: node.metadata?.mode || globalConfig.videoMode || defaultConfig.videoMode,
        videoNegativePrompt: node.metadata?.negativePrompt || globalConfig.videoNegativePrompt || defaultConfig.videoNegativePrompt,
        videoMultiShot: node.metadata?.multiShot || globalConfig.videoMultiShot || defaultConfig.videoMultiShot,
        videoShotType: node.metadata?.shotType || globalConfig.videoShotType || defaultConfig.videoShotType,
        videoGenerateAudio: node.metadata?.generateAudio || globalConfig.videoGenerateAudio || defaultConfig.videoGenerateAudio,
        videoCharacterOrientation: node.metadata?.characterOrientation || globalConfig.videoCharacterOrientation || defaultConfig.videoCharacterOrientation,
        videoWatermark: node.metadata?.watermark || globalConfig.videoWatermark || defaultConfig.videoWatermark,
        audioVoice: node.metadata?.audioVoice || globalConfig.audioVoice || defaultConfig.audioVoice,
        audioFormat: node.metadata?.audioFormat || globalConfig.audioFormat || defaultConfig.audioFormat,
        audioSpeed: node.metadata?.audioSpeed || globalConfig.audioSpeed || defaultConfig.audioSpeed,
        audioInstructions: node.metadata?.audioInstructions || globalConfig.audioInstructions || defaultConfig.audioInstructions,
        grokTtsVoice: node.metadata?.grokTtsVoice || globalConfig.grokTtsVoice || defaultConfig.grokTtsVoice,
        grokTtsLanguage: node.metadata?.grokTtsLanguage || globalConfig.grokTtsLanguage || defaultConfig.grokTtsLanguage,
        grokTtsFormat: node.metadata?.grokTtsFormat || globalConfig.grokTtsFormat || defaultConfig.grokTtsFormat,
        grokTtsSpeed: node.metadata?.grokTtsSpeed || globalConfig.grokTtsSpeed || defaultConfig.grokTtsSpeed,
        glmTtsVoice: node.metadata?.glmTtsVoice || globalConfig.glmTtsVoice || defaultConfig.glmTtsVoice,
        glmTtsFormat: node.metadata?.glmTtsFormat || globalConfig.glmTtsFormat || defaultConfig.glmTtsFormat,
        glmTtsSpeed: node.metadata?.glmTtsSpeed || globalConfig.glmTtsSpeed || defaultConfig.glmTtsSpeed,
        mimoTtsVoice: node.metadata?.mimoTtsVoice || globalConfig.mimoTtsVoice || defaultConfig.mimoTtsVoice,
        mimoTtsFormat: node.metadata?.mimoTtsFormat || globalConfig.mimoTtsFormat || defaultConfig.mimoTtsFormat,
        mimoVoiceDesignPrompt: node.metadata?.mimoVoiceDesignPrompt || globalConfig.mimoVoiceDesignPrompt || defaultConfig.mimoVoiceDesignPrompt,
        geminiTtsVoice: node.metadata?.geminiTtsVoice || globalConfig.geminiTtsVoice || defaultConfig.geminiTtsVoice,
        miniMaxTtsVoice: node.metadata?.miniMaxTtsVoice || globalConfig.miniMaxTtsVoice || defaultConfig.miniMaxTtsVoice,
        miniMaxTtsFormat: node.metadata?.miniMaxTtsFormat || globalConfig.miniMaxTtsFormat || defaultConfig.miniMaxTtsFormat,
        miniMaxTtsSpeed: node.metadata?.miniMaxTtsSpeed || globalConfig.miniMaxTtsSpeed || defaultConfig.miniMaxTtsSpeed,
        ucloudTtsVoice: node.metadata?.ucloudTtsVoice || globalConfig.ucloudTtsVoice || defaultConfig.ucloudTtsVoice,
        ucloudTtsLanguage: node.metadata?.ucloudTtsLanguage || globalConfig.ucloudTtsLanguage || defaultConfig.ucloudTtsLanguage,
        ucloudTtsSpeed: node.metadata?.ucloudTtsSpeed || globalConfig.ucloudTtsSpeed || defaultConfig.ucloudTtsSpeed,
        count: String(node.metadata?.count || (mode === "image" ? globalConfig.canvasImageCount || globalConfig.count : globalConfig.count) || defaultConfig.count),
    };
}

function modelChannelId(config: AiConfig, mode: CanvasGenerationMode) {
    if (mode === "image") return config.imageChannelId;
    if (mode === "video") return config.videoChannelId;
    if (mode === "text") return config.textChannelId;
    return config.audioChannelId || config.activeChannelId;
}

function modePatch(config: AiConfig, mode: CanvasGenerationMode): Partial<CanvasNodeMetadata> {
    if (mode === "image") return { generationMode: mode, model: config.imageModel, channelId: config.imageChannelId, workflowRef: config.imageWorkflowRef };
    if (mode === "video") return { generationMode: mode, model: config.videoModel, channelId: config.videoChannelId, workflowRef: config.videoWorkflowRef };
    if (mode === "text") return { generationMode: mode, model: config.textModel, channelId: config.textChannelId, workflowRef: undefined };
    return { generationMode: mode, model: config.audioModel, channelId: config.audioChannelId || config.activeChannelId, workflowRef: config.audioWorkflowRef };
}

function videoConfigPatch(key: keyof AiConfig, value: string) {
    if (key === "videoSeconds") return { seconds: value };
    if (key === "videoMode") return { mode: value };
    if (key === "videoNegativePrompt") return { negativePrompt: value };
    if (key === "videoMultiShot") return { multiShot: value };
    if (key === "videoShotType") return { shotType: value };
    if (key === "videoGenerateAudio") return { generateAudio: value };
    if (key === "videoCharacterOrientation") return { characterOrientation: value };
    if (key === "videoWatermark") return { watermark: value };
    return { [key]: value };
}

function audioConfigPatch(key: CanvasAudioSettingKey, value: string): Partial<CanvasNodeMetadata> {
    return { [key]: value } as Partial<CanvasNodeMetadata>;
}
