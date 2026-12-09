import type { AdminImageInputPolicy, AdminImageUpscalePolicy, AdminModelChannel, AdminModelCost } from "@/services/api/admin";
import type { ModelCapability } from "@/stores/use-config-store";

export type ModelSettingsEdit = {
    model: string;
    workflow: boolean;
    rates?: AdminModelCost[];
    published?: boolean;
    channel?: {
        id: string;
        capability?: ModelCapability;
        description?: { original: string; translated: string };
        upscale?: AdminImageUpscalePolicy | null;
        imageInput?: AdminImageInputPolicy | null;
    };
};

export function replaceSavedModelPrices(current: AdminModelCost[], model: string, replacement: AdminModelCost[]) {
    const insertion = current.findIndex((item) => item.model === model);
    const others = current.filter((item) => item.model !== model);
    if (insertion < 0) return [...others, ...replacement];
    return [...others.slice(0, insertion), ...replacement, ...others.slice(insertion)];
}

export function withPublishedModel(current: string[], eligible: string[], model: string, enabled: boolean) {
    const open = current.length ? current : eligible;
    if (open.includes(model) === enabled) return current;
    const next = enabled ? [...open, model] : open.filter((item) => item !== model);
    // The existing configuration interprets an empty list as open to all.
    return next.length ? next : null;
}

export function withModelInputPolicies(channel: AdminModelChannel, model: string, edit: NonNullable<ModelSettingsEdit["channel"]>) {
    const updated = { ...channel };
    if (edit.upscale !== undefined) {
        updated.imageUpscalePolicies = { ...channel.imageUpscalePolicies };
        if (edit.upscale) updated.imageUpscalePolicies[model] = edit.upscale;
        else delete updated.imageUpscalePolicies[model];
    }
    if (edit.imageInput !== undefined) {
        updated.imageInputPolicies = { ...channel.imageInputPolicies };
        if (edit.imageInput) updated.imageInputPolicies[model] = edit.imageInput;
        else delete updated.imageInputPolicies[model];
    }
    return updated;
}

export function appliesInputPolicy(edit?: ModelSettingsEdit["channel"]) {
    return edit?.upscale !== undefined || edit?.imageInput !== undefined;
}

export function withSavedModelChannel(draft: AdminModelChannel, saved: AdminModelChannel, model: string, edit: NonNullable<ModelSettingsEdit["channel"]>): AdminModelChannel {
    if (!draft.models.includes(model)) return draft;
    const updated = withModelInputPolicies(draft, model, {
        id: edit.id,
        ...(edit.upscale === undefined ? {} : { upscale: saved.imageUpscalePolicies?.[model] ?? null }),
        ...(edit.imageInput === undefined ? {} : { imageInput: saved.imageInputPolicies?.[model] ?? null }),
    });
    const capability = saved.modelCapabilities?.[model];
    const metadata = saved.modelMetadata?.[model];
    if (edit.capability && capability) updated.modelCapabilities = { ...draft.modelCapabilities, [model]: capability };
    if (appliesInputPolicy(edit)) {
        updated.modelMetadata = { ...draft.modelMetadata, [model]: {
            ...draft.modelMetadata?.[model],
            generation_contract: metadata?.generation_contract,
        } };
    }
    if (edit.description) {
        updated.modelMetadata = { ...updated.modelMetadata, [model]: {
            ...updated.modelMetadata?.[model],
            description: metadata?.description,
            description_original: metadata?.description_original,
        } };
    }
    return updated;
}
