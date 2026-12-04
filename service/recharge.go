package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

var rechargeName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
var rechargeHTTP = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

func rechargeError(message string) error { return safeMessageError{message: message} }

func prepareRechargeSetting(settings *model.Settings, saved model.Settings) error {
	s := &settings.Private.Recharge
	previous := saved.Private.Recharge
	if s.APISecret == "" {
		s.APISecret = previous.APISecret
	}
	if s.WebhookSecret == "" {
		s.WebhookSecret = previous.WebhookSecret
	}
	if len(s.Packages) > 50 {
		return rechargeError("充值套餐最多 50 项")
	}
	old := map[string]model.RechargePackage{}
	for _, p := range previous.Packages {
		old[p.Product] = p
	}
	seen := map[string]bool{}
	for i := range s.Packages {
		p := &s.Packages[i]
		p.Product = strings.TrimSpace(p.Product)
		p.Name = strings.TrimSpace(p.Name)
		p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
		if !rechargeName.MatchString(p.Product) || p.Name == "" || len(p.Name) > 191 || seen[p.Product] {
			return rechargeError("请填写不重复的 Casdoor 商品名称和套餐名称")
		}
		seen[p.Product] = true
		if p.PriceMinor <= 0 || p.PriceMinor > 100000000 || p.Credits <= 0 || p.Credits > 1000000000 {
			return rechargeError("套餐金额和算力点必须为正整数，金额单位为分／美分")
		}
		if p.Currency != "CNY" && p.Currency != "USD" && p.Currency != "EUR" {
			return rechargeError("充值当前支持 CNY、USD 和 EUR")
		}
		if prev, ok := old[p.Product]; ok {
			if p.PriceMinor != prev.PriceMinor || p.Credits != prev.Credits || p.Currency != prev.Currency {
				return rechargeError("已有商品的金额、币种和点数不能修改；请创建新的 Casdoor 商品及套餐，旧套餐可停用")
			}
			p.Since = prev.Since
		} else {
			p.Since = now()
		}
	}
	for name := range old {
		if !seen[name] {
			return rechargeError("已有套餐请停用，保留映射以便付款到账核对，不可直接删除")
		}
	}
	if !s.Enabled {
		return nil
	}
	if !settings.Public.Auth.Casdoor.Enabled {
		return rechargeError("请先开启 Casdoor 登录，再开启充值")
	}
	if err := validateCasdoorSetting(settings.Private.Auth.Casdoor); err != nil {
		return err
	}
	s.Organization = strings.TrimSpace(s.Organization)
	s.APIKey = strings.TrimSpace(s.APIKey)
	if !rechargeName.MatchString(s.Organization) || s.APIKey == "" || s.APISecret == "" || len(s.WebhookSecret) < 32 {
		return rechargeError("请填写 Casdoor 组织、查询凭据和至少 32 位的支付通知密钥")
	}
	return nil
}

type rechargePayment struct {
	Owner       string      `json:"owner"`
	Name        string      `json:"name"`
	User        string      `json:"user"`
	State       string      `json:"state"`
	Type        string      `json:"type"`
	Products    []string    `json:"products"`
	Currency    string      `json:"currency"`
	Price       json.Number `json:"price"`
	CreatedTime string      `json:"createdTime"`
}

func casdoorRead(ctx context.Context, settings model.Settings, resource, id string, target any) error {
	return casdoorRequest(ctx, settings, http.MethodGet, resource, url.Values{"id": {id}}, target)
}

func casdoorRequest(ctx context.Context, settings model.Settings, method, resource string, query url.Values, target any) error {
	base, err := casdoorURL(settings.Private.Auth.Casdoor.Issuer)
	if err != nil {
		return err
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/" + resource
	base.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, base.String(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(settings.Private.Recharge.APIKey, settings.Private.Recharge.APISecret)
	res, err := rechargeHTTP.Do(req)
	if err != nil {
		return rechargeError("无法查询 Casdoor，请稍后重试")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return rechargeError("Casdoor 查询失败，请检查查询凭据和权限")
	}
	var body struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body) != nil || body.Status != "ok" || len(body.Data) == 0 || string(body.Data) == "null" {
		return rechargeError("Casdoor 未返回有效记录，请检查交易编号及查询权限")
	}
	if json.Unmarshal(body.Data, target) != nil {
		return rechargeError("Casdoor 记录格式不正确")
	}
	return nil
}
func rechargeIdentity(issuer, subject string) string {
	key := sha256.Sum256([]byte(strings.TrimRight(strings.TrimSpace(issuer), "/") + "\x00" + subject))
	return hex.EncodeToString(key[:])
}
func rechargeReceiptID(issuer, paymentID string) string {
	return rechargeIdentity(issuer, "payment:"+paymentID)
}
func paymentMinor(value json.Number) (int64, error) {
	n, ok := new(big.Rat).SetString(string(value))
	if !ok {
		return 0, errors.New("invalid amount")
	}
	n.Mul(n, big.NewRat(100, 1))
	if !n.IsInt() || !n.Num().IsInt64() {
		return 0, errors.New("invalid amount")
	}
	return n.Num().Int64(), nil
}

// Only server-fetched Paid payments can reach the atomic credit operation.
func SettleCasdoorPayment(ctx context.Context, paymentID, expectedUser string) (model.RechargeReceipt, error) {
	return settleCasdoorPayment(ctx, paymentID, expectedUser, true)
}

func settleCasdoorPayment(ctx context.Context, paymentID, expectedUser string, syncPending bool) (model.RechargeReceipt, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return model.RechargeReceipt{}, err
	}
	s := settings.Private.Recharge
	if !s.Enabled {
		return model.RechargeReceipt{}, rechargeError("充值暂未开启")
	}
	parts := strings.Split(paymentID, "/")
	if len(parts) != 2 || parts[0] != s.Organization || !rechargeName.MatchString(parts[1]) {
		return model.RechargeReceipt{}, rechargeError("交易编号须为配置组织/交易名称")
	}
	issuer := strings.TrimRight(strings.TrimSpace(settings.Private.Auth.Casdoor.Issuer), "/")
	id := rechargeReceiptID(issuer, paymentID)
	if receipt, found, err := repository.RechargeByID(id); err != nil {
		return receipt, err
	} else if found {
		if expectedUser != "" && receipt.UserID != expectedUser {
			return model.RechargeReceipt{}, rechargeError("交易不属于当前画布账号")
		}
		return receipt, nil
	}
	var payment rechargePayment
	if err := casdoorRead(ctx, settings, "get-payment", paymentID, &payment); err != nil {
		return model.RechargeReceipt{}, err
	}
	if payment.Owner != s.Organization || payment.Name != parts[1] || strings.EqualFold(payment.Type, "Dummy") {
		return model.RechargeReceipt{}, rechargeError("交易尚未支付成功，或属于不支持的模拟支付")
	}
	if len(payment.Products) != 1 {
		return model.RechargeReceipt{}, rechargeError("充值仅支持单个固定金额商品，请联系管理员核对")
	}
	var pack *model.RechargePackage
	for i := range s.Packages {
		if s.Packages[i].Product == payment.Products[0] {
			pack = &s.Packages[i]
			break
		}
	}
	if pack == nil {
		return model.RechargeReceipt{}, rechargeError("付款商品未配置为算力套餐")
	}
	amount, err := paymentMinor(payment.Price)
	if err != nil || amount != pack.PriceMinor || payment.Currency != pack.Currency {
		return model.RechargeReceipt{}, rechargeError("实付金额或币种与套餐不符，请联系管理员核对")
	}
	paidCreated, err := time.Parse(time.RFC3339Nano, payment.CreatedTime)
	since, sinceErr := time.Parse(time.RFC3339Nano, pack.Since)
	if err != nil || sinceErr != nil || paidCreated.Before(since) || paidCreated.After(time.Now().Add(5*time.Minute)) {
		return model.RechargeReceipt{}, rechargeError("该交易不在套餐启用后的有效范围内，请联系管理员核对")
	}
	if payment.User == "" || len(payment.User) > 400 || strings.ContainsAny(payment.User, "/\\\r\n\t") {
		return model.RechargeReceipt{}, rechargeError("付款账号格式不正确")
	}
	var payer struct {
		ID    string `json:"id"`
		Owner string `json:"owner"`
		Name  string `json:"name"`
	}
	if err := casdoorRead(ctx, settings, "get-user", payment.Owner+"/"+payment.User, &payer); err != nil {
		return model.RechargeReceipt{}, err
	}
	if payer.ID == "" || payer.Owner != payment.Owner || payer.Name != payment.User {
		return model.RechargeReceipt{}, rechargeError("无法核实付款账号")
	}
	identity := rechargeIdentity(issuer, payer.ID)
	user, found, err := repository.GetUserByID("casdoor-" + identity)
	if err != nil {
		return model.RechargeReceipt{}, err
	}
	if !found || user.CasdoorID != identity || user.Status != model.UserStatusActive {
		return model.RechargeReceipt{}, rechargeError("请先用付款时的 Casdoor 账号登录画布，或联系管理员处理禁用账号")
	}
	if expectedUser != "" && user.ID != expectedUser {
		return model.RechargeReceipt{}, rechargeError("交易不属于当前画布账号，请使用付款时的 Casdoor 账号登录")
	}
	// Only synchronize an eligible Stripe payment after verifying its package and payer.
	// Casdoor re-queries Stripe; this endpoint never creates or charges a payment.
	if syncPending && payment.State == "Created" && payment.Type == "Stripe" {
		var updated rechargePayment
		if err := casdoorRequest(ctx, settings, http.MethodPost, "notify-payment/"+paymentID, nil, &updated); err != nil {
			return model.RechargeReceipt{}, err
		}
		return settleCasdoorPayment(ctx, paymentID, expectedUser, false)
	}
	if payment.State != "Paid" {
		return model.RechargeReceipt{}, rechargeError("付款尚未完成，系统会自动继续核对，请勿重复付款")
	}
	receipt := model.RechargeReceipt{ID: id, UserID: user.ID, Issuer: issuer, PaymentID: paymentID, Product: pack.Product, PackageName: pack.Name, Currency: pack.Currency, PriceMinor: pack.PriceMinor, Credits: pack.Credits, PaymentCreatedAt: payment.CreatedTime, CreatedAt: now()}
	extra, _ := json.Marshal(map[string]any{"paymentId": paymentID, "product": pack.Product, "currency": pack.Currency, "priceMinor": pack.PriceMinor})
	ledger := model.CreditLog{ID: "recharge-" + id, UserID: user.ID, Type: model.CreditLogTypeRecharge, Amount: float64(pack.Credits), RelatedID: id, Remark: "Casdoor 充值：" + pack.Name, Extra: string(extra), CreatedAt: receipt.CreatedAt}
	if _, err := repository.CreditRecharge(receipt, ledger); err != nil {
		return model.RechargeReceipt{}, err
	}
	return receipt, nil
}

func CasdoorRechargeWebhook(ctx context.Context, secret string, body []byte) error {
	settings, err := repository.GetSettings()
	if err != nil {
		return err
	}
	key := settings.Private.Recharge.WebhookSecret
	if !settings.Private.Recharge.Enabled || len(key) < 32 || subtle.ConstantTimeCompare([]byte(secret), []byte(key)) != 1 {
		return rechargeError("支付通知认证失败")
	}
	var record struct {
		Action     string `json:"action"`
		Response   string `json:"response"`
		RequestURI string `json:"requestUri"`
	}
	if json.Unmarshal(body, &record) != nil {
		return rechargeError("支付通知格式错误")
	}
	if record.Action != "notify-payment" {
		return nil
	}
	var envelope struct {
		Data rechargePayment `json:"data"`
	}
	_ = json.Unmarshal([]byte(record.Response), &envelope)
	paymentID := envelope.Data.Owner + "/" + envelope.Data.Name
	if envelope.Data.Name == "" {
		parsed, err := url.Parse(record.RequestURI)
		if err != nil {
			return rechargeError("支付通知缺少交易编号")
		}
		parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(parts) != 4 || parts[0] != "api" || parts[1] != "notify-payment" {
			return rechargeError("支付通知缺少交易编号")
		}
		paymentID = parts[2] + "/" + parts[3]
	}
	_, err = SettleCasdoorPayment(ctx, paymentID, "")
	return err
}

type RechargeOffer struct {
	model.RechargePackage
	URL string `json:"url"`
}

func UserRechargeInfo(user model.AuthUser) (any, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	s := settings.Private.Recharge
	offers := []RechargeOffer{}
	if s.Enabled {
		for _, p := range s.Packages {
			if p.Enabled {
				offers = append(offers, RechargeOffer{RechargePackage: p, URL: strings.TrimRight(settings.Private.Auth.Casdoor.Issuer, "/") + "/products/" + url.PathEscape(s.Organization) + "/" + url.PathEscape(p.Product) + "/buy"})
			}
		}
	}
	stored, found, err := repository.GetUserByID(user.ID)
	if err != nil {
		return nil, err
	}
	receipts, err := repository.UserRechargeReceipts(user.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"enabled": s.Enabled, "eligible": found && stored.CasdoorID != "", "balance": stored.Credits, "packages": offers, "receipts": receipts}, nil
}
