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

	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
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

// M7: a same-source move must run the denied-for-user source-descendant check
// (previously gated on cross-source). Moving /parent relocates the denied
// /parent/hidden tree without authorization.
func TestResourcePatch_MoveSameSource_RefusesDeniedDescendant(t *testing.T) {
	sourceRoot, sourceName, username := setupDescendantRulesTest(t)
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"action":"move","items":[{"fromSource":"` + sourceName + `","fromPath":"/parent","toSource":"` + sourceName + `","toPath":"/moved-parent"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
	rec := httptest.NewRecorder()
	status, handlerErr := ResourcePatchHandler(rec, req, &Context{User: &user})
	if handlerErr != nil {
		t.Fatal(handlerErr)
	}
	var resp MoveCopyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Failed) != 1 || len(resp.Succeeded) != 0 {
		t.Fatalf("status=%d failed=%+v succeeded=%+v", status, resp.Failed, resp.Succeeded)
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "moved-parent")); !os.IsNotExist(err) {
		t.Fatal("denied-descendant tree must not be moved")
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "parent", "visible.txt")); err != nil {
		t.Fatal("parent folder should remain")
	}
}

// M5: the copy destination must be checked at BOTH the lexical and resolved
// paths. With /alias -> /real, a deny stored at /alias/dest/secret is
// invisible under /real/dest; copying a tree containing secret into
// /alias/dest must still refuse.
func TestResourcePatch_Copy_RefusesLexicallyDeniedDestinationDescendant(t *testing.T) {
	sourceRoot, sourceName, username := setupDescendantRulesTest(t)
	real := filepath.Join(sourceRoot, "real")
	if err := os.MkdirAll(filepath.Join(real, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(sourceRoot, "alias")); err != nil {
		t.Fatal(err)
	}
	// Incoming tree (allowed for the user) containing a "secret" child.
	incoming := filepath.Join(sourceRoot, "incoming", "secret")
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incoming, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Deny stored under the LEXICAL alias representation only.
	if err := state.DenyUser(sourceRoot, utils.IndexPathFromNormalized("/alias/dest/secret/", true), username); err != nil {
		t.Fatal(err)
	}
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"action":"copy","items":[{"fromSource":"` + sourceName + `","fromPath":"/incoming","toSource":"` + sourceName + `","toPath":"/alias/dest"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
	rec := httptest.NewRecorder()
	status, handlerErr := ResourcePatchHandler(rec, req, &Context{User: &user})
	if handlerErr != nil {
		t.Fatal(handlerErr)
	}
	var resp MoveCopyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Failed) != 1 || len(resp.Succeeded) != 0 {
		t.Fatalf("status=%d failed=%+v succeeded=%+v", status, resp.Failed, resp.Succeeded)
	}
	if _, err := os.Stat(filepath.Join(real, "dest", "secret")); !os.IsNotExist(err) {
		t.Fatal("denied lexical destination descendant must not be overwritten")
	}
}

// M6: a move onto an existing destination must refuse when a destination
// descendant is denied to the mover, before any overwrite can happen
// (previously no destination-descendant check existed in any move path).
func TestResourcePatch_Move_RefusesDeniedDestinationDescendant(t *testing.T) {
	sourceRoot, sourceName, username := setupDescendantRulesTest(t)
	// Existing destination tree with a denied child.
	targetSecret := filepath.Join(sourceRoot, "dest", "target", "secret")
	if err := os.MkdirAll(targetSecret, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetSecret, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceRoot, "dest", "target", "other.txt"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := state.DenyUser(sourceRoot, utils.IndexPathFromNormalized("/dest/target/secret/", true), username); err != nil {
		t.Fatal(err)
	}
	// Allowed source tree (no denied descendants of its own).
	incoming := filepath.Join(sourceRoot, "incoming", "secret")
	if err := os.MkdirAll(incoming, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incoming, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"action":"move","items":[{"fromSource":"` + sourceName + `","fromPath":"/incoming","toSource":"` + sourceName + `","toPath":"/dest/target"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
	rec := httptest.NewRecorder()
	status, handlerErr := ResourcePatchHandler(rec, req, &Context{User: &user})
	if handlerErr != nil {
		t.Fatal(handlerErr)
	}
	var resp MoveCopyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Failed) != 1 || len(resp.Succeeded) != 0 {
		t.Fatalf("status=%d failed=%+v succeeded=%+v", status, resp.Failed, resp.Succeeded)
	}
	// The engine's descendant guard must be the refusal reason — an OS-level
	// rename error alone would also fail the move but must not satisfy this.
	if resp.Failed[0].Message != errDescendantAccessDenied.Error() {
		t.Fatalf("failed message=%q want %q (engine descendant guard)", resp.Failed[0].Message, errDescendantAccessDenied.Error())
	}
	if _, err := os.Stat(filepath.Join(targetSecret, "keep.txt")); err != nil {
		t.Fatal("denied destination descendant must remain untouched")
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "incoming", "secret", "file.txt")); err != nil {
		t.Fatal("source tree should remain when move is refused")
	}
}

// Fix 8 (M10, versioned lexical destination): a deny stored under a
// LEXICAL-ONLY path (through a source-side alias, so the adapter's resolved
// relocation leg cannot match it) must relocate via the engine's lexical
// leg. With Rename=true onto an existing destination via an alias, that leg
// must target the VERSIONED lexical destination (/alias/item(1)) — before
// the fix it targeted /alias/item, dumping the rule on the pre-existing
// unversioned sibling.
func TestResourcePatch_MoveRenameViaAlias_RelocatesRulesToVersionedLexicalDest(t *testing.T) {
	// patchAction deletes thumbnails on move; the preview service must exist.
	if err := preview.StartPreviewGenerator(1, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	sourceRoot, sourceName, username := setupDescendantRulesTest(t)
	real := filepath.Join(sourceRoot, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(sourceRoot, "alias")); err != nil {
		t.Fatal(err)
	}
	// Existing destination at the unversioned name (forces the (1) suffix).
	if err := os.MkdirAll(filepath.Join(real, "item"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Source tree reached through a source-side alias; the deny is stored
	// under the lexical-only key /srcalias/inner/ (for ANOTHER user — the
	// actor's own denies would correctly refuse the move under M7).
	srcDir := filepath.Join(sourceRoot, "sourcedir")
	if err := os.MkdirAll(filepath.Join(srcDir, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "inner", "data.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(srcDir, filepath.Join(sourceRoot, "srcalias")); err != nil {
		t.Fatal(err)
	}
	if err := state.DenyUser(sourceRoot, utils.IndexPathFromNormalized("/srcalias/inner/", true), "other-user"); err != nil {
		t.Fatal(err)
	}
	user, err := state.GetUserByUsername(username)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"action":"move","rename":true,"items":[{"fromSource":"` + sourceName + `","fromPath":"/srcalias","toSource":"` + sourceName + `","toPath":"/alias/item"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/resources", strings.NewReader(body))
	rec := httptest.NewRecorder()
	status, handlerErr := ResourcePatchHandler(rec, req, &Context{User: &user})
	if handlerErr != nil {
		t.Fatal(handlerErr)
	}
	var resp MoveCopyResponse
	if err = json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Failed) != 0 || len(resp.Succeeded) != 1 {
		t.Fatalf("status=%d failed=%+v succeeded=%+v", status, resp.Failed, resp.Succeeded)
	}
	// The moved tree landed at the versioned real path.
	if _, statErr := os.Stat(filepath.Join(real, "item(1)", "inner", "data.txt")); statErr != nil {
		t.Fatalf("expected moved tree at versioned destination: %v", statErr)
	}
	// ...and the lexically-stored deny relocated under the VERSIONED
	// lexical path, while the unversioned sibling gained no rule.
	rules, err := state.GetAllRules(sourceRoot)
	if err != nil {
		t.Fatal(err)
	}
	versioned := utils.IndexPathFromNormalized("/alias/item(1)/inner/", true).String()
	unversioned := utils.IndexPathFromNormalized("/alias/item/inner/", true).String()
	if _, ok := rules[versioned]; !ok {
		t.Fatalf("deny did not relocate to versioned lexical dest %q; rules=%v", versioned, rules)
	}
	if _, ok := rules[unversioned]; ok {
		t.Fatalf("deny wrongly relocated to unversioned sibling %q; rules=%v", unversioned, rules)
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
