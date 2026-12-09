package model

const BillingRuleFalActualImage = "fal_actual_image"

const (
	FalImageBillingReserved   = "reserved"
	FalImageBillingPending    = "pending"
	FalImageBillingPaymentDue = "payment_due"
	FalImageBillingSettled    = "settled"
	FalImageBillingVoid       = "void"
)

// FalImageBillingJob records one request independently of the image task's life cycle.
type FalImageBillingJob struct {
	ID                 string  `gorm:"primaryKey;size:191"`
	UserID             string  `gorm:"size:191;index:idx_fal_image_billing_user_status,priority:1"`
	RelatedID          string  `gorm:"size:191"`
	Model              string  `gorm:"size:191"`
	ChannelID          string  `gorm:"size:191"`
	ChannelFingerprint string  `gorm:"size:64"`
	UpstreamRequestID  *string `gorm:"size:128;uniqueIndex"`
	ReserveCredits     float64 `gorm:"type:decimal(20,2)"`
	Multiplier         float64
	Status             string `gorm:"size:32;index:idx_fal_image_billing_due,priority:1;index:idx_fal_image_billing_user_status,priority:2"`
	NextCheckAt        string `gorm:"size:64;index:idx_fal_image_billing_due,priority:2"`
	CreatedAt          string `gorm:"size:64"`
	UpdatedAt          string `gorm:"size:64"`
	ReleasedAt         string `gorm:"size:64"`
	SettledAt          string `gorm:"size:64"`
	Error              string `gorm:"type:text"`
	CostNanoUSD        int64
	FinalCredits       float64 `gorm:"type:decimal(20,2)"`
	AmountDue          float64 `gorm:"type:decimal(20,2)"`
}
