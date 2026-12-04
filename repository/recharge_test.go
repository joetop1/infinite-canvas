package repository

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/libtnb/sqlite"
	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
)

func TestRechargeAtomicCredit(t *testing.T) {
	originalDB, originalErr := db, dbErr
	testDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "recharge.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_txlock=immediate"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := testDB.DB()
	sqlDB.SetMaxOpenConns(1)
	db, dbErr = testDB, nil
	// DB() initializes once; force it before swapping in the isolated database.
	// Mark the singleton initialized without touching the user's configured database.
	dbOnce.Do(func() {})
	t.Cleanup(func() {
		db, dbErr = originalDB, originalErr
		if originalDB == nil {
			dbOnce = sync.Once{}
		}
		_ = sqlDB.Close()
	})
	if err := testDB.AutoMigrate(&model.User{}, &model.RechargeReceipt{}, &model.CreditLog{}); err != nil {
		t.Fatal(err)
	}
	if err := testDB.Create(&model.User{ID: "buyer", Username: "buyer", Credits: 7.5, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	credit := func(r model.RechargeReceipt) (bool, error) {
		return CreditRecharge(r, model.CreditLog{ID: "recharge-" + r.ID, UserID: r.UserID, Type: model.CreditLogTypeRecharge, Amount: float64(r.Credits), RelatedID: r.ID, CreatedAt: r.CreatedAt})
	}
	receipt := model.RechargeReceipt{ID: "payment-once", UserID: "buyer", Credits: 100, PackageName: "pack", CreatedAt: "2026-12-04T00:00:00Z"}
	var wg sync.WaitGroup
	results := make(chan bool, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); credited, err := credit(receipt); results <- credited; errs <- err }()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for credited := range results {
		if credited {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("credited %d times", count)
	}
	var user model.User
	testDB.First(&user, "id = ?", "buyer")
	if user.Credits != 107.5 {
		t.Fatalf("balance = %v", user.Credits)
	}
	var logs int64
	testDB.Model(&model.CreditLog{}).Count(&logs)
	if logs != 1 {
		t.Fatalf("logs=%d", logs)
	}
	wrong := receipt
	wrong.UserID = "other"
	if _, err := credit(wrong); err == nil {
		t.Fatal("duplicate payment reassigned to another user")
	}
	// Receipt insertion must roll back if its ledger row cannot be inserted.
	testDB.Create(&model.CreditLog{ID: "recharge-rollback"})
	broken := receipt
	broken.ID = "rollback"
	if _, err := credit(broken); err == nil {
		t.Fatal("expected ledger conflict")
	}
	testDB.First(&user, "id = ?", "buyer")
	if user.Credits != 107.5 {
		t.Fatal("balance changed after rollback")
	}
	var receipts int64
	testDB.Model(&model.RechargeReceipt{}).Where("id = ?", "rollback").Count(&receipts)
	if receipts != 0 {
		t.Fatal("receipt escaped rollback")
	}
	testDB.Model(&model.User{}).Where("id = ?", "buyer").Update("status", model.UserStatusBan)
	banned := receipt
	banned.ID = "banned"
	if _, err := credit(banned); err == nil {
		t.Fatal("credited banned account")
	}
}
