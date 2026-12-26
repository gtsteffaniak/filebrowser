package web

import (
	"bytes"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
)

func seedDeleteRefreshFixture(t *testing.T, sourcePath string, userID uint64) string {
	t.Helper()
	for path, content := range map[string]string{"dir/a.txt": "0123456789", "dir/b.txt": "0123456789", "other.txt": "0123456789"} {
		full := filepath.Join(sourcePath, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := indexing.GetIndex("Downloads").RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	q, err := state.CreateFolderQuota(sourcePath, "/", userID, 1000, "accounted")
	if err != nil {
		t.Fatal(err)
	}
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	for path, size := range map[string]int64{"/dir": 20, "/other.txt": 10} {
		if err := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, path, "", size); err != nil {
			t.Fatal(err)
		}
	}
	if used, _ := state.GetQuotaCounterSnapshot(q.ID); used != 30 {
		t.Fatalf("initial usage=%d, want 30", used)
	}
	return q.ID
}

func injectParentRefreshFailure() {
	indexing.SetTestBulkInsertHook(func(_ string, items []*iteminfo.FileInfo) error {
		for _, item := range items {
			if item.Path == "/dir/" {
				return stderrors.New("injected parent metadata failure")
			}
		}
		return nil
	})
}

func TestResourceDeleteChildThenParentKeepsQuotaConsistentAfterRefreshFailure(t *testing.T) {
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
	quotaID := seedDeleteRefreshFixture(t, sourcePath, user.ID)
	t.Cleanup(func() { indexing.SetTestBulkInsertHook(nil) })
	injectParentRefreshFailure()

	req := httptest.NewRequest(http.MethodDelete, "/api/resources?source=Downloads&path=/dir/a.txt", nil)
	status, err := resourceDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &user})
	if err != nil || status != http.StatusOK {
		t.Fatalf("delete child: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(quotaID); used != 20 {
		t.Fatalf("usage after child delete=%d, want 20", used)
	}
	if size, ok := indexing.GetIndex("Downloads").GetFolderSizeForIndexPath("/dir"); !ok || size != 10 {
		t.Fatalf("cached /dir size=%d ok=%v, want 10", size, ok)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/resources?source=Downloads&path=/dir", nil)
	status, err = resourceDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &user})
	if err != nil || status != http.StatusOK {
		t.Fatalf("delete parent: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(quotaID); used != 10 {
		t.Fatalf("usage after parent delete=%d, want 10", used)
	}
}

func TestResourceBulkDeleteChildThenParentKeepsQuotaConsistentAfterRefreshFailure(t *testing.T) {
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
	quotaID := seedDeleteRefreshFixture(t, sourcePath, user.ID)
	t.Cleanup(func() { indexing.SetTestBulkInsertHook(nil) })
	injectParentRefreshFailure()

	body, err := json.Marshal([]BulkDeleteItem{{Source: "Downloads", Path: "/dir/a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/resources/bulk", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	status, err := ResourceBulkDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &user})
	if err != nil || status != http.StatusOK {
		t.Fatalf("bulk delete child: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(quotaID); used != 20 {
		t.Fatalf("usage after bulk child delete=%d, want 20", used)
	}
	if size, ok := indexing.GetIndex("Downloads").GetFolderSizeForIndexPath("/dir"); !ok || size != 10 {
		t.Fatalf("cached /dir size=%d ok=%v, want 10", size, ok)
	}

	body, err = json.Marshal([]BulkDeleteItem{{Source: "Downloads", Path: "/dir"}})
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodDelete, "/api/resources/bulk", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	status, err = ResourceBulkDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &user})
	if err != nil || status != http.StatusOK {
		t.Fatalf("bulk delete parent: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(quotaID); used != 10 {
		t.Fatalf("usage after bulk parent delete=%d, want 10", used)
	}
}

func TestPublicDeleteChildThenParentKeepsQuotaConsistentAfterRefreshFailure(t *testing.T) {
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
	quotaID := seedDeleteRefreshFixture(t, sourcePath, user.ID)
	t.Cleanup(func() { indexing.SetTestBulkInsertHook(nil) })
	injectParentRefreshFailure()

	link := share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{ShareType: "normal"},
			ShareLimits:       share.ShareLimits{SourceName: "Downloads"},
		},
		ShareColumns: share.ShareColumns{Hash: "delete-refresh-public", Path: "/"},
		SourcePath:   "Downloads",
		UserID:       user.ID,
		Version:      1,
	}
	link.AllowDelete = true
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/public/api/resources?hash="+link.Hash, nil)
	d := &Context{User: &user, ShareUser: &user, Share: link, IndexPath: "/dir/a.txt"}
	status, err := publicDeleteHandler(rec, req, d)
	if err != nil || status != http.StatusOK {
		t.Fatalf("public delete child: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(quotaID); used != 20 {
		t.Fatalf("usage after public child delete=%d, want 20", used)
	}
	if size, ok := indexing.GetIndex("Downloads").GetFolderSizeForIndexPath("/dir"); !ok || size != 10 {
		t.Fatalf("cached /dir size=%d ok=%v, want 10", size, ok)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/public/api/resources?hash="+link.Hash, nil)
	d = &Context{User: &user, ShareUser: &user, Share: link, IndexPath: "/dir"}
	status, err = publicDeleteHandler(rec, req, d)
	if err != nil || status != http.StatusOK {
		t.Fatalf("public delete parent: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(quotaID); used != 10 {
		t.Fatalf("usage after public parent delete=%d, want 10", used)
	}
}

func TestResourceDeleteEmptyFolderBoundaryWithIgnoreAllZeroSizeFolders(t *testing.T) {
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
	idx := indexing.GetIndex("Downloads")
	idx.Config.ResolvedRules.IgnoreAllZeroSizeFolders = true
	for path, content := range map[string]string{"dir/only.txt": "0123456789", "other.txt": "0123456789"} {
		full := filepath.Join(sourcePath, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := idx.RefreshDirectory("/", true); err != nil {
		t.Fatal(err)
	}
	q, err := state.CreateFolderQuota(sourcePath, "/", user.ID, 1000, "accounted")
	if err != nil {
		t.Fatal(err)
	}
	for path, size := range map[string]int64{"/dir": 10, "/other.txt": 10} {
		if err := state.ApplyAccountedUsageDelta(&user, "Downloads", sourcePath, path, "", size); err != nil {
			t.Fatal(err)
		}
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/resources?source=Downloads&path=/dir/only.txt", nil)
	status, err := resourceDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &user})
	if err != nil || status != http.StatusOK {
		t.Fatalf("delete child: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(q.ID); used != 10 {
		t.Fatalf("usage after child delete=%d, want 10", used)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/dir"); !ok || size != 0 {
		t.Fatalf("cached /dir size=%d ok=%v, want 0", size, ok)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/resources?source=Downloads&path=/dir", nil)
	status, err = resourceDeleteHandler(httptest.NewRecorder(), req, &requestContext{User: &user})
	if err != nil || status != http.StatusOK {
		t.Fatalf("delete parent: status=%d err=%v", status, err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(q.ID); used != 10 {
		t.Fatalf("usage after parent delete=%d, want 10", used)
	}
}
