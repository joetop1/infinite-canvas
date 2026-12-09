package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

var falBillingHTTPClient = func() *http.Client {
	client := *SafeProxyHTTPClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}()
var falBillingAccessCache = struct {
	sync.Mutex
	items map[string]falBillingAccessEntry
}{items: map[string]falBillingAccessEntry{}}

type falBillingAccessEntry struct {
	until time.Time
	err   error
}

var falBillingWorkerOnce sync.Once

type falBillingEvent struct {
	RequestID   string       `json:"request_id"`
	EndpointID  string       `json:"endpoint_id"`
	CostNanoUSD *json.Number `json:"cost_estimate_nano_usd"`
	CostTotal   *json.Number `json:"cost_total"`
	Currency    string       `json:"currency"`
}

func officialFalBillingChannel(channel model.ModelChannel) bool {
	if !IsFalChannel(channel) || strings.TrimSpace(channel.APIKey) == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(channel.BaseURL))
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.User == nil && (u.Hostname() == "queue.fal.run" || u.Hostname() == "fal.run") && (u.Port() == "" || u.Port() == "443") && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}

// Includes the immutable model identity and credential without retaining a copy of the key.
func FalBillingChannelFingerprint(channel model.ModelChannel, name string) string {
	value := channel.ID + "\x00" + strings.TrimRight(strings.TrimSpace(channel.BaseURL), "/") + "\x00" + FalAuthorizationHeader(channel.APIKey) + "\x00" + name
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func EnsureFalBillingAccess(ctx context.Context, channel model.ModelChannel) error {
	if !officialFalBillingChannel(channel) {
		return safeMessageError{message: "实际账单结算仅支持 Fal 官方渠道，请检查渠道地址和账单密钥"}
	}
	key := FalBillingChannelFingerprint(channel, "")
	falBillingAccessCache.Lock()
	entry, ok := falBillingAccessCache.items[key]
	falBillingAccessCache.Unlock()
	if ok && time.Now().Before(entry.until) {
		return entry.err
	}
	// A random request ID proves access without retrieving unrelated billing history.
	events, err := readFalBillingEvents(ctx, channel, uuid.NewString(), "", "")
	if err == nil && len(events) != 0 {
		err = errors.New("账单权限核对返回异常，尚未允许提交模型")
	}
	ttl := 2 * time.Minute
	if err != nil {
		ttl = 30 * time.Second
	}
	falBillingAccessCache.Lock()
	if len(falBillingAccessCache.items) > 128 {
		for k, v := range falBillingAccessCache.items {
			if time.Now().After(v.until) {
				delete(falBillingAccessCache.items, k)
			}
		}
	}
	falBillingAccessCache.items[key] = falBillingAccessEntry{time.Now().Add(ttl), err}
	falBillingAccessCache.Unlock()
	return err
}

func readFalBillingEvents(ctx context.Context, channel model.ModelChannel, requestID, endpoint, start string) ([]falBillingEvent, error) {
	if !officialFalBillingChannel(channel) {
		return nil, safeMessageError{message: "仅允许从 Fal 官方渠道读取实际账单"}
	}
	values := url.Values{"request_id": {requestID}, "source": {"billed"}, "limit": {"2"}}
	if endpoint != "" {
		values.Set("endpoint_id", endpoint)
	}
	if start != "" {
		values.Set("start", start)
	}
	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(callCtx, http.MethodGet, "https://api.fal.ai/v1/models/billing-events?"+values.Encode(), nil)
	if err != nil {
		return nil, errors.New("无法创建账单核对请求")
	}
	request.Header.Set("Authorization", FalAuthorizationHeader(channel.APIKey))
	response, err := falBillingHTTPClient.Do(request)
	if err != nil {
		return nil, safeMessageError{message: "官方账单服务暂时无法连接，将稍后重试"}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusForbidden {
		return nil, safeMessageError{message: "Fal 密钥缺少 BILLING 账单读取权限，请配置同时具备模型调用与账单读取权限的密钥"}
	}
	if response.StatusCode != http.StatusOK {
		return nil, safeMessageError{message: fmt.Sprintf("官方账单服务返回 HTTP %d，将稍后重试", response.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (512<<10)+1))
	if err != nil || len(data) > 512<<10 {
		return nil, errors.New("官方账单返回不完整，将稍后重试")
	}
	var payload struct {
		Events     *[]falBillingEvent `json:"billing_events"`
		HasMore    *bool              `json:"has_more"`
		NextCursor json.RawMessage    `json:"next_cursor"`
	}
	if json.Unmarshal(data, &payload) != nil || payload.Events == nil || payload.HasMore == nil || *payload.HasMore || string(payload.NextCursor) != "null" {
		return nil, errors.New("官方账单返回不完整，将稍后重试")
	}
	return *payload.Events, nil
}

func falBillingCost(events []falBillingEvent, requestID, endpoint string) (int64, error) {
	if len(events) != 1 {
		return 0, errors.New("官方账单尚未生成或存在多条记录，等待核对")
	}
	event := events[0]
	if event.RequestID != requestID || event.EndpointID != endpoint || (event.Currency != "" && event.Currency != "USD") {
		return 0, errors.New("官方账单身份或币种无法对应，需人工核对")
	}
	var nano int64
	if event.CostNanoUSD != nil {
		value, err := event.CostNanoUSD.Int64()
		if err != nil || value < 0 {
			return 0, errors.New("官方账单金额无效")
		}
		nano = value
		if event.CostTotal != nil {
			total, ok := new(big.Rat).SetString(event.CostTotal.String())
			if !ok || total.Sign() < 0 {
				return 0, errors.New("官方账单金额无效")
			}
			total.Mul(total, big.NewRat(1000000000, 1))
			difference := new(big.Rat).Sub(total, new(big.Rat).SetInt64(nano))
			difference.Abs(difference)
			if difference.Cmp(big.NewRat(1, 1)) > 0 {
				return 0, errors.New("官方账单金额字段不一致")
			}
		}
	} else {
		if event.CostTotal == nil {
			return 0, errors.New("官方账单缺少总金额")
		}
		total, ok := new(big.Rat).SetString(event.CostTotal.String())
		if !ok || total.Sign() < 0 {
			return 0, errors.New("官方账单金额无效")
		}
		total.Mul(total, big.NewRat(1000000000, 1))
		rounded, err := roundPositiveBillingRat(total)
		if err != nil {
			return 0, err
		}
		nano = rounded
	}
	return nano, nil
}

func roundPositiveBillingRat(value *big.Rat) (int64, error) {
	if value.Sign() < 0 {
		return 0, errors.New("账单金额不能为负数")
	}
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(value.Num(), value.Denom(), remainder)
	if new(big.Int).Lsh(remainder, 1).Cmp(value.Denom()) >= 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	if !quotient.IsInt64() {
		return 0, errors.New("账单金额超出可核对范围")
	}
	return quotient.Int64(), nil
}

func falBillingCredits(nanoUSD int64, multiplier float64) (float64, error) {
	if nanoUSD < 0 || !validPricingMultiplier(multiplier) || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return 0, errors.New("账单或售价倍率无效")
	}
	factor, ok := new(big.Rat).SetString(strconv.FormatFloat(multiplier, 'g', -1, 64))
	if !ok {
		return 0, errors.New("售价倍率无效")
	}
	// Convert USD to 100 credits, then to integer cents, rounding only once.
	cents := new(big.Rat).Mul(new(big.Rat).SetInt64(nanoUSD), factor)
	cents.Quo(cents, big.NewRat(100000, 1))
	rounded, err := roundPositiveBillingRat(cents)
	if err != nil || rounded > 9007199254740991 {
		return 0, errors.New("实际售价超出可核对范围")
	}
	return float64(rounded) / 100, nil
}

func StartFalBillingWorker() {
	falBillingWorkerOnce.Do(func() {
		for _, process := range []func(){processDueFalBilling, processDueFalImageBilling} {
			go func() {
				ticker := time.NewTicker(30 * time.Second)
				defer ticker.Stop()
				for {
					process()
					<-ticker.C
				}
			}()
		}
	})
}

func runFalBillingBatch[T any](batch []T, settle func(T)) {
	slots := make(chan struct{}, 3)
	var group sync.WaitGroup
	for _, item := range batch {
		group.Add(1)
		go func(item T) {
			defer group.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			settle(item)
		}(item)
	}
	group.Wait()
}

func processDueFalBilling() {
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	seen := map[string]bool{}
	for {
		tasks, err := repository.ListDueVideoBillingTasks(stamp, 100)
		if err != nil || len(tasks) == 0 {
			return
		}
		settings, err := repository.GetSettings()
		if err != nil {
			return
		}
		batch := make([]model.VideoTask, 0, len(tasks))
		for _, task := range tasks {
			if !seen[task.ID] {
				seen[task.ID] = true
				batch = append(batch, task)
			}
		}
		runFalBillingBatch(batch, func(task model.VideoTask) {
			settleFalBillingTask(context.Background(), settings.Private.Channels, task)
		})
		if len(tasks) < 100 || len(batch) == 0 {
			return
		}
	}
}

func settleFalBillingTask(ctx context.Context, channels []model.ModelChannel, task model.VideoTask) {
	stamp := time.Now().UTC()
	timestamp := stamp.Format(time.RFC3339Nano)
	deferCheck := func(message string) {
		delay := 30 * time.Second
		oldNext, e1 := time.Parse(time.RFC3339Nano, task.BillingNextCheckAt)
		oldUpdate, e2 := time.Parse(time.RFC3339Nano, task.UpdatedAt)
		if e1 == nil && e2 == nil && oldNext.After(oldUpdate) {
			delay = 2 * oldNext.Sub(oldUpdate)
			if delay < 30*time.Second {
				delay = 30 * time.Second
			}
			if delay > 10*time.Minute {
				delay = 10 * time.Minute
			}
		}
		_ = repository.DeferVideoBillingCheck(task.ID, message, stamp.Add(delay).Format(time.RFC3339Nano), timestamp)
	}
	if task.BillingStatus == "payment_due" {
		if _, err := repository.SettleVideoBilling(task.ID, task.BillingCostNanoUSD, task.BillingFinalCredits, timestamp); err != nil {
			deferCheck("账单补扣暂时失败，系统将重试")
		}
		return
	}
	var channel model.ModelChannel
	matches := 0
	for _, candidate := range channels {
		if candidate.ID == task.ChannelID {
			channel = candidate
			matches++
		}
	}
	if matches != 1 || task.BillingChannelFingerprint == "" || FalBillingChannelFingerprint(channel, task.Model) != task.BillingChannelFingerprint {
		deferCheck("渠道或密钥已变更，需人工核对原请求账单")
		return
	}
	created, err := time.Parse(time.RFC3339Nano, task.CreatedAt)
	if err != nil || stamp.Sub(created) > 89*24*time.Hour {
		deferCheck("请求时间无法自动核对，需人工核对账单")
		return
	}
	events, err := readFalBillingEvents(ctx, channel, task.UpstreamTaskID, task.Model, created.Add(-time.Hour).UTC().Format(time.RFC3339Nano))
	if err != nil {
		deferCheck(err.Error())
		return
	}
	cost, err := falBillingCost(events, task.UpstreamTaskID, task.Model)
	if err != nil {
		deferCheck(err.Error())
		return
	}
	credits, err := falBillingCredits(cost, task.BillingMultiplier)
	if err != nil {
		deferCheck(err.Error())
		return
	}
	if _, err := repository.SettleVideoBilling(task.ID, cost, credits, timestamp); err != nil {
		deferCheck("账单结算暂时失败，系统将重试")
	}
}
