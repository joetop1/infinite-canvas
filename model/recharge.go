package model

// CasdoorRechargeSetting is private: API and notification secrets never reach public settings.
type CasdoorRechargeSetting struct {
	Enabled       bool              `json:"enabled"`
	Organization  string            `json:"organization"`
	APIKey        string            `json:"apiKey"`
	APISecret     string            `json:"apiSecret"`
	WebhookSecret string            `json:"webhookSecret"`
	Packages      []RechargePackage `json:"packages"`
}

type RechargePackage struct {
	Product    string `json:"product"`
	Name       string `json:"name"`
	Currency   string `json:"currency"`
	PriceMinor int64  `json:"priceMinor"`
	Credits    int64  `json:"credits"`
	Enabled    bool   `json:"enabled"`
	Since      string `json:"since"`
}

// RechargeReceipt and the credit ledger are committed in the same database transaction.
type RechargeReceipt struct {
	ID               string `json:"id" gorm:"primaryKey;size:64"`
	UserID           string `json:"userId" gorm:"index"`
	Issuer           string `json:"-"`
	PaymentID        string `json:"paymentId" gorm:"size:255"`
	Product          string `json:"product" gorm:"size:191"`
	PackageName      string `json:"packageName" gorm:"size:191"`
	Currency         string `json:"currency" gorm:"size:8"`
	PriceMinor       int64  `json:"priceMinor"`
	Credits          int64  `json:"credits"`
	PaymentCreatedAt string `json:"paymentCreatedAt" gorm:"size:64"`
	CreatedAt        string `json:"createdAt" gorm:"size:64;index"`
}
