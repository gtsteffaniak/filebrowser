package copymove

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	quotadb "github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// setupEngineTest boots a real state DB and a test index over a temp source
// root, returning the root and a principal owning folder quotas under it.
func setupEngineTest(t *testing.T) (root string, principal *users.User) {
	t.Helper()
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "copymove.sqlite")
	if _, err := state.Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { state.Close() })

	root = filepath.Join(tempDir, "data")
	if err := os.MkdirAll(filepath.Join(root, "dst"), 0o755); err != nil {
		t.Fatal(err)
	}
	indexing.SetTestIndex("data", root)
	t.Cleanup(indexing.ClearTestIndices)
	// No index rollups: engine admission must filesystem-measure the source,
	// which gives exact logical sizes for assertions.
	if idx := indexing.GetIndex("data"); idx != nil {
		idx.Config.ResolvedRules.IndexingDisabled = true
	}

	return root, &users.User{ID: 42}
}

func writeSized(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// baseRequest builds a move of directory /srcdir (holding payload.bin) into
// the quota-limited /dst. Directory items have no index rollup in the test
// fixture, so admission filesystem-measures exact logical sizes.
func baseRequest(root string, principal *users.User, session string) *Request {
	return &Request{
		Principal:      principal,
		PermUsername:   "engine-user",
		Action:         "move",
		FromSourceName: "data",
		ToSourceName:   "data",
		FromSourcePath: root,
		ToSourcePath:   root,
		FromIndexPath:  "/srcdir",
		ToIndexPath:    "/dst/srcdir",
		FromRealPath:   filepath.Join(root, "srcdir"),
		ToRealPath:     filepath.Join(root, "dst", "srcdir"),
		IsSrcDir:       true,
		SessionID:      session,
	}
}

func writeSrcDir(t *testing.T, root string, size int) {
	t.Helper()
	dir := filepath.Join(root, "srcdir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dir, "payload.bin"), size)
}

// M9: bytes that grow between admission measurement and execution must be
// charged at their ACTUAL size on finalize, not the admitted size.
func TestFinalize_ReMeasureChargesActualSize(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)

	adm, err := Admit(baseRequest(root, principal, "m9-session"))
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !adm.Reserved {
		t.Fatal("expected a reservation for the destination quota")
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 0 || reserved != 100 {
		t.Fatalf("after admit used=%d reserved=%d want 0/100", used, reserved)
	}

	// Concurrent writer grows the source during the measure->execute window,
	// then the move executes.
	writeSized(t, filepath.Join(root, "srcdir", "payload.bin"), 150)
	if err := os.Rename(filepath.Join(root, "srcdir"), filepath.Join(root, "dst", "srcdir")); err != nil {
		t.Fatal(err)
	}
	if err := Finalize(adm); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 150 || reserved != 0 {
		t.Fatalf("after finalize used=%d reserved=%d want 150/0 (actual, not admitted 100)", used, reserved)
	}
}

// Abort releases the reservation without charging anything.
func TestAbort_ReleasesReservation(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)

	adm, err := Admit(baseRequest(root, principal, "abort-session"))
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	Abort(adm)
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 0 || reserved != 0 {
		t.Fatalf("after abort used=%d reserved=%d want 0/0", used, reserved)
	}
}

// M8 (engine half): a tight-quota overwrite of an equal-size destination is
// admitted on per-meter credit (net delta zero), and finalize leaves the
// counter at the destination's size — no double-subtraction.
func TestAdmit_TightQuotaOverwriteAdmitted(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 100, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)
	// Existing destination tree of the same size, already counted.
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 100)
	if err := state.ApplyQuotaCounterDeltas(map[string]int64{fq.ID: 100}); err != nil {
		t.Fatal(err)
	}

	req := baseRequest(root, principal, "tight-session")
	req.Overwrite = true
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("tight overwrite must be admitted via credit: %v", err)
	}
	if adm.Reserved {
		t.Fatalf("full credit should reserve nothing, reserved=%v", adm.reservedDeltas)
	}
	if err := os.RemoveAll(dstDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "srcdir"), dstDir); err != nil {
		t.Fatal(err)
	}
	if err := Finalize(adm); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 100 {
		t.Fatalf("used=%d want 100 (destination counted once)", used)
	}
}

// The unified descendant matrix refuses a same-source move whose source tree
// contains a path denied to the acting user (M7 at the engine level).
func TestAdmit_RefusesDeniedSourceDescendant(t *testing.T) {
	root, principal := setupEngineTest(t)
	parent := filepath.Join(root, "parent")
	child := filepath.Join(parent, "hidden")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(child, "secret.txt"), 5)
	if err := state.DenyUser(root, utils.IndexPathFromNormalized("/parent/hidden/", true), "engine-user"); err != nil {
		t.Fatal(err)
	}

	req := baseRequest(root, principal, "deny-session")
	req.FromIndexPath = "/parent"
	req.FromRealPath = parent
	req.IsSrcDir = true
	req.ToIndexPath = "/dst/parent"
	req.ToRealPath = filepath.Join(root, "dst", "parent")

	if _, err := Admit(req); !errors.Is(err, ErrDescendantDenied) {
		t.Fatalf("admit err=%v want ErrDescendantDenied", err)
	}
}
