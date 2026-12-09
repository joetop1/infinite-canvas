package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

const (
	defaultFalImageBillingMultiplier = 1.5
	falImageBillingHold              = 24 * time.Hour
	falImageBillingLookupWindow      = 89 * 24 * time.Hour
)

var falImageBillingRequestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type FalImageBillingQuote struct {
	Reserve     float64
	Multiplier  float64
	fingerprint string
}

func falImageBillingMultiplier(value float64) float64 {
	if value == 0 {
		return defaultFalImageBillingMultiplier
	}
	return value
}

func validateFalActualImageChannels(costs []model.ModelCost, channels []model.ModelChannel) error {
	for _, price := range costs {
		if price.BillingRule != model.BillingRuleFalActualImage {
			continue
		}
		for _, channel := range channels {
			if !channel.Enabled || !slices.Contains(channel.Models, price.Model) {
				continue
			}
			if !falActualImageChannel(channel) {
				return safeMessageError{message: fmt.Sprintf("模型 %s 的实际账单计费需要启用统一模型适配的 Fal 官方渠道", price.Model)}
			}
			capability := channel.ModelCapabilities[price.Model]
			if entry := cachedMediaContract(channel, price.Model); entry != nil && entry.Description.Capability != "" {
				capability = entry.Description.Capability
			}
			if capability != "" && capability != "image" {
				return safeMessageError{message: fmt.Sprintf("模型 %s 不是图片模型，不能使用图片实际账单计费", price.Model)}
			}
		}
	}
	return nil
}

func falActualImageChannel(channel model.ModelChannel) bool {
	return officialFalBillingChannel(channel) && channel.StrictContracts && strings.TrimSpace(channel.ParameterTranslation) == ""
}

func (billing RequestBilling) FalImageBillingQuote(ctx context.Context, channel model.ModelChannel, payload map[string]any) (FalImageBillingQuote, error) {
	quote, err := billing.falImageBillingQuote(channel, payload)
	if err != nil {
		return FalImageBillingQuote{}, err
	}
	if err := EnsureFalBillingAccess(ctx, channel); err != nil {
		return FalImageBillingQuote{}, err
	}
	return quote, nil
}

func (billing RequestBilling) falImageBillingQuote(channel model.ModelChannel, payload map[string]any) (FalImageBillingQuote, error) {
	if billing.Rule != model.BillingRuleFalActualImage || !falActualImageChannel(channel) {
		return FalImageBillingQuote{}, safeMessageError{message: "图片实际账单计费仅支持已启用统一模型适配的 Fal 官方渠道"}
	}
	if err := billing.Validate(); err != nil {
		return FalImageBillingQuote{}, err
	}
	entry := loadMediaContract(channel, billing.name)
	if entry.Description.Status != "ready" || entry.Description.Capability != "image" || entry.Schema == nil || payload == nil {
		return FalImageBillingQuote{}, safeMessageError{message: "请先同步图片模型规范，完成图片实际账单适配"}
	}
	if err := entry.Schema.Validate(payload); err != nil {
		return FalImageBillingQuote{}, safeMessageError{message: "图片计费参数不符合官方规范：" + contractValidationMessage(err)}
	}
	bindings := entry.Description.Bindings
	var resolution string
	for _, role := range []string{"resolution", "size"} {
		value := payload[bindings[role].Name]
		if dimensions, ok := value.(map[string]any); ok {
			resolution = falImageBillingDimensions(dimensions["width"], dimensions["height"])
		} else {
			resolution = contractText(value)
		}
		if resolution != "" {
			break
		}
	}
	if resolution == "" {
		resolution = falImageBillingDimensions(payload[bindings["width"].Name], payload[bindings["height"].Name])
	}
	price := modelCostForResolution(billing.costs, billing.name, resolution)
	if price.Credits <= 0 || price.Credits*100 > 9007199254740991 || math.IsNaN(price.Credits) || math.IsInf(price.Credits, 0) {
		return FalImageBillingQuote{}, safeMessageError{message: "此图片规格缺少有效的每次预扣点数，请联系管理员"}
	}
	return FalImageBillingQuote{
		Reserve: normalizeCredits(price.Credits), Multiplier: falImageBillingMultiplier(price.BillingMultiplier),
		fingerprint: FalBillingChannelFingerprint(channel, billing.name),
	}, nil
}

func falImageBillingDimensions(width, height any) string {
	w, wok := imagePricingInteger(width)
	h, hok := imagePricingInteger(height)
	if !wok || !hok {
		return ""
	}
	return fmt.Sprintf("%dx%d", w, h)
}

// ReserveFalImageBilling commits the reserve and durable job together, before
// the Fal POST. Canvas retries for the same task cannot reserve or submit twice.
func ReserveFalImageBilling(quote FalImageBillingQuote, userID, canvasTaskID string, channel model.ModelChannel, name string) (string, error) {
	id := "img-" + uuid.NewString()
	if canvasTaskID != "" {
		sum := sha256.Sum256([]byte(userID + "\x00" + canvasTaskID))
		id = "canvas-" + hex.EncodeToString(sum[:])
	}
	relatedID := canvasTaskID
	if relatedID == "" {
		relatedID = id
	}
	stamp := time.Now().UTC()
	now := stamp.Format(time.RFC3339Nano)
	job := model.FalImageBillingJob{
		ID: id, UserID: userID, RelatedID: relatedID, Model: name, ChannelID: channel.ID, ChannelFingerprint: quote.fingerprint,
		ReserveCredits: quote.Reserve, Multiplier: quote.Multiplier, Status: model.FalImageBillingReserved,
		CreatedAt: now, UpdatedAt: now, NextCheckAt: stamp.Add(falImageBillingHold).Format(time.RFC3339Nano),
	}
	_, ok, err := repository.ConsumeUserCredits(userID, quote.Reserve, now, model.CreditLog{
		ID: "fal-image-reserve-" + id, UserID: userID, RelatedID: relatedID, Type: model.CreditLogTypeAIConsume,
		Amount: -quote.Reserve, Remark: "Fal 图片预扣 " + name, CreatedAt: now,
	}, &job)
	if errors.Is(err, repository.ErrFalImageBillingDebt) {
		return "", safeMessageError{message: "还有 Fal 图片账单待补扣，请充值后再试"}
	}
	if err != nil {
		return "", err
	}
	if !ok {
		return "", safeMessageError{message: "算力点不足"}
	}
	return id, nil
}

func RecordFalImageBillingRequest(jobID, requestID string) error {
	requestID = strings.TrimSpace(requestID)
	if !falImageBillingRequestID.MatchString(requestID) {
		return errors.New("Fal 未提供可核对的图片请求编号")
	}
	return repository.AttachFalImageBillingRequest(jobID, requestID, time.Now().UTC().Format(time.RFC3339Nano))
}

func VoidUnsubmittedFalImageBilling(jobID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return repository.ReleaseFalImageBillingReserve(jobID, model.FalImageBillingReserved, "Fal 未接受请求，已返还预扣", "", now, true)
}

func processDueFalImageBilling() {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	jobs, err := repository.ListDueFalImageBillingJobs(now, 100)
	if err != nil || len(jobs) == 0 {
		return
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return
	}
	// Reuse the video worker's bounded concurrency, without waiting for the
	// image response or adding another background process.
	runFalBillingBatch(jobs, func(job model.FalImageBillingJob) {
		settleFalImageBillingJob(context.Background(), settings.Private.Channels, job, time.Now().UTC())
	})
}

func settleFalImageBillingJob(ctx context.Context, channels []model.ModelChannel, job model.FalImageBillingJob, now time.Time) {
	if job.Status == model.FalImageBillingSettled || job.Status == model.FalImageBillingVoid {
		return
	}
	timestamp := now.Format(time.RFC3339Nano)
	next := now.Add(30 * time.Second).Format(time.RFC3339Nano)
	if job.Status == model.FalImageBillingPaymentDue {
		if err := repository.SettleFalImageBillingJob(job.ID, job.CostNanoUSD, job.FinalCredits, timestamp, next); err != nil {
			_ = repository.DeferFalImageBillingCheck(job.ID, job.Status, "账单补扣暂时失败，系统将重试", next, timestamp)
		}
		return
	}
	created, parseErr := time.Parse(time.RFC3339Nano, job.CreatedAt)
	if job.Status == model.FalImageBillingReserved || job.UpstreamRequestID == nil {
		_ = repository.ReleaseFalImageBillingReserve(job.ID, job.Status, "未取得可核对的 Fal 请求编号，已返还预扣", "", timestamp, true)
		return
	}
	if parseErr != nil || now.Sub(created) >= falImageBillingLookupWindow {
		_ = repository.ReleaseFalImageBillingReserve(job.ID, job.Status, "超过官方账单自动核对期限，已返还未结算预扣", "", timestamp, true)
		return
	}
	deferCheck := func(message string) {
		if now.Sub(created) >= falImageBillingHold {
			later := now.Add(6 * time.Hour).Format(time.RFC3339Nano)
			_ = repository.ReleaseFalImageBillingReserve(job.ID, job.Status, message+"，已返还预扣，仍会核对延迟账单", later, timestamp, false)
			return
		}
		oldNext, e1 := time.Parse(time.RFC3339Nano, job.NextCheckAt)
		oldUpdated, e2 := time.Parse(time.RFC3339Nano, job.UpdatedAt)
		if e1 == nil && e2 == nil && oldNext.After(oldUpdated) {
			delay := min(max(2*oldNext.Sub(oldUpdated), 30*time.Second), 10*time.Minute)
			next = now.Add(delay).Format(time.RFC3339Nano)
		}
		_ = repository.DeferFalImageBillingCheck(job.ID, job.Status, message, next, timestamp)
	}
	var channel model.ModelChannel
	matches := 0
	for _, candidate := range channels {
		if candidate.ID == job.ChannelID {
			channel = candidate
			matches++
		}
	}
	if matches != 1 || job.ChannelFingerprint == "" || FalBillingChannelFingerprint(channel, job.Model) != job.ChannelFingerprint {
		deferCheck("渠道或密钥已变更，暂无法核对原请求账单")
		return
	}
	requestID := *job.UpstreamRequestID
	events, err := readFalBillingEvents(ctx, channel, requestID, job.Model, created.Add(-time.Hour).UTC().Format(time.RFC3339Nano))
	if err != nil {
		deferCheck(err.Error())
		return
	}
	cost, err := falBillingCost(events, requestID, job.Model)
	if err != nil {
		deferCheck(err.Error())
		return
	}
	credits, err := falBillingCredits(cost, job.Multiplier)
	if err != nil {
		deferCheck(err.Error())
		return
	}
	if err := repository.SettleFalImageBillingJob(job.ID, cost, credits, timestamp, next); err != nil {
		deferCheck("账单结算暂时失败，系统将重试")
	}
}
