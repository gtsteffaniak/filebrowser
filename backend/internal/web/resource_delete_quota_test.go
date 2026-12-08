package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// Use a database-backed index because deletion refreshes and removes metadata.
func setupDeleteQuotaTest(t *testing.T) string {
	t.Helper()
	return setupDeleteQuotaTestAt(t, filepath.Join(t.TempDir(), "downloads"))
}

func setupDeleteQuotaTestAt(t *testing.T, sourcePath string) string {
	t.Helper()
	sourcePath = setupPutQuotaTestAt(t, sourcePath)
	settings.Config.Http.BaseURL = "/"
	fileutils.SetFsPermissions(0644, 0755)
	oldDB := indexing.GetIndexDB()
	settings.Config.Server.CacheDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(settings.Config.Server.CacheDir, "sql"), 0755); err != nil {
		t.Fatal(err)
	}
	db, _, err := dbsql.NewIndexDB("delete_quota", "OFF", 1000, 32, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		indexing.SetIndexDBForTesting(oldDB)
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	indexing.SetIndexDBForTesting(db)
	source := settings.Config.Server.NameToSource["Downloads"]
	source.Config.UseLogicalSize = true
	source.Config.ResolvedRules.IndexingDisabled = true
	indexing.Initialize(source, true, false)
	indexing.GetIndex("Downloads").Config.ResolvedRules.IndexingDisabled = false
	return sourcePath
}

// seedNestedQuotaFixture writes files under scope, indexes them, and creates accounted
// quotas on public/nested (5 bytes used) and sibling (7 bytes used).
func seedNestedQuotaFixture(t *testing.T, sourcePath, scope string, user *users.User) (nested, sibling *quota.FolderQuota) {
	t.Helper()
	for path, content := range map[string]string{"public/direct": "123", "public/nested/file": "12345", "sibling/file": "1234567"} {
		full := filepath.Join(sourcePath, scope, path)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := indexing.GetIndex("Downloads").RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	nested, err := state.CreateFolderQuota(sourcePath, utils.JoinPathAsUnix(scope, "/public/nested"), user.ID, 100, "accounted")
	if err != nil {
		t.Fatal(err)
	}
	sibling, err = state.CreateFolderQuota(sourcePath, utils.JoinPathAsUnix(scope, "/sibling"), user.ID, 100, "accounted")
	if err != nil {
		t.Fatal(err)
	}
	for path, size := range map[string]int64{"/public/nested/file": 5, "/sibling/file": 7} {
		if err = state.ApplyAccountedUsageDelta(user, "Downloads", sourcePath, utils.JoinPathAsUnix(scope, path), "", size); err != nil {
			t.Fatal(err)
		}
	}
	return nested, sibling
}

// The API path is relative to the user's scope while quota paths and the index are
// source-relative, so the scoped case checks that the delete joins the scope.
func TestResourceDeleteNestedQuota(t *testing.T) {
	for _, scope := range []string{"/", "/scoped"} {
		t.Run(scope, func(t *testing.T) {
			sourcePath := setupDeleteQuotaTest(t)
			if preview.GetService() == nil {
				if err := preview.StartPreviewGenerator(1, t.TempDir()); err != nil {
					t.Fatal(err)
				}
			}
			user, err := state.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			user.BackendScopes[0].Scope = scope
			nested, sibling := seedNestedQuotaFixture(t, sourcePath, scope, &user)
			req := httptest.NewRequest(http.MethodDelete, "/api/resources?source=Downloads&path=/public", nil)
			status, err := resourceDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &user})
			if err != nil || status != http.StatusOK {
				t.Fatalf("delete: status=%d err=%v", status, err)
			}
			if _, err := os.Stat(filepath.Join(sourcePath, scope, "public")); !os.IsNotExist(err) {
				t.Fatalf("ancestor still exists: %v", err)
			}
			if used, _ := state.GetQuotaCounterSnapshot(nested.ID); used != 0 {
				t.Fatalf("nested usage=%d, want 0", used)
			}
			if used, _ := state.GetQuotaCounterSnapshot(sibling.ID); used != 7 {
				t.Fatalf("sibling usage=%d, want 7", used)
			}
		})
	}
}

func TestResourceBulkDeleteNestedQuota(t *testing.T) {
	for _, scope := range []string{"/", "/scoped"} {
		t.Run(scope, func(t *testing.T) {
			sourcePath := setupDeleteQuotaTest(t)
			if preview.GetService() == nil {
				if err := preview.StartPreviewGenerator(1, t.TempDir()); err != nil {
					t.Fatal(err)
				}
			}
			user, err := state.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			user.BackendScopes[0].Scope = scope
			nested, sibling := seedNestedQuotaFixture(t, sourcePath, scope, &user)
			body, err := json.Marshal([]BulkDeleteItem{{Source: "Downloads", Path: "/public"}})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodDelete, "/api/resources/bulk", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			status, err := ResourceBulkDeleteHandler(rec, req, &requestContext{User: &user})
			if err != nil || status != http.StatusOK {
				t.Fatalf("bulk delete: status=%d err=%v body=%s", status, err, rec.Body.String())
			}
			if _, err := os.Stat(filepath.Join(sourcePath, scope, "public")); !os.IsNotExist(err) {
				t.Fatalf("ancestor still exists: %v", err)
			}
			if used, _ := state.GetQuotaCounterSnapshot(nested.ID); used != 0 {
				t.Fatalf("nested usage=%d, want 0", used)
			}
			if used, _ := state.GetQuotaCounterSnapshot(sibling.ID); used != 7 {
				t.Fatalf("sibling usage=%d, want 7", used)
			}
		})
	}
}

func TestCommitCopyMove_DebitsSourceFolderOnMoveOut(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"box", "outside"} {
		if mkErr := os.MkdirAll(filepath.Join(sourcePath, dir), 0755); mkErr != nil {
			t.Fatal(mkErr)
		}
	}
	const fileSize = 10 * 1024
	payload := bytes.Repeat([]byte("m"), fileSize)
	realSrc := filepath.Join(sourcePath, "outside", "file.bin")
	realBox := filepath.Join(sourcePath, "box", "file.bin")
	realOutside := filepath.Join(sourcePath, "outside", "file.bin")
	if writeErr := os.WriteFile(realSrc, payload, 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	boxQuota, err := state.CreateFolderQuota(sourcePath, "/box", user.ID, 50*1024, quota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	reserveAndCommit := func(fromIdx, toIdx, realFrom, realTo string) {
		t.Helper()
		quotaCtx := copyMoveQuotaContext(
			&Context{User: &user},
			"move",
			"Downloads",
			"Downloads",
			sourcePath,
			sourcePath,
			fromIdx,
			toIdx,
			realFrom,
			realTo,
			false,
			false,
			0,
			newQuotaSessionID(),
		)
		if qErr := checkCopyMoveQuota(&quotaCtx); qErr != nil {
			t.Fatalf("reserve %s -> %s: %v", fromIdx, toIdx, qErr)
		}
		if err := files.MoveResource(false, "Downloads", "Downloads", realFrom, realTo); err != nil {
			t.Fatal(err)
		}
		if err := commitCopyMoveQuota(&quotaCtx); err != nil {
			t.Fatal(err)
		}
	}
	reserveAndCommit("/outside/file.bin", "/box/file.bin", realSrc, realBox)
	if used, _ := state.GetQuotaCounterSnapshot(boxQuota.ID); used != fileSize {
		t.Fatalf("after move in: used=%d want %d", used, fileSize)
	}
	reserveAndCommit("/box/file.bin", "/outside/file.bin", realBox, realOutside)
	if used, _ := state.GetQuotaCounterSnapshot(boxQuota.ID); used != 0 {
		t.Fatalf("after move out: used=%d want 0", used)
	}
}

func TestResourceBulkDeletePartialFailureKeepsQuota(t *testing.T) {
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	nested, sibling := seedNestedQuotaFixture(t, sourcePath, "/", &user)
	body, err := json.Marshal([]BulkDeleteItem{
		{Source: "Downloads", Path: "/no-such-path"},
		{Source: "Downloads", Path: "/public"},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/resources/bulk", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	status, err := ResourceBulkDeleteHandler(rec, req, &requestContext{User: &user})
	if err != nil || status != http.StatusMultiStatus {
		t.Fatalf("bulk delete: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(nested.ID); used != 0 {
		t.Fatalf("nested usage=%d, want 0 after successful item", used)
	}
	if used, _ := state.GetQuotaCounterSnapshot(sibling.ID); used != 7 {
		t.Fatalf("sibling usage=%d, want 7", used)
	}
}
