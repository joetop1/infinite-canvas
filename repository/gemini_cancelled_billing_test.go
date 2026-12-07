package repository

import (
	"sync"
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
)

func cancelledGeminiBillingFixture(t *testing.T, db *gorm.DB) model.VideoTask {
	t.Helper()
	task := createBillingFixture(t, db, 50, 50)
	task.Model = "google/gemini-omni-flash/v1.2/edit"
	task.Status = "cancelled"
	task.Phase = "cancelled"
	task.Revision++
	task.RequestFingerprint = "original-request-fingerprint"
	task.UpstreamTaskID = ""
	task.UpstreamVideoID = ""
	if err := db.Save(&task).Error; err != nil {
		t.Fatal(err)
	}
	return task
}

func TestCancelledGeminiUnsentRefundIsAtomicAndExactlyOnce(t *testing.T) {
	db := videoBillingTestDB(t)
	task := cancelledGeminiBillingFixture(t, db)
	var group sync.WaitGroup
	results := make(chan bool, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			changed, err := RefundCancelledGeminiBeforeSubmit(task.UserID, task.ID, task.RequestFingerprint, billingTestNow)
			results <- changed
			errs <- err
		}()
	}
	group.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	changes := 0
	for changed := range results {
		if changed {
			changes++
		}
	}
	if changes != 1 {
		t.Fatalf("refund applied %d times", changes)
	}
	assertBillingBalance(t, db, 100)
	var saved model.VideoTask
	if err := db.First(&saved, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "cancelled" || saved.Phase != "cancelled" || saved.BillingStatus != "void" || saved.RefundedAt != billingTestNow || saved.Revision != task.Revision+1 || saved.Credits != 50 {
		t.Fatalf("unexpected cancelled task: %+v", saved)
	}
	var logs []model.CreditLog
	if err := db.Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Type != model.CreditLogTypeAIRefund || logs[0].Amount != 50 || logs[0].Balance != 100 || logs[0].RelatedID != task.ID || logs[0].Remark != "Gemini 提交前取消返还预扣" {
		t.Fatalf("wrong refund ledger: %+v", logs)
	}
	if changed, err := RefundCancelledGeminiBeforeSubmit(task.UserID, task.ID, task.RequestFingerprint, billingTestNow); err != nil || changed {
		t.Fatalf("duplicate refund: %v %v", changed, err)
	}
	assertBillingBalance(t, db, 100)
}

func TestCancelledGeminiRefundRejectsAcceptedOrUnmatchedTasks(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		change                      func(*model.VideoTask)
		wrongUser, wrongFingerprint bool
	}{
		{"accepted request ID", func(task *model.VideoTask) { task.UpstreamTaskID = "provider-accepted" }, false, false},
		{"accepted video ID", func(task *model.VideoTask) { task.UpstreamVideoID = "provider-video" }, false, false},
		{"still submitting", func(task *model.VideoTask) { task.Status = "queued" }, false, false},
		{"failed rather than cancelled", func(task *model.VideoTask) { task.Status = "failed" }, false, false},
		{"confirmed debt", func(task *model.VideoTask) { task.BillingStatus = "payment_due" }, false, false},
		{"settled", func(task *model.VideoTask) { task.BillingStatus = "settled" }, false, false},
		{"already refunded", func(task *model.VideoTask) { task.RefundedAt = "2026-12-06T11:01:00Z" }, false, false},
		{"legacy billing", func(task *model.VideoTask) { task.BillingMode = "" }, false, false},
		{"other endpoint", func(task *model.VideoTask) { task.Model = geminiCancelledTestOtherModel }, false, false},
		{"query variant", func(task *model.VideoTask) { task.Model += "?custom=1" }, false, false},
		{"different user", nil, true, false},
		{"different request", nil, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := videoBillingTestDB(t)
			task := cancelledGeminiBillingFixture(t, db)
			if tc.change != nil {
				tc.change(&task)
				if err := db.Save(&task).Error; err != nil {
					t.Fatal(err)
				}
			}
			userID, fingerprint := task.UserID, task.RequestFingerprint
			if tc.wrongUser {
				userID = "someone-else"
			}
			if tc.wrongFingerprint {
				fingerprint = "another-request"
			}
			changed, err := RefundCancelledGeminiBeforeSubmit(userID, task.ID, fingerprint, billingTestNow)
			if err != nil || changed {
				t.Fatalf("ineligible refund: %v %v", changed, err)
			}
			retained, retainErr := RetainCancelledGeminiSubmission(userID, task.ID, fingerprint, "provider-request", "provider-video", billingTestNow)
			if retainErr != nil || retained {
				t.Fatalf("ineligible accepted ID attached: %v %v", retained, retainErr)
			}
			assertBillingBalance(t, db, 50)
			var logs int64
			db.Model(&model.CreditLog{}).Count(&logs)
			if logs != 0 {
				t.Fatal("ineligible refund logged")
			}
			var saved model.VideoTask
			if err := db.First(&saved, "id = ?", task.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.BillingStatus != task.BillingStatus || saved.Revision != task.Revision {
				t.Fatal("ineligible billing state changed")
			}
		})
	}
}

const geminiCancelledTestOtherModel = "google/gemini-omni-flash/v1.2/image-to-video"

func TestCancelledGeminiRefundRollsBackWhenLedgerFails(t *testing.T) {
	db := videoBillingTestDB(t)
	task := cancelledGeminiBillingFixture(t, db)
	if err := db.Create(&model.CreditLog{ID: "gemini-cancelled-refund-" + task.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if changed, err := RefundCancelledGeminiBeforeSubmit(task.UserID, task.ID, task.RequestFingerprint, billingTestNow); err == nil || changed {
		t.Fatalf("expected rollback: %v %v", changed, err)
	}
	assertBillingBalance(t, db, 50)
	var saved model.VideoTask
	if err := db.First(&saved, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.BillingStatus != "pending" || saved.RefundedAt != "" || saved.Revision != task.Revision {
		t.Fatalf("partial refund escaped transaction: %+v", saved)
	}
}

func TestCancelledGeminiRefundNeedsPositiveReservation(t *testing.T) {
	for _, amount := range []float64{0, -1} {
		db := videoBillingTestDB(t)
		task := cancelledGeminiBillingFixture(t, db)
		if err := db.Model(&model.VideoTask{}).Where("id = ?", task.ID).Update("credits", amount).Error; err != nil {
			t.Fatal(err)
		}
		if changed, err := RefundCancelledGeminiBeforeSubmit(task.UserID, task.ID, task.RequestFingerprint, billingTestNow); err == nil || changed {
			t.Fatalf("invalid refund amount=%v: %v %v", amount, changed, err)
		}
		assertBillingBalance(t, db, 50)
	}
}

func TestCancelledGeminiAcceptedSubmissionRetainsIDAndSettlesWithoutFullRefund(t *testing.T) {
	db := videoBillingTestDB(t)
	task := cancelledGeminiBillingFixture(t, db)
	retained, err := RetainCancelledGeminiSubmission(task.UserID, task.ID, task.RequestFingerprint, "provider-accepted", "provider-video", billingTestNow)
	if err != nil || !retained {
		t.Fatalf("accepted ID not retained: %v %v", retained, err)
	}
	assertBillingBalance(t, db, 50)
	var saved model.VideoTask
	if err := db.First(&saved, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "cancelled" || saved.BillingStatus != "pending" || saved.RefundedAt != "" || saved.UpstreamTaskID != "provider-accepted" || saved.UpstreamVideoID != "provider-video" || saved.Revision != task.Revision+1 {
		t.Fatalf("accepted cancellation changed incorrectly: %+v", saved)
	}
	if changed, err := RefundCancelledGeminiBeforeSubmit(task.UserID, task.ID, task.RequestFingerprint, billingTestNow); err != nil || changed {
		t.Fatalf("accepted request reserve refunded: %v %v", changed, err)
	}
	if changed, err := RetainCancelledGeminiSubmission(task.UserID, task.ID, task.RequestFingerprint, "different-request", "different-video", billingTestNow); err != nil || changed {
		t.Fatalf("accepted ID overwritten: %v %v", changed, err)
	}
	due, err := ListDueVideoBillingTasks(billingTestNow, 10)
	if err != nil || len(due) != 1 || due[0].ID != task.ID || due[0].UpstreamTaskID != "provider-accepted" {
		t.Fatalf("cancelled accepted request absent from billing worker: %+v %v", due, err)
	}
	settled, err := SettleVideoBilling(task.ID, 533333333, 80, billingTestNow)
	if err != nil {
		t.Fatal(err)
	}
	if settled.Status != "cancelled" || settled.BillingStatus != "settled" || settled.Credits != 80 || settled.UpstreamTaskID != "provider-accepted" {
		t.Fatalf("cancelled paid task did not settle: %+v", settled)
	}
	assertBillingBalance(t, db, 20)
	var logs []model.CreditLog
	if err := db.Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Type != model.CreditLogTypeAIConsume || logs[0].Amount != -30 {
		t.Fatalf("accepted request got a full refund: %+v", logs)
	}
	if changed, err := RetainCancelledGeminiSubmission(task.UserID, task.ID, task.RequestFingerprint, "provider-accepted", "provider-video", billingTestNow); err != nil || changed {
		t.Fatalf("settled record reopened: %v %v", changed, err)
	}
}

func TestCancelledGeminiRetainNeedsAuthoritativeRequestID(t *testing.T) {
	db := videoBillingTestDB(t)
	task := cancelledGeminiBillingFixture(t, db)
	if retained, err := RetainCancelledGeminiSubmission(task.UserID, task.ID, task.RequestFingerprint, "", "video-only", billingTestNow); err == nil || retained {
		t.Fatalf("video-only result accepted: %v %v", retained, err)
	}
	assertBillingBalance(t, db, 50)
	var due []model.VideoTask
	due, err := ListDueVideoBillingTasks(billingTestNow, 10)
	if err != nil || len(due) != 0 {
		t.Fatalf("unknown submission became billable: %+v %v", due, err)
	}
}

func TestCancelledExplicitFalSubmissionRemainsSettleable(t *testing.T) {
	db := videoBillingTestDB(t)
	task := cancelledGeminiBillingFixture(t, db)
	task.Model = "fal-ai/new-video-model"
	task.BillingChannelFingerprint = "verified-channel"
	if err := db.Save(&task).Error; err != nil {
		t.Fatal(err)
	}
	if retained, err := RetainCancelledFalSubmission(task.UserID, task.ID, task.RequestFingerprint, "other-model", "provider-request", "", billingTestNow); err != nil || retained {
		t.Fatalf("mismatched model retained: %v %v", retained, err)
	}
	if retained, err := RetainCancelledFalSubmission(task.UserID, task.ID, task.RequestFingerprint, task.Model, "provider-request", "", billingTestNow); err != nil || !retained {
		t.Fatalf("accepted request not retained: %v %v", retained, err)
	}
	if refunded, err := RefundCancelledFalBeforeSubmit(task.UserID, task.ID, task.RequestFingerprint, task.Model, billingTestNow); err != nil || refunded {
		t.Fatalf("accepted request was refunded: %v %v", refunded, err)
	}
	if err := db.First(&task, "id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if task.BillingStatus != "pending" || task.UpstreamTaskID != "provider-request" || task.Status != "cancelled" {
		t.Fatalf("accepted request cannot be reconciled: %+v", task)
	}
	settled, err := SettleVideoBilling(task.ID, 400000000, 60, billingTestNow)
	if err != nil || settled.Status != "cancelled" || settled.BillingStatus != "settled" || settled.Credits != 60 {
		t.Fatalf("accepted cancelled task did not settle: %+v %v", settled, err)
	}
	assertBillingBalance(t, db, 40)
}
