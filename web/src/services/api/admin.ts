import type { ModelMetadata, ChannelModelCatalog } from "@/lib/openrouter-catalog";
import type { ModelChannelProtocol } from "@/lib/model-channel";
import type { ModelCapabilities } from "@/stores/use-config-store";
import type { WorkflowEntry, WorkflowSummary } from "@/lib/workflow-channel";
import { apiDelete, apiGet, apiPost, compactApiParams } from "@/services/api/request";
import type { Prompt, PromptListResponse } from "@/services/api/prompts";
import type { AgentSkill, AgentSkillFile } from "@/services/api/agent-skills";

export type AdminPromptCategory = {
    category: string;
    name: string;
    description: string;
    file: string;
    githubUrl: string;
    sourceUrl?: string;
    fieldMap?: Record<string, string>;
    remote: boolean;
    builtIn?: boolean;
    enabled?: boolean;
    updatedAt?: string;
};

export type AdminUser = {
    id: string;
    username: string;
    email: string;
    displayName: string;
    avatarUrl: string;
    role: "user" | "admin";
    credits: number;
    linuxDoId: string;
    status: "active" | "ban";
    lastLoginAt: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminUserListResponse = {
    items: AdminUser[];
    total: number;
};

export type AdminCreditLog = {
    id: string;
    userId: string;
    userDisplayName: string;
    type: string;
    amount: number;
    balance: number;
    relatedId: string;
    remark: string;
    extra: string;
    createdAt: string;
};

export type AdminCreditLogListResponse = {
    items: AdminCreditLog[];
    total: number;
};

export type AdminUserQuery = {
    keyword?: string;
    page?: number;
    pageSize?: number;
};

export async function fetchAdminUsers(token: string, query: AdminUserQuery = {}) {
    return apiGet<AdminUserListResponse>("/api/admin/users", compactApiParams(query), token);
}

export async function saveAdminUser(token: string, user: Partial<AdminUser> & { password?: string }) {
    return apiPost<AdminUser>("/api/admin/users", user, token);
}

export async function adjustAdminUserCredits(token: string, id: string, credits: number) {
    return apiPost<AdminUser>(`/api/admin/users/${encodeURIComponent(id)}/credits`, { credits }, token);
}

export async function deleteAdminUser(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/users/${encodeURIComponent(id)}`, token);
}

export async function fetchAdminCreditLogs(token: string, query: AdminUserQuery & { date?: string } = {}) {
    return apiGet<AdminCreditLogListResponse>("/api/admin/credit-logs", compactApiParams(query), token);
}

export async function saveAdminCreditLog(token: string, log: Partial<AdminCreditLog>) {
    return apiPost<AdminCreditLog>("/api/admin/credit-logs", log, token);
}

export async function deleteAdminCreditLog(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/credit-logs/${encodeURIComponent(id)}`, token);
}

export async function fetchAdminPromptCategories(token: string) {
    return apiGet<AdminPromptCategory[]>("/api/admin/prompt-categories", undefined, token);
}

export async function saveAdminPromptCategory(token: string, category: Partial<AdminPromptCategory> & { isNew?: boolean }) {
    return apiPost<AdminPromptCategory[]>("/api/admin/prompt-categories", category, token);
}

export async function deleteAdminPromptCategory(token: string, category: string) {
    return apiDelete<AdminPromptCategory[]>(`/api/admin/prompt-categories/${encodeURIComponent(category)}`, token);
}

export async function syncAdminPromptCategory(token: string, category: string) {
    return apiPost<AdminPromptCategory[]>("/api/admin/prompt-categories/sync", { category }, token);
}

export async function syncAdminPromptCategoriesAll(token: string) {
    return apiPost<AdminPromptCategory[]>("/api/admin/prompt-categories/sync-all", {}, token);
}

export type AdminPromptQuery = {
    keyword?: string;
    category?: string;
    tag?: string[];
    page?: number;
    pageSize?: number;
};

export type AdminAsset = {
    id: string;
    title: string;
    type: "text" | "image" | "video" | "audio";
    coverUrl: string;
    tags: string[];
    category: string;
    description: string;
    content: string;
    url: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminAssetListResponse = {
    items: AdminAsset[];
    tags: string[];
    total: number;
};

export async function fetchAdminPrompts(token: string, query: AdminPromptQuery = {}) {
    return apiGet<PromptListResponse>("/api/admin/prompts", compactApiParams(query), token);
}

export async function saveAdminPrompt(token: string, prompt: Partial<Prompt>) {
    return apiPost<Prompt>("/api/admin/prompts", prompt, token);
}

export async function deleteAdminPrompt(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/prompts/${encodeURIComponent(id)}`, token);
}

export async function deleteAdminPrompts(token: string, ids: string[]) {
    return apiPost<boolean>("/api/admin/prompts/batch-delete", { ids }, token);
}

export function fetchAdminAgentSkills(token: string) {
    return apiGet<AgentSkill[]>("/api/admin/agent-skills", undefined, token);
}

export function saveAdminAgentSkill(token: string, skill: Partial<AgentSkill>) {
    return apiPost<AgentSkill>("/api/admin/agent-skills", skill, token);
}

export function fetchAdminAgentSkillFiles(token: string, id: string) {
    return apiGet<AgentSkillFile[]>(`/api/admin/agent-skills/${encodeURIComponent(id)}/files`, undefined, token);
}

export function deleteAdminAgentSkill(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/agent-skills/${encodeURIComponent(id)}`, token);
}

export type AdminAssetQuery = {
    keyword?: string;
    type?: string;
    tag?: string[];
    page?: number;
    pageSize?: number;
};

export async function fetchAdminAssets(token: string, query: AdminAssetQuery = {}) {
    return apiGet<AdminAssetListResponse>("/api/admin/assets", compactApiParams(query), token);
}

export async function saveAdminAsset(token: string, asset: Partial<AdminAsset>) {
    return apiPost<AdminAsset>("/api/admin/assets", asset, token);
}

export async function deleteAdminAsset(token: string, id: string) {
    return apiDelete<boolean>(`/api/admin/assets/${encodeURIComponent(id)}`, token);
}

export type AdminVideoMaterialLimit = {
    maxItems?: number;
    minSeconds?: number;
    maxSeconds?: number;
    totalSeconds?: number;
    maxBytes?: number;
    formats?: string[];
    minSide?: number;
    maxShortSide?: number;
    maxLongSide?: number;
    minFps?: number;
    maxFps?: number;
};

export type AdminVideoModelPolicy = {
    mode?: "motion_transfer" | "reference_video" | "edit_video" | "extend_video";
    prechargeBasis?: "driver_duration" | "estimated_output_duration";
    outputDurationOffsetSeconds?: number;
    autoOutputSeconds?: number;
    videoInputMultiplier?: number;
    images?: AdminVideoMaterialLimit;
    videos?: AdminVideoMaterialLimit;
    audios?: AdminVideoMaterialLimit;
    sourceVideo?: AdminVideoMaterialLimit;
    videoTotalSeconds?: number;
    officialPricing: { kind: "fal_video_token" | "fal_flat_seconds" | "fal_split_seconds"; resolutions: string[] };
};

export type AdminImageUpscalePolicy = {
    maxInputImages: number;
    resolutions: string[];
    defaultResolution: string;
};

export type AdminImageInputMode = "image_edit" | "dense_perception" | "video_to_image";

export type AdminImageInputPolicy = {
    mode: AdminImageInputMode;
    maxInputImages: number;
    maxVideoBytes?: number;
    resolutions: string[];
    defaultResolution: string;
    tasks?: string[];
    defaultTask?: string;
};

export type AdminModelChannel = {
    strictContracts?: boolean;
    id: string;
    protocol: ModelChannelProtocol;
    name: string;
    baseUrl: string;
    apiKey: string;
    models: string[];
    modelCapabilities?: ModelCapabilities;
    modelMetadata?: ModelMetadata;
    videoPolicies?: Record<string, AdminVideoModelPolicy>;
    imageUpscalePolicies?: Record<string, AdminImageUpscalePolicy>;
    imageInputPolicies?: Record<string, AdminImageInputPolicy>;
    parameterTranslation?: string;
    weight: number;
    timeout: number;
    enabled: boolean;
    remark: string;
    uploadApiKey?: string;
    bridgeId?: string;
    comfyUrl?: string;
    workflowDir?: string;
    workflows?: WorkflowEntry[];
};

export type AdminPublicModelChannelSettings = {
    availableModels: string[];
    availableWorkflows: string[];
    modelCosts: AdminModelCost[];
    channels: AdminPublicModelChannelInfo[];
    defaultModel: string;
    defaultImageModel: string;
    defaultVideoModel: string;
    defaultTextModel: string;
    systemPrompt: string;
    systemPrompts: {
        image: string;
        video: string;
        text: string;
        workflow: string;
        workflowAgent: string;
    };
    allowCustomChannel: boolean;
    allowUserRemoteChannel: boolean;
};

export type AdminImageBillingRule = "image_pixels" | "image_pixels_with_references" | "image_result_count";

export type AdminBillingRule = "per_request" | "per_image" | "per_second" | "per_second_by_resolution" | "per_second_plus_input_image" | "fal_actual" | "fal_actual_source_video" | "fal_actual_image" | AdminImageBillingRule;

export type AdminImagePricing = {
    tiers: Array<{ maxPixels: number; credits: number; sizes?: string[] }>;
    defaultSize?: string;
    inputImageCredits?: number;
    maxOutputImages?: number;
};

export type AdminModelCost = {
    model: string;
    resolution?: string;
    credits: number;
    inputImageCredits?: number;
    inputVideoCreditsPerSecond?: number;
    billingRule?: AdminBillingRule;
    billingMode?: "fal_actual";
    billingMultiplier?: number;
    inputTokenCreditsPerMillion?: number;
    imagePricing?: AdminImagePricing;
};

export type AdminPublicModelChannelInfo = {
	parameterTranslationModels?: string[];
	parameterTranslationFields?: Record<string, string[]>;
    id: string;
    protocol: AdminModelChannel["protocol"];
    name: string;
    baseUrl: string;
    models: string[];
    modelCapabilities?: ModelCapabilities;
    modelMetadata?: ModelMetadata;
    weight: number;
    timeout: number;
    enabled: boolean;
    remark: string;
    workflows?: WorkflowSummary[];
};

export type AdminPublicSettings = {
    announcements?: import("@/lib/announcements").AnnouncementSettings;
    homepage?: import("@/lib/homepage").HomepageSettings;
    modelChannel: AdminPublicModelChannelSettings;
    auth: {
        allowRegister: boolean;
        linuxDo: {
            enabled: boolean;
        };
        casdoor: { enabled: boolean };
    };
    storage: {
        mode: string;
        allowUserProvider: boolean;
    };
};

export type AdminStorageProvider = {
    id: string;
    name: string;
    type: "s3" | "webdav";
    endpoint: string;
    allowPrivateNetwork?: boolean;
    region: string;
    bucket: string;
    bucketInHost: boolean;
    accessKeyId: string;
    secretAccessKey: string;
    publicBaseUrl: string;
    pathPrefix: string;
    username: string;
    password: string;
    weight: number;
    enabled: boolean;
    ownerUserId: string;
    capacityBytes: number;
    capacityCheckedAt: string;
    capacityExceeded: boolean;
};

export type AdminPrivateSettings = {
    pricingMultiplier?: number;
    recharge?: import("@/services/api/recharge").RechargeSettings;
    channels: AdminModelChannel[];
    promptSync: {
        enabled: boolean;
        cron: string;
    };
    aiLog: {
        localDirectReportEnabled: boolean;
        cleanup: {
            enabled: boolean;
            retentionDays: number;
            cron: string;
        };
    };
    auth: {
        linuxDo: {
            clientId: string;
            clientSecret: string;
        };
        casdoor: { issuer: string; clientId: string; clientSecret: string; redirectUri: string };
    };
    storage: {
        mode: string;
        allowUserProvider: boolean;
        allowUserGlobalProvider: boolean;
        autoSyncAllAssets: boolean;
        providers: AdminStorageProvider[];
        roundRobinCursor: number;
        capacityCheck: {
            enabled: boolean;
            cron: string;
        };
        capacityLimitBytes: number;
    };
};

export type AdminAICallLog = {
    id: string;
    userId: string;
    userDisplayName: string;
    endpoint: string;
    method: string;
    model: string;
    channelId: string;
    channelName: string;
    status: number;
    failed: boolean;
    durationMs: number;
    credits: number;
    requestBody: string;
    responseBody: string;
    error: string;
    createdAt: string;
};

export type AdminAICallLogListResponse = {
    items: AdminAICallLog[];
    total: number;
};

export async function fetchAdminAICallLogs(token: string, query: AdminUserQuery = {}) {
    return apiGet<AdminAICallLogListResponse>("/api/admin/ai-logs", compactApiParams(query), token);
}

export async function deleteAdminAICallLogs(token: string, olderThanDays = 7) {
    return apiDelete<{ removedFiles: number }>(`/api/admin/ai-logs?olderThanDays=${encodeURIComponent(String(olderThanDays))}`, token);
}

export type AdminSettings = {
    public: AdminPublicSettings;
    private: AdminPrivateSettings;
};

export async function fetchAdminSettings(token: string) {
    return apiGet<AdminSettings>("/api/admin/settings", undefined, token);
}

export async function saveAdminSettings(token: string, settings: AdminSettings) {
    return apiPost<AdminSettings>("/api/admin/settings", settings, token);
}

export type AdminChannelActionRequest = {
    index?: number;
    channel: AdminModelChannel;
    model?: string;
    query?: string;
};

export async function fetchChannelModels(token: string, payload: AdminChannelActionRequest) {
    return apiPost<string[] | ChannelModelCatalog>("/api/admin/settings/channel-models", payload, token);
}

export async function syncChannelContracts(token: string, payload: AdminChannelActionRequest) {
    const result: ChannelModelCatalog = { models: payload.channel.models, modelCapabilities: {}, modelMetadata: {} };
    for (let start = 0; start < payload.channel.models.length; start += 20) {
        const batch = await apiPost<ChannelModelCatalog>("/api/admin/settings/channel-contracts", { ...payload, channel: { ...payload.channel, models: payload.channel.models.slice(start, start + 20) } }, token);
        Object.assign(result.modelCapabilities, batch.modelCapabilities);
        Object.assign(result.modelMetadata, batch.modelMetadata);
    }
    return result;
}

export async function testChannelModel(token: string, payload: AdminChannelActionRequest) {
    return apiPost<string>("/api/admin/settings/channel-test", payload, token);
}

export async function translateAdminModelDescription(token: string, payload: { protocol?: string; model: string; original: string }) {
    return apiPost<{ original: string; description: string }>("/api/admin/settings/model-description/translate", payload, token);
}

export type StorageCapacityResult = {
    bytes: number;
    limitBytes: number;
    overLimit: boolean;
    checkedAt: string;
    providerName: string;
};

export async function measureAdminStorageProvider(token: string, payload: { index: number; provider: AdminStorageProvider }) {
    return apiPost<StorageCapacityResult>("/api/admin/storage/measure", payload, token);
}

export type OfficialPriceRow = { model: string; resolution: string; usd?: number; inputImageUsd?: number; inputVideoUsdPerSecond?: number; billingMode?: "fal_actual"; billingRule?: "fal_actual" | "fal_actual_source_video"; prechargeBasis?: AdminVideoModelPolicy["prechargeBasis"]; inputTokenUsdPerMillion?: number; unit: string; canApply: boolean; reason?: string; details?: string; source: string };
export async function fetchChannelPrices(token: string, payload: AdminChannelActionRequest) {
    return apiPost<OfficialPriceRow[]>("/api/admin/settings/channel-prices", payload, token);
}
