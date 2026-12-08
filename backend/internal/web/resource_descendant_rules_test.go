package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func setupDescendantRulesTest(t *testing.T) (sourceRoot, sourceName, username string) {
	t.Helper()
	_, sourceRoot, sourceName, username = setupExtractAccessPolicyTest(t)
	parent := filepath.Join(sourceRoot, "parent")
	child := filepath.Join(parent, "hidden")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "visible.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(child, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := state.DenyUser(sourceRoot, utils.IndexPathFromNormalized("/parent/hidden/", true), username); err != nil {
		t.Fatal(err)
	}
	if idx := indexing.GetIndex(sourceName); idx != nil {
		idx.Config.ResolvedRules.IndexingDisabled = true
	}
	return sourceRoot, sourceName, username
}

func TestDescendantDenied_setupFixture(t *testing.T) {
	sourceRoot, _, username := setupDescendantRulesTest(t)
	if !state.DescendantDenied(sourceRoot, utils.IndexPathFromNormalized("/parent/", true), username) {
		t.Fatal("expected descendant denial in fixture")
	}
}

func TestResourceDelete_RefusesDeniedDescendant(t *testing.T) {
	sourceRoot, sourceName, username := setupDescendantRulesTest(t)
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/resources?source="+sourceName+"&path=/parent", nil)
	rec := httptest.NewRecorder()
	status, handlerErr := resourceDeleteHandler(rec, req, &Context{User: &user})
	if status != http.StatusForbidden || handlerErr == nil {
		t.Fatalf("status=%d err=%v", status, handlerErr)
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "parent", "visible.txt")); err != nil {
		t.Fatal("parent folder should remain")
	}
}

func TestResourceBulkDelete_RefusesDeniedDescendant(t *testing.T) {
	_, sourceName, username := setupDescendantRulesTest(t)
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	body := `[{"source":"` + sourceName + `","path":"/parent"}]`
	req := httptest.NewRequest(http.MethodDelete, "/api/resources/bulk", strings.NewReader(body))
	rec := httptest.NewRecorder()
	status, handlerErr := ResourceBulkDeleteHandler(rec, req, &Context{User: &user})
	if handlerErr != nil {
		t.Fatal(handlerErr)
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		t.Fatalf("status=%d", status)
	}
	var resp BulkDeleteResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Failed) != 1 || !strings.Contains(resp.Failed[0].Message, "access denied to a path inside the folder") {
		t.Fatalf("failed=%+v", resp.Failed)
	}
}

func TestResourcePatch_Copy_RefusesDeniedDescendant(t *testing.T) {
	sourceRoot, sourceName, username := setupDescendantRulesTest(t)
	dest := filepath.Join(sourceRoot, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"action":"copy","items":[{"fromSource":"` + sourceName + `","fromPath":"/parent","toSource":"` + sourceName + `","toPath":"/dest/parent-copy"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
	rec := httptest.NewRecorder()
	status, handlerErr := ResourcePatchHandler(rec, req, &Context{User: &user})
	if handlerErr != nil {
		t.Fatal(handlerErr)
	}
	if status == http.StatusOK && len(rec.Body.Bytes()) == 0 {
		t.Fatal("expected failure response")
	}
	var resp MoveCopyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Failed) != 1 {
		t.Fatalf("failed=%+v succeeded=%+v", resp.Failed, resp.Succeeded)
	}
}

func TestArchiveCreate_DeleteAfter_RefusesDeniedDescendant(t *testing.T) {
	sourceRoot, sourceName, username := setupDescendantRulesTest(t)
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"fromSource":"` + sourceName + `","paths":["/parent"],"destination":"/out.zip","deleteAfter":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/resources/archive", bytes.NewReader([]byte(body)))
	rec := httptest.NewRecorder()
	status, handlerErr := archiveCreateHandler(rec, req, &Context{User: &user})
	if status != http.StatusForbidden || handlerErr == nil {
		t.Fatalf("status=%d err=%v", status, handlerErr)
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "parent", "visible.txt")); err != nil {
		t.Fatal("source tree should remain when deleteAfter is refused")
	}
}
