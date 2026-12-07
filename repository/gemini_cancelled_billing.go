package repository

import (
	"errors"
	"math"
	"strings"

	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RefundCancelledGeminiBeforeSubmit is only for a caller that knows no provider
// submission occurred, or received an explicit rejection without upstream IDs.
// Uncertain network outcomes must never call this recovery path.
func RefundCancelledGeminiBeforeSubmit(userID, taskID, expectedFingerprint, timestamp string) (bool, error) {
	return RefundCancelledFalBeforeSubmit(userID, taskID, expectedFingerprint, "", timestamp)
}

// expectedModel is set only for a task quoted with the explicit Fal billing rule.
func RefundCancelledFalBeforeSubmit(userID, taskID, expectedFingerprint, expectedModel, timestamp string) (bool, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(taskID) == "" || strings.TrimSpace(expectedFingerprint) == "" {
		return false, errors.New("取消返还的任务信息不完整")
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	refunded := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var task model.VideoTask
		query := cancelledFalRecoveryQuery(tx, userID, taskID, expectedFingerprint, expectedModel).Clauses(clause.Locking{Strength: "UPDATE"})
		if err := query.First(&task).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		credits := math.Round(task.Credits*100) / 100
		if math.IsNaN(task.Credits) || math.IsInf(task.Credits, 0) || credits <= 0 || credits*100 > 9007199254740991 {
			return errors.New("取消返还的预扣金额无效")
		}
		update := cancelledFalRecoveryQuery(tx, userID, taskID, expectedFingerprint, expectedModel).Where("revision = ?", task.Revision).
			Updates(map[string]any{"billing_status": "void", "billing_final_credits": 0, "billing_amount_due": 0, "billing_error": "", "billing_next_check_at": "", "refunded_at": timestamp, "updated_at": timestamp, "revision": gorm.Expr("revision + 1")})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return nil
		}
		user, found, err := refundUserCredits(tx, userID, credits, timestamp)
		if err != nil {
			return err
		}
		if !found {
			return gorm.ErrRecordNotFound
		}
		log := model.CreditLog{ID: "gemini-cancelled-refund-" + task.ID, UserID: userID, Type: model.CreditLogTypeAIRefund, Amount: credits, Balance: user.Credits, RelatedID: task.ID, Remark: "Gemini 提交前取消返还预扣", CreatedAt: timestamp}
		if expectedModel != "" {
			log.Remark = "Fal 提交前取消返还预扣"
		}
		if err := tx.Create(&log).Error; err != nil {
			return err
		}
		refunded = true
		return nil
	})
	return refunded && err == nil, err
}

// RetainCancelledGeminiSubmission preserves the provider request after a user
// cancelled while a known accepted request was in flight. It never refunds.
func RetainCancelledGeminiSubmission(userID, taskID, expectedFingerprint, upstreamTaskID, upstreamVideoID, timestamp string) (bool, error) {
	return RetainCancelledFalSubmission(userID, taskID, expectedFingerprint, "", upstreamTaskID, upstreamVideoID, timestamp)
}

func RetainCancelledFalSubmission(userID, taskID, expectedFingerprint, expectedModel, upstreamTaskID, upstreamVideoID, timestamp string) (bool, error) {
	upstreamTaskID, upstreamVideoID = strings.TrimSpace(upstreamTaskID), strings.TrimSpace(upstreamVideoID)
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(taskID) == "" || strings.TrimSpace(expectedFingerprint) == "" || upstreamTaskID == "" {
		return false, errors.New("取消任务的上游编号信息不完整")
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	retained := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var task model.VideoTask
		query := cancelledFalRecoveryQuery(tx, userID, taskID, expectedFingerprint, expectedModel).Clauses(clause.Locking{Strength: "UPDATE"})
		if err := query.First(&task).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		update := cancelledFalRecoveryQuery(tx, userID, taskID, expectedFingerprint, expectedModel).Where("revision = ?", task.Revision).
			Updates(map[string]any{"upstream_task_id": upstreamTaskID, "upstream_video_id": upstreamVideoID, "billing_error": "", "billing_next_check_at": "", "updated_at": timestamp, "revision": gorm.Expr("revision + 1")})
		if update.Error != nil {
			return update.Error
		}
		retained = update.RowsAffected == 1
		return nil
	})
	return retained && err == nil, err
}

func cancelledFalRecoveryQuery(tx *gorm.DB, userID, taskID, expectedFingerprint, expectedModel string) *gorm.DB {
	query := tx.Model(&model.VideoTask{}).Where("id = ? AND user_id = ? AND request_fingerprint = ?", taskID, userID, expectedFingerprint).
		Where("status = ? AND billing_mode = ? AND billing_status = ?", "cancelled", model.BillingRuleFalActual, "pending").
		Where("(upstream_task_id = '' OR upstream_task_id IS NULL) AND (upstream_video_id = '' OR upstream_video_id IS NULL)").
		Where("refunded_at = '' OR refunded_at IS NULL")
	if expectedModel != "" {
		return query.Where("model = ? AND billing_channel_fingerprint <> ''", expectedModel)
	}
	return query.Where("model IN ?", []string{"google/gemini-omni-flash/v1.2/edit", "google/gemini-omni-flash/v1.2/extend", "google/gemini-omni-flash/v1.2/reference-to-video", "google/gemini-omni-flash/v1.2/upscale"})
}
