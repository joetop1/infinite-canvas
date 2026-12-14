package model

import "encoding/json"

type SettingKey string

const (
	SettingKeyPublic                 SettingKey = "public"
	SettingKeyPrivate                SettingKey = "private"
	SettingKeyAgentSkillsInitialized SettingKey = "agent-skills-initialized"
	SettingKeyPromptSources          SettingKey = "prompt-sources"

	StorageProviderTypeS3     = "s3"
	StorageProviderTypeWebDAV = "webdav"
)

// ModelChannel 模型渠道配置。
type ModelChannel struct {
	StrictContracts bool            `json:"strictContracts,omitempty"`
	ID              string          `json:"id"`
	Protocol        string          `json:"protocol"`
	Name            string          `json:"name"`
	BaseURL         string          `json:"baseUrl"`
	APIKey          string          `json:"apiKey"`
	Models          []string        `json:"models"`
	Weight          int             `json:"weight"`
	Timeout         int             `json:"timeout"`
	Enabled         bool            `json:"enabled"`
	Remark          string          `json:"remark"`
	UploadAPIKey    string          `json:"uploadApiKey,omitempty"`
	BridgeID        string          `json:"bridgeId,omitempty"`
	ComfyURL        string          `json:"comfyUrl,omitempty"`
	WorkflowDir     string          `json:"workflowDir,omitempty"`
	Workflows       []WorkflowEntry `json:"workflows,omitempty"`

	ModelMetadata        map[string]json.RawMessage    `json:"modelMetadata,omitempty"`
	ModelCapabilities    map[string]string             `json:"modelCapabilities,omitempty"`
	ParameterTranslation string                        `json:"parameterTranslation,omitempty"`
	VideoPolicies        map[string]VideoModelPolicy   `json:"videoPolicies,omitempty"`
	ImageUpscalePolicies map[string]ImageUpscalePolicy `json:"imageUpscalePolicies,omitempty"`
	ImageInputPolicies   map[string]ImageInputPolicy   `json:"imageInputPolicies,omitempty"`
}

const (
	MediaContractModeImageUpscale    = "image_upscale"
	MediaContractModeImageEdit       = "image_edit"
	MediaContractModeDensePerception = "dense_perception"
	MediaContractModeVideoToImage    = "video_to_image"
)

type ImageInputPolicy struct {
	Mode              string   `json:"mode"`
	MaxInputImages    int      `json:"maxInputImages"`
	MaxVideoBytes     int64    `json:"maxVideoBytes,omitempty"`
	Resolutions       []string `json:"resolutions"`
	DefaultResolution string   `json:"defaultResolution"`
	Tasks             []string `json:"tasks,omitempty"`
	DefaultTask       string   `json:"defaultTask,omitempty"`
}

type ImageUpscalePolicy struct {
	MaxInputImages    int      `json:"maxInputImages"`
	Resolutions       []string `json:"resolutions"`
	DefaultResolution string   `json:"defaultResolution"`
}

// VideoModelPolicy applies to one exact Fal endpoint in a system channel.
type VideoModelPolicy struct {
	Mode                        string                     `json:"mode,omitempty"`
	PrechargeBasis              string                     `json:"prechargeBasis,omitempty"`
	OutputDurationOffsetSeconds float64                    `json:"outputDurationOffsetSeconds,omitempty"`
	AutoOutputSeconds           float64                    `json:"autoOutputSeconds,omitempty"`
	VideoInputMultiplier        float64                    `json:"videoInputMultiplier,omitempty"`
	Images                      *VideoPolicyMediaLimits    `json:"images,omitempty"`
	Videos                      *VideoPolicyMediaLimits    `json:"videos,omitempty"`
	Audios                      *VideoPolicyMediaLimits    `json:"audios,omitempty"`
	SourceVideo                 *VideoPolicyMediaLimits    `json:"sourceVideo,omitempty"`
	VideoTotalSeconds           float64                    `json:"videoTotalSeconds,omitempty"`
	OfficialPricing             VideoPolicyOfficialPricing `json:"officialPricing"`
}

type VideoPolicyMediaLimits struct {
	MaxItems     int      `json:"maxItems"`
	MinSeconds   float64  `json:"minSeconds,omitempty"`
	MaxSeconds   float64  `json:"maxSeconds,omitempty"`
	TotalSeconds float64  `json:"totalSeconds,omitempty"`
	MaxBytes     int64    `json:"maxBytes"`
	Formats      []string `json:"formats,omitempty"`
	MinSide      int      `json:"minSide,omitempty"`
	MaxShortSide int      `json:"maxShortSide,omitempty"`
	MaxLongSide  int      `json:"maxLongSide,omitempty"`
	MinFPS       float64  `json:"minFps,omitempty"`
	MaxFPS       float64  `json:"maxFps,omitempty"`
}

const (
	VideoPolicyModeMotionTransfer       = "motion_transfer"
	VideoPolicyModeReferenceVideo       = "reference_video"
	VideoPolicyModeEditVideo            = "edit_video"
	VideoPolicyModeExtendVideo          = "extend_video"
	VideoPolicyPrechargeDriverDuration  = "driver_duration"
	VideoPolicyPrechargeEstimatedOutput = "estimated_output_duration"
	VideoPriceMappingFalToken           = "fal_video_token"
	VideoPriceMappingFalFlatSeconds     = "fal_flat_seconds"
	VideoPriceMappingFalSplitSeconds    = "fal_split_seconds"
)

type VideoPolicyOfficialPricing struct {
	Kind        string   `json:"kind"`
	Resolutions []string `json:"resolutions"`
}

type WorkflowFieldMapping struct {
	ID                 string `json:"id,omitempty"`
	NodeID             string `json:"nodeId"`
	ClassType          string `json:"classType,omitempty"`
	FieldName          string `json:"fieldName"`
	FieldType          string `json:"fieldType,omitempty"`
	Label              string `json:"label,omitempty"`
	Role               string `json:"role,omitempty"`
	SafeToOverride     *bool  `json:"safeToOverride,omitempty"`
	OptionsSource      string `json:"optionsSource,omitempty"`
	Source             string `json:"source,omitempty"`
	SourceIndex        int    `json:"sourceIndex,omitempty"`
	ImageOrder         int    `json:"imageOrder,omitempty"`
	FieldValue         any    `json:"fieldValue,omitempty"`
	Value              any    `json:"value,omitempty"`
	Default            any    `json:"default,omitempty"`
	DefaultValue       any    `json:"defaultValue,omitempty"`
	Enabled            *bool  `json:"enabled,omitempty"`
	Required           bool   `json:"required,omitempty"`
	RandomEnabled      bool   `json:"randomEnabled,omitempty"`
	BindPrompt         bool   `json:"bindPrompt,omitempty"`
	SourceFromUpstream bool   `json:"sourceFromUpstream,omitempty"`
	SourceAutomatic    *bool  `json:"sourceAutomatic,omitempty"`
	Options            []any  `json:"options,omitempty"`
	Min                any    `json:"min,omitempty"`
	Max                any    `json:"max,omitempty"`
	Step               any    `json:"step,omitempty"`
}

type WorkflowEntry struct {
	Provider      string                 `json:"provider"`
	Kind          string                 `json:"kind"`
	WorkflowID    string                 `json:"workflowId"`
	Title         string                 `json:"title"`
	Capability    string                 `json:"capability"`
	Enabled       bool                   `json:"enabled"`
	Fields        []WorkflowFieldMapping `json:"fields"`
	WorkflowJSON  map[string]any         `json:"workflowJson,omitempty"`
	WorkflowGraph map[string]any         `json:"workflowGraph,omitempty"`
}

type WorkflowSummary struct {
	Provider   string `json:"provider"`
	Kind       string `json:"kind"`
	WorkflowID string `json:"workflowId"`
	Title      string `json:"title"`
	Capability string `json:"capability"`
	Enabled    bool   `json:"enabled"`
}

const (
	BillingRulePerRequest                = "per_request"
	BillingRulePerImage                  = "per_image"
	BillingRuleImagePixels               = "image_pixels"
	BillingRuleImagePixelsWithReferences = "image_pixels_with_references"
	BillingRuleImageResultCount          = "image_result_count"
	BillingRulePerSecond                 = "per_second"
	BillingRulePerSecondByResolution     = "per_second_by_resolution"
	BillingRulePerSecondPlusInputImage   = "per_second_plus_input_image"
	BillingRuleFalActual                 = "fal_actual"
	BillingRuleFalActualSourceVideo      = "fal_actual_source_video"
)

// ModelCost 模型算力点配置。
type ModelCost struct {
	Model                       string              `json:"model"`
	Resolution                  string              `json:"resolution,omitempty"`
	Credits                     float64             `json:"credits"`
	InputImageCredits           float64             `json:"inputImageCredits,omitempty"`
	InputVideoCreditsPerSecond  float64             `json:"inputVideoCreditsPerSecond,omitempty"`
	BillingRule                 string              `json:"billingRule,omitempty"`
	BillingMode                 string              `json:"billingMode,omitempty"`
	BillingMultiplier           float64             `json:"billingMultiplier,omitempty"`
	InputTokenCreditsPerMillion float64             `json:"inputTokenCreditsPerMillion,omitempty"`
	ImagePricing                *ImagePricingPolicy `json:"imagePricing,omitempty"`
}

type ImagePricingPolicy struct {
	Tiers             []ImagePricingTier `json:"tiers"`
	InputImageCredits float64            `json:"inputImageCredits,omitempty"`
	MaxOutputImages   int                `json:"maxOutputImages,omitempty"`
	DefaultSize       string             `json:"defaultSize,omitempty"`
}

type ImagePricingTier struct {
	MaxPixels int64    `json:"maxPixels"`
	Credits   float64  `json:"credits"`
	Sizes     []string `json:"sizes,omitempty"`
}

// PublicModelChannelSetting 公开模型渠道配置。
type PublicModelChannelSetting struct {
	AvailableModels        []string                 `json:"availableModels"`
	AvailableWorkflows     []string                 `json:"availableWorkflows"`
	ModelCosts             []ModelCost              `json:"modelCosts"`
	Channels               []PublicModelChannelInfo `json:"channels"`
	DefaultModel           string                   `json:"defaultModel"`
	DefaultImageModel      string                   `json:"defaultImageModel"`
	DefaultVideoModel      string                   `json:"defaultVideoModel"`
	DefaultTextModel       string                   `json:"defaultTextModel"`
	SystemPrompt           string                   `json:"systemPrompt"`
	SystemPrompts          SystemPromptSetting      `json:"systemPrompts"`
	AllowCustomChannel     *bool                    `json:"allowCustomChannel"`
	AllowUserRemoteChannel *bool                    `json:"allowUserRemoteChannel"`
}

type SystemPromptSetting struct {
	Image         string `json:"image"`
	Video         string `json:"video"`
	Text          string `json:"text"`
	Workflow      string `json:"workflow"`
	WorkflowAgent string `json:"workflowAgent"`
}

type PublicModelChannelInfo struct {
	StrictContracts            bool                `json:"strictContracts,omitempty"`
	ParameterTranslationModels []string            `json:"parameterTranslationModels,omitempty"`
	ParameterTranslationFields map[string][]string `json:"parameterTranslationFields,omitempty"`
	ID                         string              `json:"id"`
	Protocol                   string              `json:"protocol"`
	Name                       string              `json:"name"`
	BaseURL                    string              `json:"baseUrl"`
	Models                     []string            `json:"models"`
	Weight                     int                 `json:"weight"`
	Timeout                    int                 `json:"timeout"`
	Enabled                    bool                `json:"enabled"`
	Remark                     string              `json:"remark"`
	Workflows                  []WorkflowSummary   `json:"workflows,omitempty"`

	ModelMetadata     map[string]json.RawMessage `json:"modelMetadata,omitempty"`
	ModelCapabilities map[string]string          `json:"modelCapabilities,omitempty"`
}

// PublicSetting 公开配置。
type PublicSetting struct {
	Announcements *AnnouncementSetting      `json:"announcements,omitempty"`
	Homepage      *HomepageSetting          `json:"homepage,omitempty"`
	ModelChannel  PublicModelChannelSetting `json:"modelChannel"`
	Auth          PublicAuthSetting         `json:"auth"`
	Storage       PublicStorageSetting      `json:"storage"`
}

// A missing announcement setting retains the upstream announcements.
type AnnouncementSetting struct {
	Enabled  bool           `json:"enabled"`
	Items    []Announcement `json:"items"`
	Revision string         `json:"revision,omitempty"`
}

type Announcement struct {
	Enabled  bool   `json:"enabled"`
	Text     string `json:"text"`
	LinkText string `json:"linkText"`
	LinkURL  string `json:"linkUrl"`
}

// HomepageSetting 保存首页展示内容，空指针沿用上游默认内容。
type HomepageSetting struct {
	Banners     []HomepageBanner `json:"banners"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	ButtonText  string           `json:"buttonText"`
	ButtonURL   string           `json:"buttonUrl"`
}

type HomepageBanner struct {
	ImageURL string `json:"imageUrl"`
	VideoURL string `json:"videoUrl"`
	LinkURL  string `json:"linkUrl"`
	Alt      string `json:"alt"`
}

type PublicStorageSetting struct {
	Mode                    string `json:"mode"`
	AllowUserProvider       bool   `json:"allowUserProvider"`
	AllowUserGlobalProvider bool   `json:"allowUserGlobalProvider"`
}

type PublicStorageConfig struct {
	PublicStorageSetting
	AutoSyncAllAssets bool `json:"autoSyncAllAssets"`
}

type PublicAuthSetting struct {
	AllowRegister *bool                    `json:"allowRegister"`
	LinuxDo       PublicLinuxDoAuthSetting `json:"linuxDo"`
	Casdoor       PublicCasdoorAuthSetting `json:"casdoor"`
}

type PublicCasdoorAuthSetting struct {
	Enabled bool `json:"enabled"`
}

type PublicLinuxDoAuthSetting struct {
	Enabled bool `json:"enabled"`
}

// PrivateSetting 私有配置。
type PrivateSetting struct {
	PricingMultiplier float64                `json:"pricingMultiplier"`
	Recharge          CasdoorRechargeSetting `json:"recharge"`
	Channels          []ModelChannel         `json:"channels"`
	PromptSync        PromptSyncSetting      `json:"promptSync"`
	AILog             AILogSetting           `json:"aiLog"`
	Auth              PrivateAuthSetting     `json:"auth"`
	Storage           PrivateStorageSetting  `json:"storage"`
}

type AILogSetting struct {
	LocalDirectReportEnabled *bool               `json:"localDirectReportEnabled"`
	Cleanup                  AILogCleanupSetting `json:"cleanup"`
}

type AILogCleanupSetting struct {
	Enabled       *bool  `json:"enabled"`
	RetentionDays int    `json:"retentionDays"`
	Cron          string `json:"cron"`
}

type PrivateStorageSetting struct {
	Mode                    string                      `json:"mode"`
	AllowUserProvider       bool                        `json:"allowUserProvider"`
	AllowUserGlobalProvider bool                        `json:"allowUserGlobalProvider"`
	AutoSyncAllAssets       bool                        `json:"autoSyncAllAssets"`
	Providers               []StorageProvider           `json:"providers"`
	RoundRobinCursor        int                         `json:"roundRobinCursor"`
	CapacityCheck           StorageCapacityCheckSetting `json:"capacityCheck"`
	CapacityLimitBytes      int64                       `json:"capacityLimitBytes"`
}

type StorageProvider struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Type                string `json:"type"`
	Endpoint            string `json:"endpoint"`
	AllowPrivateNetwork bool   `json:"allowPrivateNetwork,omitempty"`
	Region              string `json:"region"`
	Bucket              string `json:"bucket"`
	BucketInHost        bool   `json:"bucketInHost,omitempty"`
	AccessKeyID         string `json:"accessKeyId"`
	SecretAccessKey     string `json:"secretAccessKey"`
	PublicBaseURL       string `json:"publicBaseUrl"`
	PathPrefix          string `json:"pathPrefix"`
	Username            string `json:"username"`
	Password            string `json:"password"`
	Weight              int    `json:"weight"`
	Enabled             bool   `json:"enabled"`
	OwnerUserID         string `json:"ownerUserId"`
	CapacityBytes       int64  `json:"capacityBytes"`
	CapacityCheckedAt   string `json:"capacityCheckedAt"`
	CapacityExceeded    bool   `json:"capacityExceeded"`
}

type StorageCapacityCheckSetting struct {
	Enabled *bool  `json:"enabled"`
	Cron    string `json:"cron"`
}

// PromptSyncSetting 提示词定时同步配置。
type PromptSyncSetting struct {
	Enabled *bool  `json:"enabled"`
	Cron    string `json:"cron"`
}

type PrivateAuthSetting struct {
	LinuxDo PrivateLinuxDoAuthSetting `json:"linuxDo"`
	Casdoor PrivateCasdoorAuthSetting `json:"casdoor"`
}

type PrivateCasdoorAuthSetting struct {
	Issuer       string `json:"issuer"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	RedirectURI  string `json:"redirectUri"`
}

type PrivateLinuxDoAuthSetting struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// Setting 系统配置。
type Setting struct {
	Key       SettingKey      `json:"key" gorm:"primaryKey"`
	Value     json.RawMessage `json:"value" gorm:"serializer:json"`
	CreatedAt string          `json:"createdAt" gorm:"size:64"`
	UpdatedAt string          `json:"updatedAt" gorm:"size:64"`
}

// Settings 系统公开和私有配置。
type Settings struct {
	Public  PublicSetting  `json:"public"`
	Private PrivateSetting `json:"private"`
}
