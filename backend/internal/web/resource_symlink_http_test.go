package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func TestResourcePostHandler_RejectsEscapingParentSymlinkMkdir(t *testing.T) {
	downloadsPath := setupPutHTTPTest(t)
	outside := filepath.Join(filepath.Dir(downloadsPath), "outside-mkdir")
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(downloadsPath, "evil")); err != nil {
		t.Fatal(err)
	}

	adminUser, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/resources?source=Downloads&path=/evil/newdir&isDir=true", nil)
	rec := httptest.NewRecorder()

	status, handlerErr := ResourcePostHandler(rec, req, &requestContext{User: &adminUser})
	if status != http.StatusForbidden {
		t.Fatalf("status=%d err=%v", status, handlerErr)
	}
	if handlerErr == nil {
		t.Fatal("expected mkdir to be forbidden")
	}
	if _, err := os.Stat(filepath.Join(outside, "newdir")); !os.IsNotExist(err) {
		t.Fatal("mkdir escaped outside the source via symlink parent")
	}
}

func TestResourceDeleteHandler_RejectsEscapingIntermediate(t *testing.T) {
	downloadsPath := setupPutHTTPTest(t)
	if preview.GetService() == nil {
		if err := preview.StartPreviewGenerator(1, t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	outsideDir := filepath.Join(filepath.Dir(downloadsPath), "outside-delete")
	if err := os.MkdirAll(outsideDir, 0755); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(outsideDir, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(downloadsPath, "evil")); err != nil {
		t.Fatal(err)
	}

	adminUser, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/resources?source=Downloads&path=/evil/victim.txt", nil)
	rec := httptest.NewRecorder()

	status, handlerErr := resourceDeleteHandler(rec, req, &requestContext{User: &adminUser})
	if status != http.StatusForbidden {
		t.Fatalf("status=%d err=%v", status, handlerErr)
	}
	if handlerErr == nil {
		t.Fatal("expected delete to be forbidden")
	}
	got, err := os.ReadFile(victim)
	if err != nil || string(got) != "keep" {
		t.Fatalf("delete escaped: err=%v content=%q", err, got)
	}
}

func TestResourcePatchHandler_CopyDirectoryDoesNotFollowDestinationSubdirSymlink(t *testing.T) {
	downloadsPath := setupPutHTTPTest(t)
	if idx := indexing.GetIndex("Downloads"); idx != nil {
		idx.Config.ResolvedRules.IndexingDisabled = true
	}

	outside := filepath.Join(filepath.Dir(downloadsPath), "outside-copy-target")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}

	srcNested := filepath.Join(downloadsPath, "src", "nested")
	if err := os.MkdirAll(srcNested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcNested, "a.txt"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	destSrc := filepath.Join(downloadsPath, "dest", "src")
	if err := os.MkdirAll(destSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(destSrc, "nested")); err != nil {
		t.Fatal(err)
	}

	adminUser, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"action":"copy","items":[{"fromSource":"Downloads","fromPath":"/src","toSource":"Downloads","toPath":"/dest/src"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
	rec := httptest.NewRecorder()

	status, handlerErr := ResourcePatchHandler(rec, req, &requestContext{User: &adminUser})
	if handlerErr != nil || status != http.StatusOK {
		t.Fatalf("status=%d err=%v body=%s", status, handlerErr, rec.Body.String())
	}

	var resp MoveCopyResponse
	if unmarshalErr := json.Unmarshal(rec.Body.Bytes(), &resp); unmarshalErr != nil {
		t.Fatalf("unmarshal response: %v", unmarshalErr)
	}
	if len(resp.Succeeded) != 1 || len(resp.Failed) != 0 {
		t.Fatalf("unexpected response: succeeded=%+v failed=%+v", resp.Succeeded, resp.Failed)
	}

	if _, lstatErr := os.Lstat(filepath.Join(outside, "a.txt")); !os.IsNotExist(lstatErr) {
		t.Fatalf("PATCH copy followed destination subdirectory symlink into outside directory: err=%v", lstatErr)
	}

	destNested := filepath.Join(destSrc, "nested")
	info, err := os.Lstat(destNested)
	if err != nil {
		t.Fatalf("Lstat(dest/src/nested): %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Fatalf("dest/src/nested should be a real directory, mode=%v", info.Mode())
	}
	got, err := os.ReadFile(filepath.Join(destNested, "a.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("dest/src/nested/a.txt = %q, err=%v", got, err)
	}
}

func TestResourcePatchHandler_CopyReadOnly0555SourceDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix 0555 directory permissions are not enforced on Windows")
	}

	downloadsPath := setupPutHTTPTest(t)
	if idx := indexing.GetIndex("Downloads"); idx != nil {
		idx.Config.ResolvedRules.IndexingDisabled = true
	}

	srcDir := filepath.Join(downloadsPath, "ro-src")
	srcNested := filepath.Join(srcDir, "nested")
	dstDir := filepath.Join(downloadsPath, "ro-dst")
	dstNested := filepath.Join(dstDir, "nested")

	t.Cleanup(func() {
		for _, p := range []string{srcDir, srcNested, dstDir, dstNested} {
			_ = os.Chmod(p, 0o755)
		}
	})

	if err := os.MkdirAll(srcNested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcNested, "a.txt"), []byte("readonly-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(srcNested, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(srcDir, 0o555); err != nil {
		t.Fatal(err)
	}

	adminUser, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	body := `{"action":"copy","items":[{"fromSource":"Downloads","fromPath":"/ro-src","toSource":"Downloads","toPath":"/ro-dst"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
	rec := httptest.NewRecorder()

	status, handlerErr := ResourcePatchHandler(rec, req, &requestContext{User: &adminUser})
	if handlerErr != nil || status != http.StatusOK {
		t.Fatalf("status=%d err=%v body=%s", status, handlerErr, rec.Body.String())
	}

	got, err := os.ReadFile(filepath.Join(dstNested, "a.txt"))
	if err != nil || string(got) != "readonly-payload" {
		t.Fatalf("ro-dst/nested/a.txt = %q, err=%v", got, err)
	}
	info, err := os.Lstat(dstDir)
	if err != nil {
		t.Fatalf("Lstat(ro-dst): %v", err)
	}
	if info.Mode().Perm() != 0o555 {
		t.Fatalf("ro-dst perm = %#o, want 0555", info.Mode().Perm())
	}
	nestedInfo, err := os.Lstat(dstNested)
	if err != nil {
		t.Fatalf("Lstat(ro-dst/nested): %v", err)
	}
	if nestedInfo.Mode().Perm() != 0o555 {
		t.Fatalf("ro-dst/nested perm = %#o, want 0555", nestedInfo.Mode().Perm())
	}
}
