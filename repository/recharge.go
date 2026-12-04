package repository

import (
	"errors"
	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func CreditRecharge(receipt model.RechargeReceipt, ledger model.CreditLog) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	credited := false
	err = db.Transaction(func(tx *gorm.DB) error {
		inserted := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt)
		if inserted.Error != nil {
			return inserted.Error
		}
		if inserted.RowsAffected == 0 {
			var existing model.RechargeReceipt
			if err := tx.First(&existing, "id = ?", receipt.ID).Error; err != nil {
				return err
			}
			if existing.UserID != receipt.UserID {
				return errors.New("recharge identity mismatch")
			}
			return nil
		}
		update := tx.Model(&model.User{}).Where("id = ? AND status = ?", receipt.UserID, model.UserStatusActive).Updates(map[string]any{
			"credits": gorm.Expr("ROUND(credits + CAST(? AS DECIMAL(20,2)), 2)", receipt.Credits), "updated_at": receipt.CreatedAt,
		})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return errors.New("recharge account unavailable")
		}
		var user model.User
		if err := tx.First(&user, "id = ?", receipt.UserID).Error; err != nil {
			return err
		}
		ledger.Balance = user.Credits
		if err := tx.Create(&ledger).Error; err != nil {
			return err
		}
		credited = true
		return nil
	})
	return credited && err == nil, err
}

func RechargeByID(id string) (model.RechargeReceipt, bool, error) {
	db, err := DB()
	if err != nil {
		return model.RechargeReceipt{}, false, err
	}
	var row model.RechargeReceipt
	err = db.First(&row, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, false, nil
	}
	return row, err == nil, err
}

func UserRechargeReceipts(userID string) ([]model.RechargeReceipt, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	rows := []model.RechargeReceipt{}
	err = db.Where("user_id = ?", userID).Order("created_at DESC").Limit(100).Find(&rows).Error
	return rows, err
}
