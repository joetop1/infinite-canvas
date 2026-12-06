package repository

import (
	"errors"
	"math"
	"time"

	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// HasVideoBillingDebt must be checked inside the same transaction that reserves funds.
func HasVideoBillingDebt(tx *gorm.DB, userID string) (bool, error) {
	if tx == nil {
		var err error
		tx, err = DB()
		if err != nil {
			return false, err
		}
	}
	var count int64
	err := tx.Model(&model.VideoTask{}).Where("user_id = ? AND billing_mode = ? AND billing_status = ? AND billing_amount_due > 0", userID, "fal_actual", "payment_due").Count(&count).Error
	return count > 0, err
}

func ListDueVideoBillingTasks(now string, limit int) ([]model.VideoTask, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit < 1 {
		limit = 100
	}
	var tasks []model.VideoTask
	err = db.Omit("RequestBody", "ResponseBody", "LastResponse", "ParameterTranslationSnapshot", "ErrorDetail").
		Where("billing_mode = ?", "fal_actual").
		Where("(billing_status = ? OR (billing_status = ? AND status IN ? AND upstream_task_id <> ''))", "payment_due", "pending", []string{"completed", "failed", "cancelled", "canceled"}).
		Where("billing_next_check_at = '' OR billing_next_check_at IS NULL OR billing_next_check_at <= ?", now).
		Order("COALESCE(billing_next_check_at, '') ASC").Order("created_at ASC").Limit(limit).Find(&tasks).Error
	return tasks, err
}

func DeferVideoBillingCheck(id, message, next, now string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.VideoTask{}).Where("id = ? AND billing_mode = ? AND billing_status IN ?", id, "fal_actual", []string{"pending", "payment_due"}).
		Updates(map[string]any{"billing_error": message, "billing_next_check_at": next, "updated_at": now}).Error
}

// SettleVideoBilling commits the balance, ledger and task together. A confirmed
// unpaid bill is immutable and retried using its saved amount after a recharge.
func SettleVideoBilling(id string, costNanoUSD int64, finalCredits float64, now string) (model.VideoTask, error) {
	db, err := DB()
	if err != nil {
		return model.VideoTask{}, err
	}
	var task model.VideoTask
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "id = ?", id).Error; err != nil {
			return err
		}
		if task.BillingMode != "fal_actual" {
			return errors.New("此任务未启用实际账单结算")
		}
		if task.BillingStatus == "settled" || task.BillingStatus == "void" {
			return nil
		}
		if task.BillingStatus != "pending" && task.BillingStatus != "payment_due" {
			return errors.New("账单结算状态无效")
		}
		if task.BillingStatus == "pending" {
			terminal := task.Status == "completed" || task.Status == "failed" || task.Status == "cancelled" || task.Status == "canceled"
			if !terminal || task.UpstreamTaskID == "" {
				return errors.New("任务尚未结束或缺少上游请求，暂不能结算")
			}
		}
		if task.BillingStatus == "payment_due" {
			costNanoUSD = task.BillingCostNanoUSD
			finalCredits = task.BillingFinalCredits
		}
		if costNanoUSD < 0 || math.IsNaN(finalCredits) || math.IsInf(finalCredits, 0) || finalCredits < 0 || finalCredits*100 > 9007199254740991 {
			return errors.New("已确认的账单金额无效")
		}
		finalCredits = math.Round(finalCredits*100) / 100
		collected := task.Credits
		if task.RefundedAt != "" {
			collected = 0
		}
		if math.IsNaN(collected) || math.IsInf(collected, 0) || collected < 0 {
			return errors.New("已预扣的账单金额无效")
		}
		difference := math.Round((finalCredits-collected)*100) / 100
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", task.UserID).Error; err != nil {
			return err
		}
		status, amountDue, next, errorText := "settled", 0.0, "", ""
		var ledger *model.CreditLog
		if difference > 0 {
			update := tx.Model(&model.User{}).Where("id = ? AND credits >= CAST(? AS DECIMAL(20,2))", task.UserID, difference).
				Updates(map[string]any{"credits": gorm.Expr("ROUND(credits - CAST(? AS DECIMAL(20,2)), 2)", difference), "updated_at": now})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected == 0 {
				status, amountDue, errorText = "payment_due", difference, "算力点不足，充值后自动补扣"
				stamp, err := time.Parse(time.RFC3339Nano, now)
				if err != nil {
					return errors.New("账单核对时间无效")
				}
				next = stamp.Add(30 * time.Second).UTC().Format(time.RFC3339Nano)
			} else {
				ledger = &model.CreditLog{Type: model.CreditLogTypeAIConsume, Amount: -difference, Remark: "Fal 实际账单补扣 " + task.Model}
			}
		} else if difference < 0 {
			if _, found, err := refundUserCredits(tx, task.UserID, -difference, now); err != nil {
				return err
			} else if !found {
				return gorm.ErrRecordNotFound
			}
			ledger = &model.CreditLog{Type: model.CreditLogTypeAIRefund, Amount: -difference, Remark: "Fal 实际账单差额返还 " + task.Model}
		}
		updates := map[string]any{"billing_status": status, "billing_cost_nano_usd": costNanoUSD, "billing_final_credits": finalCredits, "billing_amount_due": amountDue, "billing_next_check_at": next, "billing_error": errorText, "updated_at": now, "revision": gorm.Expr("revision + 1")}
		if status == "settled" {
			updates["credits"] = finalCredits
			updates["billing_settled_at"] = now
			// Prior refunds remain in the ledger; the task now represents the final amount collected.
			updates["refunded_at"] = ""
		}
		changed := tx.Model(&model.VideoTask{}).Where("id = ? AND revision = ? AND billing_status = ?", task.ID, task.Revision, task.BillingStatus).Updates(updates)
		if changed.Error != nil {
			return changed.Error
		}
		if changed.RowsAffected != 1 {
			return errors.New("账单状态已更新，请稍后重试")
		}
		if ledger != nil {
			if err := tx.First(&user, "id = ?", task.UserID).Error; err != nil {
				return err
			}
			ledger.ID = "fal-billing-" + task.ID
			ledger.UserID = task.UserID
			ledger.RelatedID = task.ID
			ledger.Balance = user.Credits
			ledger.CreatedAt = now
			if err := tx.Create(ledger).Error; err != nil {
				return err
			}
		}
		return tx.First(&task, "id = ?", task.ID).Error
	})
	return task, err
}
