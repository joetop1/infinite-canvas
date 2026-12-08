package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tigerowo/infinite-canvas/config"
	"github.com/tigerowo/infinite-canvas/model"
	"github.com/tigerowo/infinite-canvas/repository"
)

func TestRedlineAssetsAreScopedToCasdoorOwner(t *testing.T) {
	const isolated = "TEST_REDLINE_CANVAS_ASSETS"
	if os.Getenv(isolated) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRedlineAssetsAreScopedToCasdoorOwner$")
		cmd.Env = append(os.Environ(), isolated+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated asset test: %v\n%s", err, out)
		}
		return
	}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	token := strings.Repeat("c", 64)
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: ":memory:", RedlineAssetToken: token}
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	defer sql.Close()
	for _, subject := range []string{a, b} {
		if err := db.Create(&model.User{ID: "casdoor-" + subject, CasdoorID: subject, Username: subject[:8], Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	const photo = "11111111-1111-4111-8111-111111111111"
	const video = "22222222-2222-4222-8222-222222222222"
	const other = "33333333-3333-4333-8333-333333333333"
	for _, asset := range []model.StorageObject{
		{ID: photo, CreatedBy: "casdoor-" + a, Bytes: 11, MimeType: "image/png", ObjectKey: "private-a"},
		{ID: video, CreatedBy: "casdoor-" + a, Bytes: 11, MimeType: "video/mp4", ObjectKey: "private-video"},
		{ID: other, CreatedBy: "casdoor-" + b, Bytes: 11, MimeType: "image/png", ObjectKey: "private-b"},
	} {
		if err := db.Create(&asset).Error; err != nil {
			t.Fatal(err)
		}
	}
	request := func(subject, secret string, fn http.HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/internal/redline/assets", nil)
		r.Header.Set("X-Redline-Identity", subject)
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		fn(w, r)
		return w
	}
	if got := request(a, "wrong", RedlineAssets).Code; got != http.StatusUnauthorized {
		t.Fatalf("untrusted service: %d", got)
	}
	if got := request(strings.Repeat("d", 64), token, RedlineAssets).Code; got != http.StatusNotFound {
		t.Fatalf("unknown account: %d", got)
	}
	mine := request(a, token, RedlineAssets)
	var result struct {
		Data struct{ Items []map[string]any }
	}
	if mine.Code != http.StatusOK || json.Unmarshal(mine.Body.Bytes(), &result) != nil ||
		len(result.Data.Items) != 2 || strings.Contains(mine.Body.String(), other) ||
		strings.Contains(mine.Body.String(), "private-") {
		t.Fatalf("unexpected asset listing: %d %s", mine.Code, mine.Body)
	}
	foreign := request(a, token, func(w http.ResponseWriter, r *http.Request) {
		RedlineAssetContent(w, r, other)
	})
	if foreign.Code != http.StatusNotFound {
		t.Fatalf("foreign media: %d", foreign.Code)
	}
	own := request(b, token, func(w http.ResponseWriter, r *http.Request) {
		RedlineAsset(w, r, other)
	})
	if own.Code != http.StatusOK || !strings.Contains(own.Body.String(), other) {
		t.Fatalf("own media metadata: %d %s", own.Code, own.Body)
	}
}
