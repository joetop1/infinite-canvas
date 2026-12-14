"use client";

import { imageModelCapabilityError, imageModelDisplayName, imageModelPickerTags } from "@/lib/image-model-capabilities";
import { supportsVideoEditing } from "@/lib/video-editing";
import { useChannelTranslationStore } from "@/stores/use-channel-translation-store";
import { channelModelIdError } from "@/lib/model-channel";
import { configuredVideoContract, mediaContractError, videoNeedsSource } from "@/lib/media-contract";
import { modelFacetOptions, modelFunction, modelVendor } from "@/lib/model-facets";

import type { ModelMetadata } from "@/lib/openrouter-catalog";

import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { Check, ChevronDown, Cpu, Search } from "lucide-react";
import { Popover } from "radix-ui";

import { useAutoDLWorkflowNames } from "@/hooks/use-autodl-workflow";
import { isWorkflowProtocol } from "@/lib/model-channel";
import { cn } from "@/lib/utils";
import { videoModelDisplayName, videoModelPickerTags, videoModelReferenceError } from "@/lib/model-picker-display";
import type { WorkflowRef } from "@/lib/workflow-channel";
import { filterModelsByCapability, modelMatchesCapability, normalizeLocalChannels, useConfigStore, type AiConfig, type ModelCapability } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

type ModelPickerProps = {
    config: AiConfig;
    value?: string;
    channelId?: string;
    capability?: ModelCapability;
    hasImageReferences?: boolean;
    hasVideoReferences?: boolean;
    hasAudioReferences?: boolean;
    videoEditing?: boolean;
    panorama?: boolean;
    onChange: (model: string, channelId?: string) => void;
    workflowRef?: WorkflowRef;
    onWorkflowChange?: (ref?: WorkflowRef) => void;
    className?: string;
    fullWidth?: boolean;
    placeholder?: string;
    onMissingConfig?: () => void;
};

type PickerBase = { key: string; channelId?: string; channelName: string; protocol?: string; baseUrl?: string; modelMetadata?: ModelMetadata };
type PickerOption = (PickerBase & { model: string; capability?: ModelCapability }) | (PickerBase & { model: ""; workflowRef: WorkflowRef; label: string });

const capabilities: ModelCapability[] = ["image", "video", "audio", "text"];

export function ModelPicker({ config, value, channelId, capability, hasImageReferences = false, hasVideoReferences = false, hasAudioReferences = false, videoEditing = false, panorama = false, onChange, workflowRef, onWorkflowChange, className, fullWidth = false, placeholder = "选择模型", onMissingConfig }: ModelPickerProps) {
    const pickerId = useId();
    const [open, setOpen] = useState(false);
    const [search, setSearch] = useState("");
    const [vendor, setVendor] = useState("");
    const [feature, setFeature] = useState("");
    const [channel, setChannel] = useState("");
    const searchRef = useRef<HTMLInputElement>(null);
    const resultsRef = useRef<HTMLDivElement>(null);
    const token = useUserStore((state) => state.token);
    const accountId = useUserStore((state) => state.user?.id || "guest");
    const localTranslations = useChannelTranslationStore((state) => state.accounts[accountId]);
    const userReady = useUserStore((state) => state.isReady);
    const publicSettings = useConfigStore((state) => state.publicSettings);
    const referenceFiltering = (capability === "video" && (hasImageReferences || hasVideoReferences || hasAudioReferences)) || (capability === "image" && (hasImageReferences || panorama));
    const workflowEnabled = Boolean(onWorkflowChange && capability && capability !== "text");
    const channelOptions = useMemo<PickerOption[]>(() => {
        const channels =
            config.channelMode === "remote"
                ? config.publicChannels.map((channel) => ({ id: channel.id, protocol: channel.protocol, name: channel.name || "云端渠道", baseUrl: channel.baseUrl, models: channel.models, modelCapabilities: channel.modelCapabilities, modelMetadata: channel.modelMetadata, translatedModels: channel.parameterTranslationModels || [], workflows: channel.workflows || [] }))
                : normalizeLocalChannels(config).map((channel) => ({ id: channel.id, protocol: channel.protocol, name: channel.name || "本地渠道", baseUrl: channel.baseUrl, models: channel.models, modelCapabilities: channel.modelCapabilities, modelMetadata: channel.modelMetadata, translatedModels: localTranslations?.[channel.id]?.trim() ? channel.models : [], workflows: channel.workflowSummaries || [] }));
        const classifiedModels = channels.filter((channel) => !isWorkflowProtocol(channel.protocol || "")).flatMap((channel) =>
            filterModelsByCapability(channel.models ?? [], capability, channel.protocol || "", channel.modelCapabilities)
                .filter((model) => channel.translatedModels.includes(model) || !channelModelIdError(channel.protocol || "", model))
                .map((model) => ({
                    key: `${channel.id}::${model}`,
                    channelId: channel.id,
                    channelName: channel.name,
                    protocol: channel.protocol,
                    baseUrl: channel.baseUrl,
                    modelMetadata: channel.modelMetadata,
                    model,
                    capability: capability || capabilities.find((type) => modelMatchesCapability(model, type, channel.protocol, channel.modelCapabilities)),
                })),
        );
        const filtered = classifiedModels
            .filter((item) => capability !== "image" || Boolean(mediaContractError(item.modelMetadata?.[item.model])) || !imageModelCapabilityError(item.modelMetadata?.[item.model], { hasReferences: hasImageReferences, panorama, forModelPicker: true }))
            .filter((item) => !videoEditing || supportsVideoEditing(item.model, item.protocol || "", item.modelMetadata?.[item.model]))
            .filter((item) => {
                if (capability !== "video") return true;
                const metadata = item.modelMetadata?.[item.model];
                if (mediaContractError(metadata)) return true;
                return !videoModelReferenceError(item.model, item.protocol || "", { hasImageReferences, hasVideoReferences: hasVideoReferences && !videoNeedsSource(configuredVideoContract(metadata)), hasAudioReferences }, metadata);
            });
        if (videoEditing || !workflowEnabled || !token) return filtered;
        const scope = config.channelMode === "remote" ? "system" : "personal";
        return [...filtered, ...channels.flatMap((channel) => isWorkflowProtocol(channel.protocol || "") ? channel.workflows.filter((entry) => entry.enabled && entry.capability === capability && entry.provider === channel.protocol).map((entry) => {
            const ref: WorkflowRef = { scope, channelId: channel.id || "", kind: entry.kind, workflowId: entry.workflowId };
            return { key: `workflow:${JSON.stringify([ref.scope, ref.channelId, ref.kind, ref.workflowId])}`, channelId: channel.id, channelName: channel.name, protocol: channel.protocol, baseUrl: channel.baseUrl, model: "", workflowRef: ref, label: entry.title || entry.workflowId };
        }) : [])];
    }, [capability, config, hasImageReferences, hasVideoReferences, hasAudioReferences, localTranslations, token, videoEditing, workflowEnabled, panorama]);
    const workflowLabel = useAutoDLWorkflowNames(channelOptions);
    const modelLabel = (model: string, option?: PickerBase | null) => option?.protocol === "autodl" ? workflowLabel(model, option) : capability === "video" ? option?.modelMetadata?.[model]?.name?.replace(/^[^:]+:\s*/, "") || videoModelDisplayName(model) : capability === "image" ? imageModelDisplayName(model, option?.modelMetadata?.[model]) : model;
    const currentOption = useMemo<PickerOption | undefined>(() => {
        if (workflowRef && workflowEnabled) return channelOptions.find((item) => "workflowRef" in item && item.key === `workflow:${JSON.stringify([workflowRef.scope, workflowRef.channelId, workflowRef.kind, workflowRef.workflowId])}`);
        if (!value) return undefined;
        return channelOptions.find((item) => item.model === value && item.channelId === channelId) || channelOptions.find((item) => item.model === value);
    }, [channelId, channelOptions, value, workflowEnabled, workflowRef]);
    const current = workflowRef && workflowEnabled ? (currentOption && "label" in currentOption ? currentOption.label : "") : value || "";
    const items = open ? channelOptions.map((option) => {
        if ("workflowRef" in option) return { option, label: `工作流 · ${option.label}`, vendor: "", feature: "工作流", metadata: undefined };
        const metadata = option.modelMetadata?.[option.model];
        return {
            option,
            label: modelLabel(option.model, option),
            vendor: modelVendor(option.model, metadata),
            feature: modelFunction(option.model, option.capability ?? "text", metadata),
            metadata,
        };
    }) : [];
    const vendorOptions = modelFacetOptions(items.map((item) => item.vendor));
    const featureOptions = modelFacetOptions(items.map((item) => item.feature));
    const channelChoices = modelFacetOptions(items.map((item) => item.option.channelName));
    const activeVendor = vendorOptions.some((option) => option.value === vendor) ? vendor : "";
    const activeFeature = featureOptions.some((option) => option.value === feature) ? feature : "";
    const activeChannel = channelChoices.some((option) => option.value === channel) ? channel : "";
    const keywords = search.toLocaleLowerCase().trim().split(/\s+/).filter(Boolean);
    const matching = items.filter(({ option, label, vendor, feature }) => {
        if ((activeVendor && vendor !== activeVendor) || (activeFeature && feature !== activeFeature) || (activeChannel && option.channelName !== activeChannel)) return false;
        const searchable = `${label} ${option.model} ${option.channelName} ${vendor} ${feature}`.toLocaleLowerCase();
        return keywords.every((keyword) => searchable.includes(keyword));
    });

    const clearFilters = () => {
        setSearch("");
        setVendor("");
        setFeature("");
        setChannel("");
        searchRef.current?.focus();
    };

    const moveResultFocus = (event: KeyboardEvent, fromSearch = false) => {
        if (fromSearch ? event.key !== "ArrowDown" : !["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        const buttons = Array.from(resultsRef.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? []);
        if (!buttons.length) return;
        event.preventDefault();
        event.stopPropagation();
        const current = buttons.indexOf(document.activeElement as HTMLButtonElement);
        if (event.key === "ArrowUp" && current === 0) {
            searchRef.current?.focus();
            return;
        }
        const next = fromSearch || event.key === "Home" ? 0 : event.key === "End" ? buttons.length - 1 : current + (event.key === "ArrowUp" ? -1 : 1);
        buttons[Math.max(0, Math.min(buttons.length - 1, next))]?.focus();
    };

	useEffect(() => {
		if (workflowRef && workflowEnabled) {
			const workflowOptionsReady = workflowRef.scope === "system"
				? publicSettings !== null
				: config.workflowSyncTouched === true;
			if (token && userReady && workflowOptionsReady && !currentOption && channelOptions.some((item) => !("workflowRef" in item))) {
				onWorkflowChange?.(undefined);
            }
            return;
        }
        if (value && currentOption?.channelId && !("workflowRef" in currentOption) && channelId !== currentOption.channelId) onChange(value, currentOption.channelId);
	}, [channelId, channelOptions, config.workflowSyncTouched, currentOption, onChange, onWorkflowChange, publicSettings, token, userReady, value, workflowEnabled, workflowRef]);

    useEffect(() => {
        const closeOtherPicker = (event: Event) => {
            if ((event as CustomEvent<string>).detail !== pickerId) setOpen(false);
        };
        window.addEventListener("model-picker-open", closeOtherPicker);
        return () => window.removeEventListener("model-picker-open", closeOtherPicker);
    }, [pickerId]);

    const changeOpen = (nextOpen: boolean) => {
        if (nextOpen && !channelOptions.length && !referenceFiltering && config.channelMode === "local") {
            onMissingConfig?.();
            return;
        }
        if (nextOpen) window.dispatchEvent(new CustomEvent("model-picker-open", { detail: pickerId }));
        setOpen(nextOpen);
    };

    return (
        <Popover.Root open={open} onOpenChange={changeOpen}>
            <Popover.Trigger asChild>
                <button
                    type="button"
                    aria-label={current ? `选择模型，当前 ${current}` : placeholder}
                    className={cn(
                        "canvas-composer-model-picker flex h-8 w-fit max-w-full items-center gap-2 rounded-full border border-input bg-transparent px-3 text-sm font-normal shadow-sm outline-none transition-colors focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/20",
                        fullWidth ? "w-full min-w-0 justify-start" : "min-w-[9rem] justify-start",
                        "data-[state=open]:border-ring data-[state=open]:ring-2 data-[state=open]:ring-ring/20",
                        className,
                    )}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                    onKeyDown={(event) => {
                        if (open || (event.key !== "ArrowDown" && event.key !== "ArrowUp")) return;
                        event.preventDefault();
                        event.stopPropagation();
                        changeOpen(true);
                    }}
                    title={workflowRef && workflowEnabled && !currentOption ? "工作流已停用、未公开或删除，请重新选择" : current || placeholder}
                >
                    <ModelIcon model={current} />
                    <span className="canvas-model-picker-text min-w-0 flex-1 truncate text-left">{workflowRef && workflowEnabled ? current || "工作流已停用、未公开或删除，请重新选择" : modelLabel(current, currentOption) || placeholder}</span>
                    <ChevronDown aria-hidden="true" className="canvas-select-chevron pointer-events-none size-4 shrink-0 text-muted-foreground" />
                </button>
            </Popover.Trigger>
            <Popover.Portal>
                <Popover.Content
                    data-canvas-no-zoom
                    aria-label="模型选择"
                    className="z-[1200] flex max-h-[min(28rem,var(--radix-popover-content-available-height))] w-[400px] max-w-[calc(100vw-24px)] flex-col overflow-hidden rounded-xl border border-border/70 bg-popover text-popover-foreground shadow-xl"
                    align="start"
                    side="bottom"
                    sideOffset={6}
                    collisionPadding={12}
                    onOpenAutoFocus={(event) => {
                        if (!searchRef.current) return;
                        event.preventDefault();
                        if (window.matchMedia("(pointer: fine)").matches) searchRef.current.focus();
                    }}
                    onPointerDown={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                    onClick={(event) => event.stopPropagation()}
                >
                    {channelOptions.length > 0 && (
                        <div className="shrink-0 space-y-2 border-b border-border/70 p-2">
                            <label className="flex h-8 min-w-0 items-center gap-2 rounded-lg border border-input px-2 focus-within:border-ring">
                                <Search aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
                                <input ref={searchRef} className="min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted-foreground sm:text-sm" aria-label="搜索模型" placeholder="搜索模型名称或编号" value={search} onChange={(event) => setSearch(event.target.value)} onKeyDown={(event) => moveResultFocus(event, true)} />
                            </label>
                            <div className="flex flex-wrap items-center gap-1.5">
                                <FacetSelect label="厂商" value={activeVendor} options={vendorOptions} onChange={setVendor} />
                                <FacetSelect label="功能" value={activeFeature} options={featureOptions} onChange={setFeature} />
                                <FacetSelect label="渠道" value={activeChannel} options={channelChoices.length > 1 ? channelChoices : []} onChange={setChannel} />
                                {(search || activeVendor || activeFeature || activeChannel) && <button type="button" className="ml-auto rounded-md px-2 py-1 text-xs text-muted-foreground hover:bg-accent hover:text-accent-foreground" onClick={clearFilters}>清除筛选</button>}
                            </div>
                        </div>
                    )}
                    <div ref={resultsRef} aria-label="模型结果" className="min-h-0 overflow-y-auto overscroll-contain p-1" onKeyDown={moveResultFocus}>
                        {matching.length ? matching.map(({ option, label, metadata }) => {
                            const selected = currentOption?.key === option.key;
                            const model = "workflowRef" in option ? option.workflowRef.workflowId : option.model;
                            const details = "workflowRef" in option ? null : option.capability === "video" ? videoModelPickerTags(model, option.protocol || "", metadata) : option.capability === "image" ? imageModelPickerTags(metadata, panorama) : null;
                            return (
                                <button
                                    type="button"
                                    key={option.key}
                                    aria-current={selected || undefined}
                                    disabled={Boolean(mediaContractError(metadata))}
                                    className={cn("relative flex w-full min-w-0 items-center rounded-md py-2 pr-8 pl-2.5 text-left text-sm outline-none hover:bg-accent hover:text-accent-foreground focus-visible:bg-accent focus-visible:text-accent-foreground disabled:cursor-not-allowed disabled:opacity-50", selected && "bg-accent")}
                                    onClick={() => {
                                        if ("workflowRef" in option) onWorkflowChange?.(option.workflowRef);
                                        else {
                                            onChange(option.model, option.channelId);
                                            if (workflowRef) onWorkflowChange?.(undefined);
                                        }
                                        setOpen(false);
                                    }}
                                >
                                    <ModelLabel model={model} label={label} channelName={option.channelName} details={details} />
                                    {selected && <Check aria-hidden="true" className="absolute right-2 size-4" />}
                                </button>
                            );
                        }) : (
                            <p role="status" className="px-3 py-4 text-center text-sm text-muted-foreground">
                                {channelOptions.length ? "没有符合当前筛选条件的模型" : referenceFiltering ? "暂无匹配参考素材的模型，请检查渠道配置" : config.channelMode === "remote" ? "暂无可用模型" : "请先到配置里拉取模型列表"}
                            </p>
                        )}
                    </div>
                </Popover.Content>
            </Popover.Portal>
        </Popover.Root>
    );
}

function FacetSelect({ label, value, options, onChange }: { label: string; value: string; options: { value: string; label: string }[]; onChange: (value: string) => void }) {
    if (!options.length) return null;
    return (
        <select
            aria-label={label}
            className="h-7 min-w-0 max-w-full rounded-md border border-input bg-popover px-1.5 text-xs text-popover-foreground outline-none focus-visible:border-ring"
            value={value}
            onChange={(event) => onChange(event.target.value)}
        >
            <option value="">{label}</option>
            {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </select>
    );
}

function ModelLabel({ model, label, channelName, details }: { model: string; label?: string; channelName?: string; details?: string[] | null }) {
    return (
        <span className="flex w-full min-w-0 flex-col gap-1.5">
            <span className="flex min-w-0 items-center gap-2">
                <ModelIcon model={model} />
                <span className="min-w-0 flex-1 truncate font-medium" title={model}>{label || model}</span>
                {channelName ? <span className="ml-auto max-w-20 shrink-0 truncate text-xs opacity-50">{channelName}</span> : null}
            </span>
            {details ? <span className="flex flex-wrap gap-1 pl-6 text-[11px] leading-4 text-muted-foreground">
                {details.map((detail) => <span key={detail} className="rounded-md bg-muted px-1.5 py-0.5">{detail}</span>)}
            </span> : null}
        </span>
    );
}

function ModelIcon({ model }: { model: string }) {
    const icon = resolveModelIcon(model);
    return icon ? <img src={icon} alt="" className={`size-4 shrink-0 ${icon === "/icons/openai.svg" || icon === "/icons/grok.svg" || icon === "/icons/xiaomi.svg" ? "dark:invert" : ""}`} /> : <Cpu className="size-4 shrink-0 opacity-70" />;
}

function resolveModelIcon(model: string) {
    const name = model.toLowerCase();
    if (name.includes("claude") || name.includes("anthropic")) return "/icons/claude.svg";
    if (name.includes("gemini") || name.includes("google")) return "/icons/gemini.svg";
    if (name.includes("gpt") || name.includes("openai")) return "/icons/openai.svg";
    if (name.includes("grok") || name.includes("grok")) return "/icons/grok.svg";
    if (name.includes("deepseek") || name.includes("deepseek")) return "/icons/deepseek.svg";
    if (name.includes("glm") || name.includes("glm")) return "/icons/glm.svg";
    if (name.includes("qwen") || name.includes("wan") || name.includes("happyhorse") || name.includes("alibaba")) return "/icons/alibaba.svg";
    if (name.includes("doubao") || name.includes("seedance") || name.includes("seedream") || name.includes("bytedance") || name.includes("sd2-5") || name.includes("sd2.5")) return "/icons/doubao.svg";
    if (name.includes("kling")) return "/icons/kling.svg";
    if (name.includes("minimax") || name.includes("hailuo") || name.startsWith("speech-")) return "/icons/minimax.svg";
    if (name.includes("magi-") || name === "magi" || name.includes("sand")) return "/icons/sand.svg";
    if (name.includes("mimo") || name.includes("xiaomi")) return "/icons/xiaomi.svg";
    return "";
}
