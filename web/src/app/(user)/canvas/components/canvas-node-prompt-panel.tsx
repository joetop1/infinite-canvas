"use client";

import { configuredVideoContract, configuredVideoDuration, configuredVideoInputDurations, configuredVideoResolution, mediaContractReferenceError, motionTransferInputError } from "@/lib/media-contract";
import { isSeedAudioVideoTranslation, supportsSeedAudioTargetLanguage } from "@/lib/seed-audio-video-translation";
import { configuredCanvasVideoInput, type NodeGenerationContext } from "./canvas-node-generation";
import { geminiVideoOperation, geminiVideoUsesSourceDuration } from "@/lib/gemini-omni-video";

import { imageModelCapabilityError, imageUpscaleContract, imageUpscaleResolution } from "@/lib/image-model-capabilities";
import { nativeImageContract, nativeImageFieldValue, nativeImageInputError } from "@/lib/native-image";
import { supportsVideoEditing } from "@/lib/video-editing";

import { modelMetadataForConfig } from "@/lib/openrouter-catalog";

import { useEffect, useState } from "react";
import { ArrowUp, LoaderCircle, Maximize2, Square } from "lucide-react";
import { Button, Modal, Tooltip } from "antd";

import { ModelPicker } from "@/components/model-picker";
import { useAutoDLWorkflow } from "@/hooks/use-autodl-workflow";
import { getAutoDLCapabilities, isAutoDLConfig } from "@/lib/autodl";
import { channelProtocolForConfig, defaultConfig, resolveModelForCapability, useConfigStore, useEffectiveConfig, type AiConfig } from "@/stores/use-config-store";
import { omniReferenceLimits } from "@/lib/video-reference-mode";
import { videoModelReferenceError } from "@/lib/model-picker-display";
import { CreditSymbol, estimateCanvasVideoInputImages, imageCreditResolution, modelCreditRate, requestCreditCost, } from "@/constant/credits";
import { imagePricingRuleForModel, imagePricingSummary } from "@/lib/image-pricing";
import { canvasThemes } from "@/lib/canvas-theme";
import { useThemeStore } from "@/stores/use-theme-store";
import { CanvasImageSettingsPopover } from "./canvas-image-settings-popover";
import { CanvasCameraControl } from "./canvas-camera-control";
import { CanvasPromptLibrary } from "./canvas-prompt-library";
import { CanvasAudioSettingsPopover, type CanvasAudioSettingKey } from "./canvas-audio-settings-popover";
import { CanvasPromptChipInput } from "./canvas-prompt-chip-input";
import { CanvasNodeReferenceBar } from "./canvas-node-reference-bar";
import { CanvasVideoSettingsPopover, type CanvasVideoFrameOption, type CanvasVideoResourceOption } from "./canvas-video-settings-popover";
import { CanvasNodeType, type CanvasGenerationMode, type CanvasNodeData, type CanvasNodeMetadata } from "../types";
import { PANORAMA_IMAGE_SIZE, isCanvasImageNodeType, isPanoramaNodeType } from "../utils/canvas-panorama";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";

export type { CanvasVideoFrameOption };

export type CanvasNodeGenerationMode = CanvasGenerationMode;

type CanvasNodePromptPanelProps = {
    node: CanvasNodeData;
    isRunning: boolean;
    onPromptChange: (nodeId: string, prompt: string) => void;
    onConfigChange: (nodeId: string, patch: Partial<CanvasNodeData["metadata"]>) => void;
    onGenerate: (nodeId: string, mode: CanvasNodeGenerationMode, prompt: string) => void;
    onStop: (nodeId: string) => void;
    mentionReferences?: CanvasResourceReference[];
    connectedNodes?: CanvasNodeData[];
    onDisconnectReference?: (fromNodeId: string, toNodeId: string) => void;
    movableReferenceIds?: ReadonlySet<string>;
    onMoveReference?: (nodeId: string, movedId: string, targetId: string) => void;
    onStartReferenceSelection?: (nodeId: string) => void;
    videoFrameOptions?: CanvasVideoFrameOption[];
    videoResourceOptions?: CanvasVideoResourceOption[];
    readVideoBillingInput: (prompt: string, motionTransfer?: boolean, allImageMedia?: boolean) => NodeGenerationContext;
    onImageSettingsOpenChange?: (open: boolean) => void;
};

export function CanvasNodePromptPanel({ node, isRunning, onPromptChange, onConfigChange, onGenerate, onStop, mentionReferences = [], connectedNodes = [], videoFrameOptions = [], videoResourceOptions = [], readVideoBillingInput, onDisconnectReference, movableReferenceIds, onMoveReference, onStartReferenceSelection, onImageSettingsOpenChange }: CanvasNodePromptPanelProps) {
    const globalConfig = useEffectiveConfig();
    const modelCosts = useConfigStore((state) => state.publicSettings?.modelChannel.modelCosts);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const mode = defaultMode(node.type);
    const config = buildNodeConfig(globalConfig, node, mode);
    const videoTranslation = mode === "video" && !node.metadata?.workflowRef && isSeedAudioVideoTranslation(config.model, channelProtocolForConfig(config));
    const { data: autodlWorkflow } = useAutoDLWorkflow(config, mode === "video" ? config.model : "");
    const isPanorama = isPanoramaNodeType(node.type);
    const textOverwrite = node.type === CanvasNodeType.Text && globalConfig.nodeRegenerateBehavior === "overwrite" && Boolean(node.metadata?.clientTaskId);
    const mediaLoading = (isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio || textOverwrite) && node.metadata?.status === "loading";
    const isStopping = node.metadata?.status === "stopping";
    const stopFailed = isStopping && Boolean(node.metadata?.errorDetails);
    const canStop = Boolean(node.metadata?.clientTaskId) && !node.metadata?.isBatchRoot && (mediaLoading || stopFailed);
    const generating = (isRunning && node.metadata?.status !== "stopped") || mediaLoading;
    const showStop = canStop || isStopping;
    const hasTextContent = node.type === CanvasNodeType.Text && Boolean(node.metadata?.content?.trim());
    const hasImageContent = isCanvasImageNodeType(node.type) && Boolean(node.metadata?.content);
    const omniLimits = mode === "video" ? omniReferenceLimits(config) : null;
    const framesOnly = Boolean(omniLimits) && (config.videoReferenceMode === "frames" || (!config.videoReferenceMode && Boolean(node.metadata?.firstFrameNodeId || node.metadata?.lastFrameNodeId)));
    const hasVideoImageReferences = mode === "video" && (framesOnly ? Boolean(node.metadata?.firstFrameNodeId || node.metadata?.lastFrameNodeId) : mentionReferences.some((reference) => reference.active && reference.kind === "image") || connectedNodes.some((item) => isCanvasImageNodeType(item.type)) || (!omniLimits && Boolean(node.metadata?.firstFrameNodeId || node.metadata?.lastFrameNodeId)));
    const hasVideoReferences = mode === "video" && !framesOnly && mentionReferences.some((reference) => reference.active && reference.kind === "video");
    const hasAudioReferences = mode === "video" && !framesOnly && mentionReferences.some((reference) => reference.active && reference.kind === "audio");
    const videoMetadata = mode === "video" && !node.metadata?.workflowRef ? modelMetadataForConfig(config, config.model) : undefined;
    const configuredVideo = configuredVideoContract(videoMetadata);
    const editModelError = node.metadata?.videoEditing && !videoTranslation && !geminiVideoOperation(config.model, channelProtocolForConfig(config)) && !supportsVideoEditing(config.model, channelProtocolForConfig(config), videoMetadata) ? "请选择已适配的视频编辑模型" : "";
    const videoReferenceError = editModelError || (mode === "video" && !node.metadata?.workflowRef && !configuredVideo ? videoModelReferenceError(config.model, channelProtocolForConfig({ ...config, model: config.model, videoModel: config.model }), { hasImageReferences: hasVideoImageReferences, hasVideoReferences, hasAudioReferences }, videoMetadata) : "");
    const hasImageReferences = hasImageContent || mentionReferences.some((reference) => reference.active && reference.kind === "image") || connectedNodes.some((item) => isCanvasImageNodeType(item.type));
    const imageMetadata = mode === "image" && !node.metadata?.workflowRef ? modelMetadataForConfig(config, config.model, "image") : undefined;
    const imageUpscale = imageUpscaleContract(imageMetadata);
    const nativeImage = nativeImageContract(imageMetadata);
    const noNativePrompt = nativeImage && !nativeImage.bindings?.prompt;
    const nativeResolution = nativeImage ? nativeImageFieldValue(nativeImage, "resolution", config.quality) : undefined;
    const nativeRate = nativeImage && config.channelMode === "remote" ? modelCreditRate(modelCosts, config.model, nativeResolution) : undefined;
    const nativeActualBilling = nativeRate?.billingRule === "fal_actual_image";
    const imageReferenceCount = new Set([
        ...(hasImageContent ? [node.id] : []),
        ...mentionReferences.filter((item) => item.active && item.kind === "image").map((item) => item.nodeId),
        ...connectedNodes.filter((item) => isCanvasImageNodeType(item.type)).map((item) => item.id),
    ]).size;
    const imageReferenceError = mode === "image" && !node.metadata?.workflowRef ? imageModelCapabilityError(imageMetadata, { hasReferences: hasImageReferences, ...(imageUpscale ? { referenceCount: imageReferenceCount } : {}), panorama: isPanorama }) : "";
    const sourcePrompt = isPanorama ? node.metadata?.panoramaSourcePrompt || "" : node.metadata?.prompt || "";
    const [prompt, setPrompt] = useState(sourcePrompt);
    const [expanded, setExpanded] = useState(false);
    const nativeInput = nativeImage ? readVideoBillingInput(prompt, false, true) : undefined;
    const nativeError = nativeImage && nativeInput ? nativeImageInputError(nativeImage, {
        prompt: nativeInput.prompt, imageCount: new Set([...nativeInput.referenceImages.map((image) => image.id), ...(hasImageContent ? [node.id] : [])]).size,
        videos: nativeInput.referenceVideos, task: config.imageTask,
    }) : "";
    const configuredContext = configuredVideo ? readVideoBillingInput(prompt, false, true) : undefined;
    const configuredInput = configuredVideo && configuredContext ? configuredCanvasVideoInput(configuredVideo, configuredContext, node.metadata?.videoSourceNodeId) : undefined;
    const configuredError = configuredInput ? mediaContractReferenceError(videoMetadata, configuredInput) || (configuredVideo?.bindings?.prompt?.required && !configuredContext?.prompt.trim() ? "请输入视频提示词" : "") : "";
    const modelError = videoReferenceError || (node.metadata?.status === "stopped" && node.metadata.configuredVideoInputNodeId ? "" : configuredError) || (nativeImage && !isPanorama ? nativeError : imageReferenceError);
    const workflowRef = node.metadata?.workflowRef;
    const billingModel = workflowRef
        ? `workflow:${workflowRef.scope}:${workflowRef.channelId}:${workflowRef.kind}:${workflowRef.workflowId}`
        : config.model;
    const imagePricing = mode === "image" && config.channelMode === "remote" && !workflowRef ? imagePricingRuleForModel(modelCosts, billingModel) : undefined;
    const videoPolicy = videoMetadata?.generation_contract;
    const motionTransfer = videoPolicy?.mode === "motion_transfer";
    const motionInput = motionTransfer ? readVideoBillingInput("", true) : undefined;
    const motionError = motionInput ? motionTransferInputError({ ...motionInput, references: motionInput.referenceImages, videoReferences: motionInput.referenceVideos, audioReferences: motionInput.referenceAudios }) : "";
    const sourceVideos = motionInput?.referenceVideos ?? (videoTranslation ? readVideoBillingInput("").referenceVideos : undefined);
    const sourceDurationMs = configuredInput ? configuredInput.sourceVideo?.durationMs : sourceVideos?.length === 1 ? sourceVideos[0].durationMs : undefined;
    const videoResolution = configuredVideo ? configuredVideoResolution(configuredVideo, config.vquality) : config.vquality;
    const credits = requestCreditCost({
        channelMode: config.channelMode,
        modelCosts,
        model: billingModel,
        resolution: mode === "video" ? videoResolution : undefined,
        imageResolution: mode === "image" ? nativeResolution || imageUpscaleResolution(imageMetadata, config.quality) || imageCreditResolution(config) : undefined,
        imageUpscaleMaxInputs: imageUpscale ? imageUpscale.maxReferences ?? 1 : undefined,
        count: mode === "image" ? imageUpscale ? imageReferenceCount : config.count : 1,
        requestCount: mode === "image" && !imageUpscale && !nativeImage ? config.count : 1,
        seconds: mode === "video" ? configuredVideo ? configuredVideoDuration(configuredVideo, config.videoSeconds) : config.videoSeconds : undefined,
        sourceVideoSeconds: sourceDurationMs ? sourceDurationMs / 1000 : undefined,
        inputVideoDurationsMs: configuredInput ? configuredVideoInputDurations(configuredInput.sourceVideo, configuredInput.videoReferences) : undefined,
        videoPolicy,
        inputVideoCount: videoPolicy?.mediaLimits?.videos ? readVideoBillingInput(prompt).referenceVideos.length : undefined,
        inputImageCount: Number(hasVideoImageReferences),
        templateInputImageCount: () => estimateCanvasVideoInputImages({ ...config, videoReferenceMode: node.metadata?.videoReferenceMode }, readVideoBillingInput(prompt)),
    });
    const billingRate = mode === "video" && !node.metadata?.workflowRef && config.channelMode === "remote" ? modelCreditRate(modelCosts, billingModel, videoResolution, motionTransfer) : undefined;
    const actualBilling = billingRate?.billingMode === "fal_actual";
    const sourceBilling = billingRate?.billingRule === "fal_actual_source_video";

    useEffect(() => {
        setPrompt(sourcePrompt);
    }, [node.id, sourcePrompt]);

    const updatePrompt = (value: string) => {
        setPrompt(value);
        onPromptChange(node.id, value);
    };

    const isGeminiUpscale = mode === "video" && geminiVideoOperation(config.model, channelProtocolForConfig(config)) === "upscale";
    const canSubmit = node.metadata?.status === "stopped" || (configuredVideo ? !configuredError : nativeImage ? !nativeError : imageUpscale ? hasImageReferences : motionTransfer ? !motionError : videoTranslation
        ? sourceVideos?.length === 1 && supportsSeedAudioTargetLanguage(config.videoTargetLanguage)
        : (isGeminiUpscale && hasVideoReferences) || Boolean(prompt.trim()) || (mode !== "text" && Boolean(node.metadata?.workflowRef)) || (mode === "video" && isAutoDLConfig(config) && getAutoDLCapabilities(autodlWorkflow)?.promptRequired === false) || (isPanorama && (hasImageContent || mentionReferences.length > 0)));

    const submit = () => {
        const text = videoTranslation || motionTransfer || imageUpscale || noNativePrompt || configuredVideo && !configuredVideo.bindings?.prompt ? "" : prompt.trim();
        if (!canSubmit || generating || isStopping || modelError) return;
        onGenerate(node.id, mode, text);
    };

    return (
        <div
            data-canvas-no-zoom
            className="rounded-2xl border p-3 shadow-2xl backdrop-blur"
            style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <CanvasNodeReferenceBar nodeId={node.id} connectedNodes={connectedNodes} onDisconnect={onDisconnectReference} movableIds={movableReferenceIds} onMove={onMoveReference} onStartSelection={onStartReferenceSelection} />
            {imageUpscale || videoTranslation || motionTransfer || noNativePrompt ? <div className="px-3 py-2 text-sm" style={{ color: theme.node.muted }}>{noNativePrompt ? "连接或选中待分析图片，再选择分析任务。" : imageUpscale ? "连接或选中原图，再设置输出分辨率。" : motionTransfer ? motionError || "已连接一张角色图和一段驱动视频" : "连接一段原视频并选择目标语言。"}</div> : <CanvasPromptChipInput
                value={isGeminiUpscale ? "" : prompt}
                readOnly={isGeminiUpscale}
                references={mentionReferences}
                onChange={updatePrompt}
                onSubmit={submit}
                className="thin-scrollbar h-32 w-full resize-none rounded-xl px-3 py-2 text-sm leading-5 outline-none"
                style={{ background: "transparent", color: theme.node.text }}
                placeholder={nativeImage?.mode === "video_to_image" ? "连接一段原视频，并描述要生成的图像" : nativeImage?.mode === "dense_perception" ? "补充分析要求（可选）" : isGeminiUpscale ? "视频超分无需提示词，请连接原视频并选择目标分辨率" : isPanorama ? "描述想生成的全景，或上传/连接图片作为参考" : promptPlaceholder(mode, hasImageContent, hasTextContent)}
            />}

            <div className="mt-2 flex min-w-0 items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                    {imageUpscale || videoTranslation || motionTransfer || noNativePrompt ? null : <>
                    <Tooltip title="放大编辑">
                        <Button type="text" className="!h-8 !w-8 !min-w-8 shrink-0 !rounded-full !bg-transparent !p-0" style={{ color: theme.node.text }} icon={<Maximize2 className="size-3.5" />} onClick={() => setExpanded(true)} aria-label="放大编辑" />
                    </Tooltip>
                    <CanvasPromptLibrary onSelect={updatePrompt} />
                    </>}
                    {mode === "image" ? (
                        <>
                            <ModelPicker className="!w-[180px] !min-w-0 !shrink-0" config={config} value={config.model} channelId={config.imageChannelId} workflowRef={node.metadata?.workflowRef} onWorkflowChange={(workflowRef) => onConfigChange(node.id, { workflowRef })} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="image" hasImageReferences={hasImageReferences} panorama={isPanorama} onMissingConfig={() => openConfigDialog(true)} />
                            <CanvasImageSettingsPopover
                                config={node.metadata?.workflowRef ? { ...config, model: "" } : config}
                                placement="topLeft"
                                buttonClassName="!h-10 !w-[148px] !shrink-0 !justify-start !rounded-full !px-3"
                                onConfigChange={(key, value) => onConfigChange(node.id, key === "count" ? { count: Number(value) || 1 } : { [key]: value })}
                                onMissingConfig={() => openConfigDialog(true)}
                                onOpenChange={onImageSettingsOpenChange}
                                showSize={!isPanorama}
                            />
                        </>
                    ) : mode === "video" ? (
                        <>
                            <ModelPicker className="!w-[180px] !min-w-0 !shrink-0" config={config} value={config.model} channelId={config.videoChannelId} workflowRef={node.metadata?.workflowRef} onWorkflowChange={(workflowRef) => onConfigChange(node.id, { workflowRef })} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="video" videoEditing={Boolean(node.metadata?.videoEditing)} hasImageReferences={hasVideoImageReferences} hasVideoReferences={hasVideoReferences} hasAudioReferences={hasAudioReferences} onMissingConfig={() => openConfigDialog(true)} />
                            <CanvasVideoSettingsPopover config={config} buttonClassName="!h-10 !w-[148px] !shrink-0 !justify-start !rounded-full !px-3" frameOptions={videoFrameOptions} resourceOptions={videoResourceOptions} metadata={node.metadata} firstFrameNodeId={node.metadata?.firstFrameNodeId} lastFrameNodeId={node.metadata?.lastFrameNodeId} onFrameChange={(patch) => onConfigChange(node.id, patch)} onMetadataChange={(patch) => onConfigChange(node.id, patch)} onConfigChange={(key, value) => onConfigChange(node.id, videoConfigPatch(key, value))} />
                        </>
                    ) : mode === "audio" ? (
                        <>
                            <ModelPicker className="!w-[180px] !min-w-0 !shrink-0" config={config} value={config.model} channelId={config.audioChannelId || config.activeChannelId} workflowRef={node.metadata?.workflowRef} onWorkflowChange={(workflowRef) => onConfigChange(node.id, { workflowRef })} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="audio" onMissingConfig={() => openConfigDialog(true)} />
                            <CanvasAudioSettingsPopover config={config} resourceOptions={videoResourceOptions} metadata={node.metadata} onMetadataChange={(patch) => onConfigChange(node.id, patch)} buttonClassName="!h-10 !w-[148px] !shrink-0 !justify-start !rounded-full !px-3" onConfigChange={(key, value) => onConfigChange(node.id, audioConfigPatch(key, value))} />
                        </>
                    ) : (
                        <ModelPicker config={config} value={config.model} channelId={config.textChannelId} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="text" onMissingConfig={() => openConfigDialog(true)} />
                    )}
                </div>
                <div className="flex shrink-0 items-center gap-2">
                    {(mode === "video" && !videoTranslation && !motionTransfer) || (mode === "image" && !imageUpscale && !nativeImage && !isPanorama) ? (
                        <CanvasCameraControl value={node.metadata?.cameraControl} onChange={(cameraControl) => onConfigChange(node.id, { cameraControl })} buttonClassName="!h-10 !min-w-[92px] !justify-start !rounded-full !px-3" />
                    ) : null}
                <Button
                    type="primary"
                    danger={showStop}
                    className="!h-10 !min-w-16 shrink-0 !rounded-full !px-3"
                    disabled={(isStopping && !stopFailed) || (!canStop && (generating || !canSubmit || Boolean(modelError)))}
                    onClick={canStop ? () => onStop(node.id) : submit}
                    aria-label={canStop ? stopFailed ? "重试停止" : "停止" : isStopping ? "停止中" : "生成"}
                >
                    <span className="relative inline-flex">
                        <span className={`flex items-center gap-1.5${showStop ? " invisible" : ""}`}>
                            <span className="inline-flex items-center gap-1 text-xs font-medium tabular-nums">{imagePricing ? (imagePricing === "image_result_count" ? "预扣" : "按档计费") : <>{actualBilling || nativeActualBilling ? "预扣" : null}{credits === null ? "估价待确认" : <><CreditSymbol />{credits.toLocaleString()}</>}</>}</span>
                            {generating ? <LoaderCircle className="size-4 animate-spin" /> : <ArrowUp className="size-4" />}
                        </span>
                        {showStop ? <span className="absolute inset-0 flex items-center justify-center">
                            {isStopping && !stopFailed ? <LoaderCircle className="size-4 animate-spin" /> : <Square className="size-3.5" fill="currentColor" />}
                        </span> : null}
                    </span>
                </Button>
                </div>
            </div>
            {imagePricing ? <div className="mt-1 text-[11px] opacity-70">{imagePricingSummary(imagePricing)}</div> : null}
            {nativeActualBilling && <div className="mt-1 text-[11px] opacity-70">按 Fal 实际账单 × {nativeRate.billingMultiplier ?? 1.5} 结算，多退少补。</div>}
            {actualBilling ? <div className="mt-1 text-[11px] opacity-70">{configuredVideo ? credits === null ? "输入与输出分项预扣，以服务端核验时长后计算为准" : "输入与输出分项预扣估算" : sourceBilling && billingRate ? `按原视频时长预扣（${billingRate.credits} 点／秒）` : motionTransfer ? videoPolicy?.prechargeBasis === "estimated_output_duration" ? "按预计成片时长预扣" : "按驱动视频时长预扣" : geminiVideoUsesSourceDuration(config.model) ? "按15秒保守预扣视频费用" : "视频部分预扣估算"}，待官方完整账单 × {billingRate?.billingMultiplier} 倍结算，多退少补{!billingRate?.billingRule || billingRate.inputTokenCreditsPerMillion !== undefined ? "，输入 Token 用量另以账单为准" : ""}。</div> : null}
            {modelError ? <div className="mt-1 text-xs text-red-500">{modelError}</div> : null}
            <Modal title="编辑提示词" open={expanded && !videoTranslation && !motionTransfer} centered width={760} footer={null} onCancel={() => setExpanded(false)} destroyOnHidden>
                <div data-canvas-no-zoom className="pt-2" onWheelCapture={(event) => event.stopPropagation()}>
                    <CanvasNodeReferenceBar nodeId={node.id} connectedNodes={connectedNodes} onDisconnect={onDisconnectReference} movableIds={movableReferenceIds} onMove={onMoveReference} onStartSelection={(nodeId) => { setExpanded(false); onStartReferenceSelection?.(nodeId); }} />
                    <CanvasPromptChipInput
                        value={isGeminiUpscale ? "" : prompt}
                        readOnly={isGeminiUpscale}
                        references={mentionReferences}
                        onChange={updatePrompt}
                        className="thin-scrollbar h-[52dvh] min-h-80 w-full cursor-text overflow-y-auto rounded-2xl border p-4 text-[15px] leading-6 outline-none"
                        style={{ background: "transparent", borderColor: theme.toolbar.border, color: theme.node.text }}
                        placeholder={isGeminiUpscale ? "视频超分无需提示词，请连接原视频并选择目标分辨率" : isPanorama ? "描述想生成的全景，或上传/连接图片作为参考" : promptPlaceholder(mode, hasImageContent, hasTextContent)}
                    />
                </div>
            </Modal>
        </div>
    );
}

function defaultMode(type: CanvasNodeData["type"]): CanvasNodeGenerationMode {
    return type === CanvasNodeType.Text ? "text" : type === CanvasNodeType.Video ? "video" : type === CanvasNodeType.Audio ? "audio" : "image";
}

function buildNodeConfig(globalConfig: AiConfig, node: CanvasNodeData, mode: CanvasNodeGenerationMode): AiConfig {
    const defaultModel = mode === "image" ? globalConfig.imageModel : mode === "video" ? globalConfig.videoModel : mode === "audio" ? globalConfig.audioModel : globalConfig.textModel;
    const channelId = node.metadata?.channelId || "";
    const imageChannelId = mode === "image" ? channelId || globalConfig.imageChannelId : globalConfig.imageChannelId;
    const videoChannelId = mode === "video" ? channelId || globalConfig.videoChannelId : globalConfig.videoChannelId;
    const textChannelId = mode === "text" ? channelId || globalConfig.textChannelId : globalConfig.textChannelId;
    const audioChannelId = mode === "audio" ? channelId || globalConfig.audioChannelId : globalConfig.audioChannelId;
    const activeChannelId = mode === "image" ? imageChannelId : mode === "video" ? videoChannelId : mode === "text" ? textChannelId : mode === "audio" ? audioChannelId || globalConfig.activeChannelId : globalConfig.activeChannelId;
    return {
        ...globalConfig,
        model: mode === "text" ? resolveModelForCapability(globalConfig, node.metadata?.model, "text") : node.metadata?.model || defaultModel || (mode === "audio" ? defaultConfig.audioModel : globalConfig.model || defaultConfig.model),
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
        size: isPanoramaNodeType(node.type) ? PANORAMA_IMAGE_SIZE : node.metadata?.size || (mode === "video" ? globalConfig.videoSize || defaultConfig.videoSize : globalConfig.size || defaultConfig.size),
        videoTargetLanguage: node.metadata?.videoTargetLanguage ?? globalConfig.videoTargetLanguage,
        videoSeconds: isAutoDLConfig({ ...globalConfig, activeChannelId, videoChannelId }, node.metadata?.model || defaultModel) ? node.metadata?.seconds ?? globalConfig.videoSeconds : node.metadata?.seconds || globalConfig.videoSeconds || defaultConfig.videoSeconds,
        vquality: node.metadata?.vquality || globalConfig.vquality || defaultConfig.vquality,
        videoEditing: node.metadata?.videoEditing,
        videoKeepAudio: node.metadata?.videoKeepAudio,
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

function promptPlaceholder(mode: CanvasNodeGenerationMode, hasImageContent: boolean, hasTextContent: boolean) {
    if (mode === "video") return "描述要生成的视频内容";
    if (mode === "audio") return "描述要生成的音频内容";
    if (mode === "image") return hasImageContent ? "请输入你想要把这张图修改成什么" : "描述要生成的图片内容";
    return hasTextContent ? "请输入你想要将本段文本修改成什么" : "请输入你想要生成的文本内容";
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
