package service

import (
	"context"
	"encoding/json"
	"testing"
)

func TestCanvasProjectOwnerComesFromSession(t *testing.T) {
	raw := json.RawMessage(`{"id":"board","userId":"other-account","createdAt":"2026-01-01","updatedAt":"2026-01-01"}`)
	project, err := canvasProjectFromRaw("signed-in-account", raw)
	if err != nil {
		t.Fatal(err)
	}
	if project.UserID != "signed-in-account" {
		t.Fatal("payload overrode authenticated owner")
	}
}

func TestCanvasProjectsRequireAuthentication(t *testing.T) {
	ctx := context.Background()
	if _, err := CurrentUserCanvasProjects(ctx); err == nil {
		t.Fatal("anonymous list allowed")
	}
	if _, err := SaveCurrentUserCanvasProject(ctx, json.RawMessage(`{}`)); err == nil {
		t.Fatal("anonymous save allowed")
	}
	if _, err := SyncCurrentUserCanvasProjects(ctx, nil); err == nil {
		t.Fatal("anonymous sync allowed")
	}
	if err := DeleteCurrentUserCanvasProjects(ctx, []string{"board"}); err == nil {
		t.Fatal("anonymous delete allowed")
	}
}
