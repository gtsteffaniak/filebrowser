//go:build !windows

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func hardlinkPatchRequest(sourceName, from, to string) *http.Request {
	body := `{"action":"hardlink","items":[{"fromSource":"` + sourceName +
		`","fromPath":"` + from + `","toSource":"` + sourceName + `","toPath":"` + to + `"}]}`
	return httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
}

func TestResourcePatchHandler_Hardlink_CreatesLink(t *testing.T) {
	_, sourceRoot, sourceName, username := setupExtractAccessPolicyTest(t)
	// The harness has no index database; skip the post-link index refresh.
	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		t.Fatal("expected test index")
	}
	idx.Config.ResolvedRules.IndexingDisabled = true
	src := filepath.Join(sourceRoot, "src.txt")
	if err := os.WriteFile(src, []byte("src"), 0o644); err != nil {
		t.Fatal(err)
	}

	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	status, handlerErr := ResourcePatchHandler(rec, hardlinkPatchRequest(sourceName, "/src.txt", "/dest/src.txt"), &Context{User: &user})
	if handlerErr != nil {
		t.Fatalf("err=%v", handlerErr)
	}
	if status != http.StatusOK {
		t.Fatalf("status=%d body=%s", status, rec.Body.String())
	}
	var resp MoveCopyResponse
	if err = json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Succeeded) != 1 || len(resp.Failed) != 0 {
		t.Fatalf("succeeded=%+v failed=%+v", resp.Succeeded, resp.Failed)
	}

	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	dstInfo, err := os.Stat(filepath.Join(sourceRoot, "dest", "src.txt"))
	if err != nil {
		t.Fatalf("hard link not created: %v", err)
	}
	if !os.SameFile(srcInfo, dstInfo) {
		t.Fatal("destination is not a hard link to the source")
	}
}

func TestResourcePatchHandler_Hardlink_RefusedInShares(t *testing.T) {
	_, sourceRoot, sourceName, username := setupExtractAccessPolicyTest(t)
	if err := os.WriteFile(filepath.Join(sourceRoot, "src.txt"), []byte("src"), 0o644); err != nil {
		t.Fatal(err)
	}
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	var sh share.Share
	sh.Hash = "share-hash"

	rec := httptest.NewRecorder()
	status, handlerErr := ResourcePatchHandler(rec, hardlinkPatchRequest(sourceName, "/src.txt", "/dest/src.txt"), &Context{User: &user, Share: sh})
	if status != http.StatusForbidden || handlerErr == nil {
		t.Fatalf("status=%d err=%v, want 403 with error", status, handlerErr)
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "dest", "src.txt")); err == nil {
		t.Fatal("hard link must not be created through a share")
	}
}

func TestPublicPatchHandler_Hardlink_Returns403(t *testing.T) {
	sourceRoot, _, owner := setupShareArchiveDownloadTest(t)
	d := publicMediaShareContext(owner, sourceRoot, share.ShareEditable{})
	d.Share.AllowModify = true
	d.Share.UserID = owner.ID

	body := `{"action":"hardlink","items":[{"fromPath":"/a.txt","toPath":"/b.txt"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/public/api/resources?hash=mediashare", strings.NewReader(body))
	rec := httptest.NewRecorder()
	status, err := publicPatchHandler(rec, req, d)
	if status != http.StatusForbidden || err == nil {
		t.Fatalf("status=%d err=%v, want 403 with error", status, err)
	}
}

func TestResourcePatchHandler_Hardlink_OverwriteReplacesSymlinkNotTarget(t *testing.T) {
	_, sourceRoot, sourceName, username := setupExtractAccessPolicyTest(t)
	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		t.Fatal("expected test index")
	}
	idx.Config.ResolvedRules.IndexingDisabled = true
	src := filepath.Join(sourceRoot, "src.txt")
	if err := os.WriteFile(src, []byte("src"), 0o644); err != nil {
		t.Fatal(err)
	}
	destDir := filepath.Join(sourceRoot, "dest")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(destDir, "target.txt")
	if err := os.WriteFile(target, []byte("target"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(destDir, "link.txt")
	if err := os.Symlink("target.txt", link); err != nil {
		t.Fatal(err)
	}

	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := hardlinkPatchRequest(sourceName, "/src.txt", "/dest/link.txt")
	status, handlerErr := ResourcePatchHandler(rec, req, &Context{User: &user})
	if handlerErr != nil {
		t.Fatalf("err=%v", handlerErr)
	}
	if status != http.StatusOK {
		t.Fatalf("status=%d body=%s", status, rec.Body.String())
	}
	var resp MoveCopyResponse
	if err = json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Succeeded) != 1 || len(resp.Failed) != 0 {
		t.Fatalf("succeeded=%+v failed=%+v", resp.Succeeded, resp.Failed)
	}

	linkInfo, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if linkInfo.Mode()&os.ModeSymlink != 0 {
		t.Fatal("selected symlink entry was not replaced")
	}
	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(srcInfo, linkInfo) {
		t.Fatal("selected entry is not a hard link to the source")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "target" {
		t.Fatalf("symlink target was overwritten: %q", got)
	}
}
