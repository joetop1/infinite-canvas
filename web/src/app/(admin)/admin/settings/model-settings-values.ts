import type { AdminImageUpscalePolicy, AdminModelChannel, AdminModelCost } from "@/services/api/admin";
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

export function withSavedModelChannel(draft: AdminModelChannel, saved: AdminModelChannel, model: string, edit: NonNullable<ModelSettingsEdit["channel"]>): AdminModelChannel {
    if (!draft.models.includes(model)) return draft;
    const updated = { ...draft };
    const capability = saved.modelCapabilities?.[model];
    const metadata = saved.modelMetadata?.[model];
    if (edit.capability && capability) updated.modelCapabilities = { ...draft.modelCapabilities, [model]: capability };
    if (edit.upscale !== undefined) {
        updated.imageUpscalePolicies = { ...draft.imageUpscalePolicies };
        const policy = saved.imageUpscalePolicies?.[model];
        if (policy) updated.imageUpscalePolicies[model] = policy;
        else delete updated.imageUpscalePolicies[model];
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
