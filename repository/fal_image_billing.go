package repository

import (
	"errors"
	"math"

	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrFalImageBillingDebt = errors.New("尚有 Fal 图片账单待补扣")

func checkFalImageBillingDebt(tx *gorm.DB, userID string) error {
	var count int64
	err := tx.Model(&model.FalImageBillingJob{}).Where("user_id = ? AND status = ? AND amount_due > 0",
		userID, model.FalImageBillingPaymentDue).Count(&count).Error
	if err == nil && count > 0 {
		return ErrFalImageBillingDebt
	}
	return err
}

func ListDueFalImageBillingJobs(now string, limit int) ([]model.FalImageBillingJob, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var jobs []model.FalImageBillingJob
	err = db.Where("status IN ? AND next_check_at <= ?", []string{
		model.FalImageBillingReserved, model.FalImageBillingPending, model.FalImageBillingPaymentDue,
	}, now).Order("next_check_at ASC").Limit(limit).Find(&jobs).Error
	return jobs, err
}

func AttachFalImageBillingRequest(id, requestID, now string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	update := db.Model(&model.FalImageBillingJob{}).
		Where("id = ? AND status = ? AND upstream_request_id IS NULL", id, model.FalImageBillingReserved).
		Updates(map[string]any{"upstream_request_id": requestID, "status": model.FalImageBillingPending, "next_check_at": now, "updated_at": now})
	if update.Error != nil || update.RowsAffected == 1 {
		return update.Error
	}
	var job model.FalImageBillingJob
	if err := db.First(&job, "id = ?", id).Error; err != nil {
		return err
	}
	if job.UpstreamRequestID == nil || *job.UpstreamRequestID != requestID {
		return errors.New("Fal 图片请求编号与结算记录不一致")
	}
	return nil
}

func DeferFalImageBillingCheck(id, status, message, next, now string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.FalImageBillingJob{}).Where("id = ? AND status = ?", id, status).
		Updates(map[string]any{"error": message, "next_check_at": next, "updated_at": now}).Error
}

// ReleaseFalImageBillingReserve returns the hold once. A known request ID can
// stay pending after release so a late official bill is still reconciled.
func ReleaseFalImageBillingReserve(id, expectedStatus, message, next, now string, terminal bool) error {
	return updateFalImageBillingJob(id, func(tx *gorm.DB, job model.FalImageBillingJob) error {
		if job.Status != expectedStatus || (job.Status != model.FalImageBillingReserved && job.Status != model.FalImageBillingPending) {
			return nil
		}
		updates := map[string]any{"error": message, "next_check_at": next, "updated_at": now}
		if terminal {
			updates["status"], updates["next_check_at"] = model.FalImageBillingVoid, ""
		}
		if job.ReleasedAt == "" {
			if err := applyFalImageRefund(tx, job, job.ReserveCredits, now, "fal-image-release-", "Fal 图片账单预扣返还 "); err != nil {
				return err
			}
			updates["released_at"] = now
		}
		return updateLockedFalImageBillingJob(tx, job, updates)
	})
}

func SettleFalImageBillingJob(id string, costNanoUSD int64, finalCredits float64, now, retryAt string) error {
	return updateFalImageBillingJob(id, func(tx *gorm.DB, job model.FalImageBillingJob) error {
		if job.Status == model.FalImageBillingSettled || job.Status == model.FalImageBillingVoid {
			return nil
		}
		if job.UpstreamRequestID == nil || (job.Status != model.FalImageBillingPending && job.Status != model.FalImageBillingPaymentDue) {
			return errors.New("Fal 图片请求缺少可核对的账单编号")
		}
		if job.Status == model.FalImageBillingPaymentDue {
			costNanoUSD, finalCredits = job.CostNanoUSD, job.FinalCredits
		}
		if costNanoUSD < 0 || math.IsNaN(finalCredits) || math.IsInf(finalCredits, 0) || finalCredits < 0 || finalCredits*100 > 9007199254740991 {
			return errors.New("Fal 图片账单金额无效")
		}
		finalCredits = math.Round(finalCredits*100) / 100
		collected := job.ReserveCredits
		if job.ReleasedAt != "" {
			collected = 0
		}
		difference := math.Round((finalCredits-collected)*100) / 100
		updates := map[string]any{
			"status": model.FalImageBillingSettled, "cost_nano_usd": costNanoUSD, "final_credits": finalCredits,
			"amount_due": 0, "next_check_at": "", "error": "", "settled_at": now, "updated_at": now,
		}
		if difference > 0 {
			update := tx.Model(&model.User{}).Where("id = ? AND credits >= CAST(? AS DECIMAL(20,2))", job.UserID, difference).
				Updates(map[string]any{"credits": gorm.Expr("ROUND(credits - CAST(? AS DECIMAL(20,2)), 2)", difference), "updated_at": now})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected == 0 {
				updates["status"], updates["amount_due"], updates["next_check_at"] = model.FalImageBillingPaymentDue, difference, retryAt
				updates["error"], updates["settled_at"] = "算力点不足，充值后自动补扣", ""
			} else {
				user, found, err := findUser(tx, "id = ?", job.UserID)
				if err != nil {
					return err
				}
				if !found {
					return gorm.ErrRecordNotFound
				}
				if err := saveFalImageCreditLog(tx, job, user.Credits, -difference, now, "fal-image-adjust-", "Fal 图片实际账单补扣 ", model.CreditLogTypeAIConsume); err != nil {
					return err
				}
			}
		} else if difference < 0 {
			if err := applyFalImageRefund(tx, job, -difference, now, "fal-image-adjust-", "Fal 图片实际账单差额返还 "); err != nil {
				return err
			}
		}
		return updateLockedFalImageBillingJob(tx, job, updates)
	})
}

func updateFalImageBillingJob(id string, update func(*gorm.DB, model.FalImageBillingJob) error) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var job model.FalImageBillingJob
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&job, "id = ?", id).Error; err != nil {
			return err
		}
		return update(tx, job)
	})
}

func updateLockedFalImageBillingJob(tx *gorm.DB, job model.FalImageBillingJob, values map[string]any) error {
	update := tx.Model(&model.FalImageBillingJob{}).
		Where("id = ? AND status = ? AND released_at = ?", job.ID, job.Status, job.ReleasedAt).Updates(values)
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected != 1 {
		return errors.New("Fal 图片账单已更新，请稍后重试")
	}
	return nil
}

func applyFalImageRefund(tx *gorm.DB, job model.FalImageBillingJob, amount float64, now, idPrefix, remark string) error {
	user, found, err := refundUserCredits(tx, job.UserID, amount, now)
	if err != nil {
		return err
	}
	if !found {
		return gorm.ErrRecordNotFound
	}
	return saveFalImageCreditLog(tx, job, user.Credits, amount, now, idPrefix, remark, model.CreditLogTypeAIRefund)
}

func saveFalImageCreditLog(tx *gorm.DB, job model.FalImageBillingJob, balance, amount float64, now, idPrefix, remark string, kind model.CreditLogType) error {
	return tx.Create(&model.CreditLog{
		ID: idPrefix + job.ID, UserID: job.UserID, RelatedID: job.RelatedID, Type: kind,
		Amount: amount, Balance: balance, Remark: remark + job.Model, CreatedAt: now,
	}).Error
}
