package repository

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/libtnb/sqlite"
	"github.com/tigerowo/infinite-canvas/model"
	"gorm.io/gorm"
)

func TestCanvasProjectsAccountIsolation(t *testing.T) {
	originalDB, originalErr := db, dbErr
	testDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "canvas.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := testDB.DB()
	dbOnce.Do(func() {})
	db, dbErr = testDB, nil
	t.Cleanup(func() {
		db, dbErr = originalDB, originalErr
		if originalDB == nil {
			dbOnce = sync.Once{}
		}
		_ = sqlDB.Close()
	})
	if err := testDB.AutoMigrate(&model.CanvasProject{}); err != nil {
		t.Fatal(err)
	}
	save := func(user, id, data, timestamp string) {
		t.Helper()
		_, err := SaveUserCanvasProject(model.CanvasProject{UserID: user, ID: id, ProjectData: data, CreatedAt: timestamp, UpdatedAt: timestamp})
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(user string, expected map[string]string) {
		t.Helper()
		rows, err := ListUserCanvasProjects(user)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != len(expected) {
			t.Fatalf("%s got %d projects, want %d", user, len(rows), len(expected))
		}
		for _, row := range rows {
			if row.UserID != user || row.ProjectData != expected[row.ID] {
				t.Fatalf("cross-account project returned for %s", user)
			}
		}
	}
	save("A", "same-id", "A-private", "2026-01-01T00:00:00Z")
	check("B", map[string]string{})
	save("B", "same-id", "B-private", "2026-01-02T00:00:00Z")
	save("B", "same-id", "B-edited", "2026-01-03T00:00:00Z")
	check("A", map[string]string{"same-id": "A-private"})
	check("B", map[string]string{"same-id": "B-edited"})
	if err := SoftDeleteUserCanvasProjects("B", []string{"same-id"}, "2026-01-04T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	check("B", map[string]string{})
	check("A", map[string]string{"same-id": "A-private"})
	_, err = SaveUserCanvasProjects("B", []model.CanvasProject{{UserID: "A", ID: "sync-id", ProjectData: "B-sync", CreatedAt: "2026-01-05T00:00:00Z", UpdatedAt: "2026-01-05T00:00:00Z"}})
	if err != nil {
		t.Fatal(err)
	}
	check("A", map[string]string{"same-id": "A-private"})
	check("B", map[string]string{"sync-id": "B-sync"})
}
