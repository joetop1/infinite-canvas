package repository

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/libtnb/sqlite"
	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
)

const billingTestNow = "2026-12-06T12:00:00Z"

func videoBillingTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	oldDB, oldErr := db, dbErr
	testDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "billing.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_txlock=immediate"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := testDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	db, dbErr = testDB, nil
	dbOnce.Do(func() {})
	t.Cleanup(func() {
		db, dbErr = oldDB, oldErr
		if oldDB == nil {
			dbOnce = sync.Once{}
		}
		_ = sqlDB.Close()
	})
	if err := testDB.AutoMigrate(&model.User{}, &model.VideoTask{}, &model.CreditLog{}); err != nil {
		t.Fatal(err)
	}
	return testDB
}

func createBillingFixture(t *testing.T, testDB *gorm.DB, balance, reserved float64) model.VideoTask {
	t.Helper()
	user := model.User{ID: "billing-buyer", Username: "billing-buyer", Credits: balance, Status: model.UserStatusActive}
	if err := testDB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	task := model.VideoTask{ID: "billing-task", UserID: user.ID, Model: "google/gemini-omni-flash/v1.2/image-to-video", ChannelID: "fal-channel", UpstreamTaskID: "fal-request", Status: "completed", Phase: model.GenerationCompleted, Revision: 7, Credits: reserved, ReservedCredits: reserved, BillingMode: "fal_actual", BillingMultiplier: 1.5, BillingStatus: "pending", CreatedAt: "2026-12-06T11:00:00Z", UpdatedAt: "2026-12-06T11:30:00Z"}
	if err := testDB.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	return task
}

func assertBillingBalance(t *testing.T, testDB *gorm.DB, want float64) {
	t.Helper()
	var user model.User
	if err := testDB.First(&user, "id = ?", "billing-buyer").Error; err != nil {
		t.Fatal(err)
	}
	if user.Credits != want {
		t.Fatalf("balance=%v, want=%v", user.Credits, want)
	}
}

func TestVideoBillingSettlementIsAtomicAndIdempotent(t *testing.T) {
	for _, test := range []struct {
		name                                                string
		balance, reserved, final, wantBalance, ledgerAmount float64
		ledgerType                                          model.CreditLogType
	}{
		{"refund", 50, 50, 30, 70, 20, model.CreditLogTypeAIRefund},
		{"supplement", 50, 50, 80, 20, -30, model.CreditLogTypeAIConsume},
		{"explicit_zero_bill", 50, 50, 0, 100, 50, model.CreditLogTypeAIRefund},
	} {
		t.Run(test.name, func(t *testing.T) {
			testDB := videoBillingTestDB(t)
			original := createBillingFixture(t, testDB, test.balance, test.reserved)
			var group sync.WaitGroup
			errs := make(chan error, 12)
			for i := 0; i < 12; i++ {
				group.Add(1)
				go func() {
					defer group.Done()
					_, err := SettleVideoBilling(original.ID, 200000000, test.final, billingTestNow)
					errs <- err
				}()
			}
			group.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Fatal(err)
				}
			}
			assertBillingBalance(t, testDB, test.wantBalance)
			var task model.VideoTask
			if err := testDB.First(&task, "id = ?", original.ID).Error; err != nil {
				t.Fatal(err)
			}
			if task.BillingStatus != "settled" || task.Credits != test.final || task.BillingAmountDue != 0 || task.BillingSettledAt != billingTestNow || task.Revision != original.Revision+1 {
				t.Fatalf("unexpected settled task: %+v", task)
			}
			var logs []model.CreditLog
			if err := testDB.Find(&logs).Error; err != nil {
				t.Fatal(err)
			}
			if len(logs) != 1 || logs[0].Amount != test.ledgerAmount || logs[0].Type != test.ledgerType || logs[0].Balance != test.wantBalance || logs[0].RelatedID != original.ID {
				t.Fatalf("ledger=%+v", logs)
			}
			if _, err := SettleVideoBilling(original.ID, 900000000, 900, billingTestNow); err != nil {
				t.Fatal(err)
			}
			assertBillingBalance(t, testDB, test.wantBalance)
		})
	}
}

func TestVideoBillingDueUsesConfirmedBillAfterRecharge(t *testing.T) {
	testDB := videoBillingTestDB(t)
	original := createBillingFixture(t, testDB, 5, 10)
	task, err := SettleVideoBilling(original.ID, 200000000, 30, billingTestNow)
	if err != nil {
		t.Fatal(err)
	}
	if task.BillingStatus != "payment_due" || task.BillingAmountDue != 20 || task.BillingFinalCredits != 30 || task.BillingCostNanoUSD != 200000000 || task.Credits != 10 || task.Revision != 8 {
		t.Fatalf("unexpected due task: %+v", task)
	}
	assertBillingBalance(t, testDB, 5)
	var logs int64
	testDB.Model(&model.CreditLog{}).Count(&logs)
	if logs != 0 {
		t.Fatal("insufficient balance partially debited")
	}
	if debt, err := HasVideoBillingDebt(nil, original.UserID); err != nil || !debt {
		t.Fatalf("missing debt: %v %v", debt, err)
	}
	// A changed provider bill or multiplier cannot change an already confirmed debt.
	if err := testDB.Model(&model.User{}).Where("id = ?", original.UserID).Update("credits", 100).Error; err != nil {
		t.Fatal(err)
	}
	task, err = SettleVideoBilling(original.ID, 900000000, 999, "2026-12-06T12:01:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if task.BillingStatus != "settled" || task.BillingAmountDue != 0 || task.Credits != 30 || task.BillingFinalCredits != 30 || task.BillingCostNanoUSD != 200000000 || task.Revision != 9 {
		t.Fatalf("confirmed amount changed: %+v", task)
	}
	assertBillingBalance(t, testDB, 80)
	if debt, err := HasVideoBillingDebt(testDB, original.UserID); err != nil || debt {
		t.Fatalf("debt remained after payment: %v %v", debt, err)
	}
	testDB.Model(&model.CreditLog{}).Count(&logs)
	if logs != 1 {
		t.Fatalf("debt settlement logs=%d", logs)
	}
}

func TestVideoBillingAlreadyRefundedTaskStartsFromZeroCollected(t *testing.T) {
	testDB := videoBillingTestDB(t)
	original := createBillingFixture(t, testDB, 100, 50)
	if err := testDB.Model(&model.VideoTask{}).Where("id = ?", original.ID).Updates(map[string]any{"status": "failed", "refunded_at": "2026-12-06T11:40:00Z"}).Error; err != nil {
		t.Fatal(err)
	}
	task, err := SettleVideoBilling(original.ID, 100000000, 10, billingTestNow)
	if err != nil {
		t.Fatal(err)
	}
	if task.Credits != 10 || task.BillingStatus != "settled" || task.RefundedAt != "" {
		t.Fatalf("task=%+v", task)
	}
	assertBillingBalance(t, testDB, 90)
	var log model.CreditLog
	if err := testDB.First(&log, "related_id = ?", original.ID).Error; err != nil {
		t.Fatal(err)
	}
	if log.Type != model.CreditLogTypeAIConsume || log.Amount != -10 {
		t.Fatalf("refunded reserve charged twice: %+v", log)
	}
}

func TestVideoBillingRollsBackBalanceAndStateWhenLedgerFails(t *testing.T) {
	for _, final := range []float64{30, 80} {
		t.Run(fmt.Sprintf("final_%v", final), func(t *testing.T) {
			testDB := videoBillingTestDB(t)
			original := createBillingFixture(t, testDB, 50, 50)
			if err := testDB.Create(&model.CreditLog{ID: "fal-billing-" + original.ID}).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := SettleVideoBilling(original.ID, 200000000, final, billingTestNow); err == nil {
				t.Fatal("expected ledger conflict")
			}
			assertBillingBalance(t, testDB, 50)
			var task model.VideoTask
			if err := testDB.First(&task, "id = ?", original.ID).Error; err != nil {
				t.Fatal(err)
			}
			if task.BillingStatus != "pending" || task.Credits != 50 || task.Revision != original.Revision || task.BillingSettledAt != "" || task.BillingCostNanoUSD != 0 {
				t.Fatalf("transaction state escaped rollback: %+v", task)
			}
		})
	}
}

func TestVideoBillingDueListingAndBackoffDoNotStarveNewTasks(t *testing.T) {
	testDB := videoBillingTestDB(t)
	task := createBillingFixture(t, testDB, 50, 10)
	fixtures := []struct {
		id, status, mode, billing, next, upstream string
		hidden                                    bool
	}{
		{"hidden", "failed", "fal_actual", "pending", "", "hidden-request", true},
		{"cancelled", "cancelled", "fal_actual", "pending", "", "cancel-request", false},
		{"due", "completed", "fal_actual", "payment_due", "", "", false},
		{"future", "completed", "fal_actual", "pending", "2026-12-06T13:00:00Z", "future-request", false},
		{"running", "running", "fal_actual", "pending", "", "running-request", false},
		{"legacy", "completed", "", "pending", "", "legacy-request", false},
		{"no-request", "failed", "fal_actual", "pending", "", "", false},
		{"settled", "completed", "fal_actual", "settled", "", "settled-request", false},
	}
	for _, f := range fixtures {
		record := task
		record.ID = f.id
		record.Status = f.status
		record.BillingMode = f.mode
		record.BillingStatus = f.billing
		record.BillingNextCheckAt = f.next
		record.UpstreamTaskID = f.upstream
		record.Hidden = f.hidden
		if err := testDB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	first, err := ListDueVideoBillingTasks(billingTestNow, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 {
		t.Fatalf("first page length=%d", len(first))
	}
	seen := map[string]bool{}
	for _, record := range first {
		seen[record.ID] = true
		if err := DeferVideoBillingCheck(record.ID, "等待官方账单", "2026-12-06T12:10:00Z", billingTestNow); err != nil {
			t.Fatal(err)
		}
	}
	second, err := ListDueVideoBillingTasks(billingTestNow, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 2 {
		t.Fatalf("second page=%+v", second)
	}
	for _, record := range second {
		if seen[record.ID] {
			t.Fatal("deferred old record blocked a new due task")
		}
		seen[record.ID] = true
	}
	for _, id := range []string{task.ID, "hidden", "cancelled", "due"} {
		if !seen[id] {
			t.Fatalf("missing due task %s", id)
		}
	}
	if _, err := SettleVideoBilling("legacy", 200000000, 100, billingTestNow); err == nil {
		t.Fatal("legacy task was repriced")
	}
	assertBillingBalance(t, testDB, 50)
}

func TestVideoBillingFrozenAfterSettlement(t *testing.T) {
	testDB := videoBillingTestDB(t)
	original := createBillingFixture(t, testDB, 50, 50)
	settled, err := SettleVideoBilling(original.ID, 200000000, 30, billingTestNow)
	if err != nil {
		t.Fatal(err)
	}
	// A poll carrying the old revision cannot undo settlement or issue a refund.
	stale := original
	stale.Status = "failed"
	stale.Revision++
	stale.RefundedAt = billingTestNow
	refund := &model.CreditLog{ID: "late-refund", UserID: original.UserID, Type: model.CreditLogTypeAIRefund, Amount: 50, CreatedAt: billingTestNow}
	if changed, err := CommitVideoTask(stale, original.Revision, refund); err != nil || changed {
		t.Fatalf("stale poll committed: %v %v", changed, err)
	}
	// Even a fresh terminal task passed to the legacy poll path must stay closed.
	fresh := settled
	fresh.Status = "failed"
	fresh.BillingStatus = "pending"
	fresh.Revision++
	if changed, err := CommitVideoTask(fresh, settled.Revision, refund); err != nil || changed {
		t.Fatalf("closed billing state reopened: %v %v", changed, err)
	}
	legacy := model.VideoTask{ID: original.ID, UserID: original.UserID, Status: "running", Credits: 0, UpdatedAt: billingTestNow}
	if saved, err := SaveVideoTask(legacy); err != nil || saved.BillingStatus != "settled" {
		t.Fatalf("legacy save overwrote settled billing: %+v %v", saved, err)
	}
	if err := UpdateVideoTask(legacy); err != nil {
		t.Fatal(err)
	}
	var stored model.VideoTask
	if err := testDB.First(&stored, "id = ?", original.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "completed" || stored.BillingStatus != "settled" || stored.Credits != 30 || stored.Revision != settled.Revision {
		t.Fatalf("settled bill mutated: %+v", stored)
	}
	assertBillingBalance(t, testDB, 70)
	var logs int64
	testDB.Model(&model.CreditLog{}).Count(&logs)
	if logs != 1 {
		t.Fatalf("duplicate post-settlement refund: %d", logs)
	}
}

func TestVideoBillingRecordsSurviveLegacyRefundAndRetention(t *testing.T) {
	testDB := videoBillingTestDB(t)
	original := createBillingFixture(t, testDB, 50, 50)
	if err := testDB.Model(&model.VideoTask{}).Where("id = ?", original.ID).Update("status", "running").Error; err != nil {
		t.Fatal(err)
	}
	legacy := model.VideoTask{ID: original.ID, UserID: original.UserID, Status: "failed", Credits: 50, UpdatedAt: billingTestNow}
	if err := SaveFailedTranslatedVideoTask(legacy, model.CreditLog{ID: "legacy-refund", UserID: original.UserID, Amount: 50, CreatedAt: billingTestNow}); err != nil {
		t.Fatal(err)
	}
	var stored model.VideoTask
	if err := testDB.First(&stored, "id = ?", original.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "running" || stored.BillingMode != "fal_actual" {
		t.Fatalf("legacy refund replaced billing task: %+v", stored)
	}
	assertBillingBalance(t, testDB, 50)
	if err := testDB.Model(&model.VideoTask{}).Where("id = ?", original.ID).Updates(map[string]any{"status": "completed", "completed_at": "2026-12-06T10:00:00Z"}).Error; err != nil {
		t.Fatal(err)
	}
	oldLegacy := original
	oldLegacy.ID = "old-legacy"
	oldLegacy.BillingMode = ""
	oldLegacy.BillingStatus = ""
	oldLegacy.CompletedAt = "2026-12-06T10:00:00Z"
	if err := testDB.Create(&oldLegacy).Error; err != nil {
		t.Fatal(err)
	}
	if err := DeleteFinishedVideoTasksBefore(billingTestNow); err != nil {
		t.Fatal(err)
	}
	var actualCount, legacyCount int64
	testDB.Model(&model.VideoTask{}).Where("id = ?", original.ID).Count(&actualCount)
	testDB.Model(&model.VideoTask{}).Where("id = ?", oldLegacy.ID).Count(&legacyCount)
	if actualCount != 1 || legacyCount != 0 {
		t.Fatalf("retention counts actual=%d legacy=%d", actualCount, legacyCount)
	}
}

func TestVideoBillingDebtBlocksPaidCallsAndCompletedStatusRemainsReadable(t *testing.T) {
	testDB := videoBillingTestDB(t)
	original := createBillingFixture(t, testDB, 5, 10)
	if _, err := SettleVideoBilling(original.ID, 200000000, 30, billingTestNow); err != nil {
		t.Fatal(err)
	}
	if _, consumed, err := ConsumeUserCredits(original.UserID, 1, billingTestNow, model.CreditLog{ID: "forbidden-charge"}, nil); err == nil || consumed {
		t.Fatal("paid request bypassed unpaid bill")
	}
	if err := ReserveVideoTask(model.VideoTask{ID: "forbidden-task", UserID: original.UserID, Credits: 1}, model.CreditLog{ID: "forbidden-reserve"}); err == nil {
		t.Fatal("video reserve bypassed unpaid bill")
	}
	assertBillingBalance(t, testDB, 5)
	if tasks, err := ListUserVideoTasks(original.UserID, "", 100); err != nil || len(tasks) != 1 || tasks[0].BillingStatus != "payment_due" {
		t.Fatalf("completed bill not readable: %+v %v", tasks, err)
	}
	if tasks, err := ListUserVideoTasks("other-user", "", 100); err != nil || len(tasks) != 0 {
		t.Fatal("billing task leaked across users")
	}
}
