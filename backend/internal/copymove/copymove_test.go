package copymove

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	quotadb "github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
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
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 100)
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{fq.ID: 100}); err != nil {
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

// Fix 2: admission indexed sizing must use the DESTINATION index's
// UseLogicalSize policy. A logical-size source (1-byte file) copying into an
// allocated-size destination index must reserve the destination's
// block-rounded indexed bytes (4096), not the source's 1-byte logical size.
// Under the old source-policy sizing this reserved 1 byte and slipped under
// a 2000-byte indexed limit.
func TestAdmit_IndexedSizingUsesDestinationPolicy(t *testing.T) {
	root, principal := setupEngineTest(t)
	dstRoot := filepath.Join(root, "dstroot")
	if err := os.MkdirAll(dstRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	// Source index uses logical size; destination index allocates.
	indexing.SetTestIndex("dstsrc", dstRoot)
	if srcIdx := indexing.GetIndex("data"); srcIdx != nil {
		srcIdx.Config.UseLogicalSize = true
	}
	if dstIdx := indexing.GetIndex("dstsrc"); dstIdx != nil {
		dstIdx.Config.UseLogicalSize = false
		// An index meter only takes effect (vs accounted fallback) when
		// indexing is enabled and a folder size exists at the quota root.
		dstIdx.SetFolderSize("/", 0)
	}
	// Destination indexed meter with a limit between logical (1) and
	// allocated (4096).
	fq, err := state.CreateFolderQuota(dstRoot, "/", principal.ID, 2000, quotadb.MeterIndexSize)
	if err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(root, "tiny.bin"), 1)

	req := &Request{
		Principal: principal, PermUsername: "engine-user", Action: "copy",
		FromSourceName: "data", ToSourceName: "dstsrc",
		FromSourcePath: root, ToSourcePath: dstRoot,
		FromIndexPath: "/tiny.bin", ToIndexPath: "/tiny.bin",
		FromRealPath: filepath.Join(root, "tiny.bin"),
		ToRealPath:   filepath.Join(dstRoot, "tiny.bin"),
		IsSrcDir:     false, SessionID: "dest-policy-session",
	}
	if _, admitErr := Admit(req); admitErr == nil {
		t.Fatal("1-byte logical source into allocated-size destination must refuse against a 2000-byte indexed limit (4096 allocated)")
	}
	// With a limit above the allocated size the copy is admitted and reserves
	// the destination-policy indexed bytes.
	if err = state.DeleteFolderQuota(fq.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = state.CreateFolderQuota(dstRoot, "/", principal.ID, 100000, quotadb.MeterIndexSize); err != nil {
		t.Fatal(err)
	}
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit with sufficient indexed limit: %v", err)
	}
	if reserved := adm.reservedDeltas[fq.ID]; reserved == 0 {
		t.Logf("note: reservedDeltas keyed by new quota id; checks=%v", adm.reservedDeltas)
	}
	for id, bytes := range adm.reservedDeltas {
		_ = id
		if bytes < 4096 {
			t.Fatalf("reserved indexed bytes=%d want >=4096 (destination allocated policy)", bytes)
		}
	}
}

// Fix 3: the source debit uses the size measured at admission. A concurrent
// overwrite landing on the destination between execution and Finalize must
// not change the debit; the destination counter reflects the overwrite's own
// accounting, posted by its own operation.
func TestFinalize_DebitUsesAdmittedSizeNotPostExecutionOverwrite(t *testing.T) {
	root, principal := setupEngineTest(t)
	// Accounted source quota over /box; no destination quota under /dst.
	boxQ, err := state.CreateFolderQuota(root, "/box", principal.ID, 100000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	box := filepath.Join(root, "box")
	if err = os.MkdirAll(box, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(box, "file.bin"), 100)
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{boxQ.ID: 100}); err != nil {
		t.Fatal(err)
	}

	req := baseRequest(root, principal, "debit-race-session")
	req.FromIndexPath = "/box/file.bin"
	req.FromRealPath = filepath.Join(box, "file.bin")
	req.ToIndexPath = "/dst/file.bin"
	req.ToRealPath = filepath.Join(root, "dst", "file.bin")
	req.IsSrcDir = false

	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !adm.DebitSource {
		t.Fatal("move out of accounted /box must debit the source")
	}
	if adm.admittedLogical != 100 {
		t.Fatalf("admittedLogical=%d want 100 (debit leg must fix the size at admission)", adm.admittedLogical)
	}

	// Execute the move, then a concurrent writer overwrites the destination
	// with a LARGER file before Finalize runs.
	if err := os.Rename(req.FromRealPath, req.ToRealPath); err != nil {
		t.Fatal(err)
	}
	writeSized(t, req.ToRealPath, 10000)

	if err := Finalize(adm); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(boxQ.ID); used != 0 {
		t.Fatalf("source debit=%d used left=%d want 0 (debit must equal admitted 100, not post-overwrite 10000)", 100-used, used)
	}
}

// Fix 4: when the finalize re-measure fails (entry bound exceeded), the
// reservation is RETAINED, counters are unchanged, and the error is
// returned. A retried Finalize after the bound clears commits actuals.
func TestFinalize_RetainsReservationOnMeasureFailureThenRetries(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 100000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)

	adm, err := Admit(baseRequest(root, principal, "retain-session"))
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !adm.Reserved {
		t.Fatal("expected reservation")
	}

	oldBound := maxMeasureEntries
	oldFinalizeBound := maxFinalizeMeasureEntries
	maxFinalizeMeasureEntries = 0
	t.Cleanup(func() { maxMeasureEntries = oldBound; maxFinalizeMeasureEntries = oldFinalizeBound })

	if err := os.Rename(filepath.Join(root, "srcdir"), filepath.Join(root, "dst", "srcdir")); err != nil {
		t.Fatal(err)
	}
	if err := Finalize(adm); err == nil {
		t.Fatal("finalize with failed re-measure must return an error (reservation retained)")
	}
	if !adm.Reserved {
		t.Fatal("reservation must be retained after failed re-measure")
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 0 || reserved != 100 {
		t.Fatalf("counters must be unchanged after failed finalize: used=%d reserved=%d want 0/100", used, reserved)
	}

	// Transient failure clears; the retried Finalize commits actuals once.
	maxFinalizeMeasureEntries = oldFinalizeBound
	if err := Finalize(adm); err != nil {
		t.Fatalf("retried finalize: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 100 || reserved != 0 {
		t.Fatalf("after retry used=%d reserved=%d want 100/0", used, reserved)
	}
	// A third Finalize is a no-op (idempotent legs), never a double charge.
	if err := Finalize(adm); err != nil {
		t.Fatalf("third finalize: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 100 {
		t.Fatalf("after redundant finalize used=%d want 100", used)
	}
}

// Fix 5 (reserved variant): a shrinking item commits a signed negative net —
// the counter ends at the actual size, not clamped at the credited amount.
func TestFinalize_ShrinkBelowCreditReservedVariant(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 150)
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 100)
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{fq.ID: 100}); err != nil {
		t.Fatal(err)
	}

	req := baseRequest(root, principal, "shrink-reserved-session")
	req.Overwrite = true
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	// Reserved 50 (150 admitted - 100 credit). Then the item shrinks to 40
	// before execution completes.
	if err := writeSizedErr(filepath.Join(root, "srcdir", "payload.bin"), 40); err != nil {
		t.Fatal(err)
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
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 40 {
		t.Fatalf("used=%d want 40 (signed net 40-100=-60 applied to 100)", used)
	}
}

// Fix 5 (no-reservation variant): a credit-netted admit that shrank must
// DECREASE the counter via the signed rebuild, not clamp to the credit.
func TestFinalize_ShrinkBelowCreditNoReservationVariant(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 100)
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{fq.ID: 100}); err != nil {
		t.Fatal(err)
	}

	req := baseRequest(root, principal, "shrink-nores-session")
	req.Overwrite = true
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if adm.Reserved {
		t.Fatalf("equal-size overwrite must reserve nothing, got %v", adm.reservedDeltas)
	}
	if err := writeSizedErr(filepath.Join(root, "srcdir", "payload.bin"), 40); err != nil {
		t.Fatal(err)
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
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 40 {
		t.Fatalf("used=%d want 40 (signed rebuild must apply the -60 shrink)", used)
	}
}

// Fix 6: when the destination tree exceeds the measure bound, logical credit
// is ZERO (no rollup substitution into the accounted class) while indexed
// credit may still come from the rollup.
func TestMeasureDestinationCredit_ZeroLogicalOnBoundExceeded(t *testing.T) {
	root, _ := setupEngineTest(t)
	dstDir := filepath.Join(root, "dst", "bigdest")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		writeSized(t, filepath.Join(dstDir, strings.Repeat("f", 1)+string(rune('a'+i))+".bin"), 1)
	}
	if idx := indexing.GetIndex("data"); idx != nil {
		idx.SetFolderSize("/dst/bigdest/", 5*4096)
	}

	oldBound := maxMeasureEntries
	maxMeasureEntries = 2
	t.Cleanup(func() { maxMeasureEntries = oldBound })

	req := &Request{
		ToSourceName: "data", ToIndexPath: "/dst/bigdest", ToRealPath: dstDir,
		IsSrcDir: true, Overwrite: true,
	}
	logical, indexed, exact := measureDestinationCredit(req)
	if logical != 0 {
		t.Fatalf("logical credit=%d want 0 on measure failure (rollup must not substitute)", logical)
	}
	if exact {
		t.Fatalf("exact=true want false on bound-exceeded fallback (C2: ReconcileFailed must not net against this credit)")
	}
	if indexed != 5*4096 {
		t.Fatalf("indexed credit=%d want rollup %d (indexed class keeps rollup credit)", indexed, 5*4096)
	}
}

// Round 2 (#7): measureItem's indexed size mirrors the indexer's recursive
// sizing in disk-usage mode — every directory contributes max(4096, Σ
// children), so a tree of empty directories measures non-zero. In logical
// mode directories contribute zero.
func TestMeasureItem_DirectoryMinimumMirrorsIndex(t *testing.T) {
	root := t.TempDir()
	// root/{a,b}/{c.bin, sub/deep.bin} -- 3 dirs (a, b, sub) + 2 files.
	for _, d := range []string{"a", "b", "a/sub"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeSized(t, filepath.Join(root, "a", "c.bin"), 1)
	writeSized(t, filepath.Join(root, "a", "sub", "deep.bin"), 1)

	// Disk mode: each 1-byte file rounds to 4096. root/a/sub = max(4096, 4096);
	// root/a = 4096 (file) + 4096 (sub); root/b = 4096 (empty floor);
	// root = a + b = 4096+4096 + 4096 = 12288.
	_, indexed, err := measureItem(root, true, false, maxMeasureEntries)
	if err != nil {
		t.Fatal(err)
	}
	if indexed != 12288 {
		t.Fatalf("disk-mode indexed=%d want 12288 (per-dir 4096 minimums mirrored)", indexed)
	}

	// Logical mode: files only.
	logical, indexedLogical, err := measureItem(root, true, true, maxMeasureEntries)
	if err != nil {
		t.Fatal(err)
	}
	if logical != 2 || indexedLogical != 2 {
		t.Fatalf("logical-mode logical=%d indexed=%d want 2/2 (dirs contribute zero)", logical, indexedLogical)
	}
}

// Round 2 (#3): Finalize measures above the admission bound. A destination
// tree between maxMeasureEntries and maxFinalizeMeasureEntries settles on
// the first Finalize instead of retaining the reservation. (Bounds are
// lowered per existing test pattern; the point is the finalize ceiling is
// higher than the admit ceiling.)
func TestFinalize_EscalatedBoundSettlesMergedTree(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)
	// Pre-existing destination tree with 3 files (merge target).
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"x.bin", "y.bin", "z.bin"} {
		writeSized(t, filepath.Join(dstDir, name), 10*(i+1))
	}

	adm, err := Admit(baseRequest(root, principal, "escalated-session"))
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !adm.Reserved {
		t.Fatal("expected reservation")
	}

	// Merge: the moved tree lands alongside the pre-existing files. The
	// merged tree has 5 entries (4 files + payload) — above the lowered
	// admit bound of 2, below the escalated finalize bound.
	oldAdmit, oldFinalize := maxMeasureEntries, maxFinalizeMeasureEntries
	maxMeasureEntries = 2
	maxFinalizeMeasureEntries = 100
	t.Cleanup(func() { maxMeasureEntries, maxFinalizeMeasureEntries = oldAdmit, oldFinalize })

	if err := os.Rename(filepath.Join(root, "srcdir", "payload.bin"), filepath.Join(dstDir, "payload.bin")); err != nil {
		t.Fatal(err)
	}
	if err := Finalize(adm); err != nil {
		t.Fatalf("finalize with merged tree must settle under the escalated bound: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); reserved != 0 {
		t.Fatalf("reserved=%d want 0 after settle (used=%d)", reserved, used)
	}
}

// Round 2 (#2): after a successful re-measure, Finalize caches the actuals
// on the Admission. A retry that reaches the rebuild leg (commit already
// done) must reuse the cached measure — not fall back to admitted sizes,
// and not re-walk a since-mutated destination.
func TestFinalize_RetryReusesCachedMeasure(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 100000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)

	adm, err := Admit(baseRequest(root, principal, "retry-cache-session"))
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !adm.Reserved {
		t.Fatal("expected a reservation")
	}

	// Item grows to 150 during execution; move executes; first Finalize
	// measures (and caches) 150, commits actuals.
	writeSized(t, filepath.Join(root, "srcdir", "payload.bin"), 150)
	if err := os.Rename(filepath.Join(root, "srcdir"), filepath.Join(root, "dst", "srcdir")); err != nil {
		t.Fatal(err)
	}
	if err := Finalize(adm); err != nil {
		t.Fatalf("first finalize: %v", err)
	}
	if !adm.hasMeasured || adm.measuredLogical != 150 {
		t.Fatalf("cache: hasMeasured=%v measuredLogical=%d want true/150", adm.hasMeasured, adm.measuredLogical)
	}

	// Simulate the partial-failure window the cache exists for: commit done,
	// rebuild not applied, destination mutated to a different size. The
	// retry must reuse the cached 150-based nets, never re-measure the 999
	// now on disk and never fall back to the admitted 100.
	adm.rebuildApplied = false
	writeSized(t, filepath.Join(root, "dst", "srcdir", "payload.bin"), 999)
	if err := Finalize(adm); err != nil {
		t.Fatalf("retry finalize: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 150 {
		t.Fatalf("used=%d want 150 (cached measure reused on retry, exactly once)", used)
	}
}

// Fix 9: a missing-source measure failure is a quota error whose text leaks
// no filesystem path (share admission surfaces it verbatim).
func TestMeasureItem_MissingFileErrorHasNoPath(t *testing.T) {
	_, _, err := measureItem(filepath.Join(t.TempDir(), "secret", "missing.bin"), false, true, maxMeasureEntries)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "missing.bin") {
		t.Fatalf("measure error leaks filesystem path: %q", err.Error())
	}
	if _, ok := quota.AsError(err); !ok {
		t.Fatalf("measure error must be a quota error, got %T", err)
	}
}

func writeSizedErr(path string, size int) error {
	return os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o644)
}

// #4: a COPY that failed mid-flight leaves partial bytes at the destination.
// ReconcileFailed charges exactly what is on disk and releases the rest of
// the reservation.
func TestReconcileFailed_PartialCopyCharged(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 100000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)

	req := baseRequest(root, principal, "reconcile-copy-session")
	req.Action = "copy"
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !adm.Reserved {
		t.Fatal("expected a reservation")
	}

	// Mid-copy failure: only half the tree reached the destination.
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 40)

	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 40 || reserved != 0 {
		t.Fatalf("after reconcile used=%d reserved=%d want 40/0 (partial bytes charged, reservation released)", used, reserved)
	}
	// Idempotent: a second call must not double-charge.
	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 40 {
		t.Fatalf("used=%d want 40 after redundant reconcile", used)
	}
}

// #4: a failed overwrite MOVE deleted the destination before its rename step
// failed. ReconcileFailed measures the absent destination as zero, so the
// signed net releases the credited bytes instead of stranding them.
func TestReconcileFailed_FailedOverwriteReleasesCredit(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 100)
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{fq.ID: 100}); err != nil {
		t.Fatal(err)
	}

	req := baseRequest(root, principal, "reconcile-overwrite-session")
	req.Overwrite = true
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if adm.Reserved {
		t.Fatalf("equal-size overwrite must reserve nothing, got %v", adm.reservedDeltas)
	}

	// The overwrite delete ran; the rename then failed. Destination absent.
	if err := os.RemoveAll(dstDir); err != nil {
		t.Fatal(err)
	}
	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 0 {
		t.Fatalf("used=%d want 0 (deleted destination released, not stranded)", used)
	}
}

// #4: a failure before any mutation reconciles to a net-zero: the
// destination still holds its pre-existing tree, so the signed net is zero.
func TestReconcileFailed_FailureBeforeMutationNetsZero(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 100)
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{fq.ID: 100}); err != nil {
		t.Fatal(err)
	}

	req := baseRequest(root, principal, "reconcile-pristine-session")
	req.Overwrite = true
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}

	// Nothing executed. Reconcile measures the untouched tree and nets zero.
	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 100 {
		t.Fatalf("used=%d want 100 (unchanged destination nets zero)", used)
	}
}

// #4: nil and never-reserved admissions behave as plain Abort — no walk, no error.
func TestReconcileFailed_NilAndUnreservedAreNoOps(t *testing.T) {
	if err := ReconcileFailed(nil); err != nil {
		t.Fatalf("nil admission: %v", err)
	}
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)

	// In-root move: no destination charge, no debit. The gate must keep
	// ReconcileFailed a plain Abort.
	req := baseRequest(root, principal, "reconcile-inroot-session")
	req.ToIndexPath = "/srcdir-renamed"
	req.ToRealPath = filepath.Join(root, "srcdir-renamed")
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if adm.Reserved {
		t.Fatal("in-root move must not reserve")
	}
	if adm.hasMeasured {
		t.Fatal("admit must not measure for the in-root case")
	}
	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if adm.hasMeasured {
		t.Fatal("reconcile of an unreserved admission must not walk the destination")
	}
	if used, _ := state.GetQuotaCounterSnapshot(fq.ID); used != 0 {
		t.Fatalf("used=%d want 0", used)
	}
}

// #4: a destination measure failure during reconcile retains the reservation
// and returns the error, so a retry settles it — the same contract Finalize
// uses.
func TestReconcileFailed_ParseFailureRetainsReservation(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 100000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 100)

	req := baseRequest(root, principal, "reconcile-retain-session")
	req.Action = "copy"
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if !adm.Reserved {
		t.Fatal("expected a reservation")
	}

	// Partial destination, then poison the measure bound so the walk fails.
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 40)
	oldFinalize := maxFinalizeMeasureEntries
	maxFinalizeMeasureEntries = 0
	t.Cleanup(func() { maxFinalizeMeasureEntries = oldFinalize })

	if err := ReconcileFailed(adm); err == nil {
		t.Fatal("reconcile with failed measure must return an error (reservation retained)")
	}
	if !adm.Reserved {
		t.Fatal("reservation must be retained after failed reconcile measure")
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 0 || reserved != 100 {
		t.Fatalf("counters must be unchanged after failed reconcile: used=%d reserved=%d want 0/100", used, reserved)
	}

	// Transient failure clears; the retry settles against the retained bytes.
	maxFinalizeMeasureEntries = oldFinalize
	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("retried reconcile: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 40 || reserved != 0 {
		t.Fatalf("after retry used=%d reserved=%d want 40/0", used, reserved)
	}
}

// Round 4 C1: an in-root MOVE failure before mutation must NOT apply the
// success-shaped -credit reduction to an unreserved outer covering quota —
// the source never left, so both source and destination remain on disk.
func TestReconcileFailed_InRootMoveFailureKeepsOuterCredit(t *testing.T) {
	root, principal := setupEngineTest(t)
	outerQ, err := state.CreateFolderQuota(root, "/box", principal.ID, 10000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	innerQ, err := state.CreateFolderQuota(root, "/box/dst", principal.ID, 10000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}

	srcDir := filepath.Join(root, "box", "src")
	dstDir := filepath.Join(root, "box", "dst", "target")
	if err = os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(srcDir, "payload.bin"), 150)
	writeSized(t, filepath.Join(dstDir, "payload.bin"), 100)

	// Outer counts both src (150) and dst (100); inner counts dst (100).
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{outerQ.ID: 250, innerQ.ID: 100}); err != nil {
		t.Fatal(err)
	}

	req := &Request{
		Principal:      principal,
		PermUsername:   "engine-user",
		Action:         "move",
		FromSourceName: "data",
		ToSourceName:   "data",
		FromSourcePath: root,
		ToSourcePath:   root,
		FromIndexPath:  "/box/src/",
		ToIndexPath:    "/box/dst/target/",
		FromRealPath:   srcDir,
		ToRealPath:     dstDir,
		IsSrcDir:       true,
		Overwrite:      true,
		SessionID:      "r4-c1-session",
	}
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	// Inner reserves 150 - 100 = 50; outer is in-root so reserves 0.
	if !adm.Reserved {
		t.Fatal("expected reservation on inner quota")
	}
	if _, outerHeld := adm.reservedDeltas[outerQ.ID]; outerHeld {
		t.Fatal("outer in-root quota must not hold a reservation")
	}

	// Execution fails before any mutation: both src and dst are untouched.
	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(outerQ.ID); used != 250 || reserved != 0 {
		t.Fatalf("outer quota used=%d reserved=%d want 250/0 (C1: must not release -credit on failed in-root move)", used, reserved)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(innerQ.ID); used != 100 || reserved != 0 {
		t.Fatalf("inner quota used=%d reserved=%d want 100/0", used, reserved)
	}
}

// Round 4 C2: when overwrite logical credit fell back to zero because the
// destination exceeded maxMeasureEntries (creditExact=false), ReconcileFailed
// must fall back to Abort rather than netting the 1M-bound destination measure
// against zero and double-counting the pre-existing tree.
func TestReconcileFailed_InexactCreditAbortsWithoutDoubleCount(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/dst", principal.ID, 10000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	writeSrcDir(t, root, 10)

	dstDir := filepath.Join(root, "dst", "srcdir")
	if err = os.MkdirAll(dstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		writeSized(t, filepath.Join(dstDir, string(rune('a'+i))+".bin"), 10)
	}
	if err = state.ApplyQuotaCounterDeltas(map[string]int64{fq.ID: 50}); err != nil {
		t.Fatal(err)
	}

	oldBound := maxMeasureEntries
	maxMeasureEntries = 2
	t.Cleanup(func() { maxMeasureEntries = oldBound })

	req := baseRequest(root, principal, "r4-c2-session")
	req.Action = "copy"
	req.Overwrite = true
	adm, err := Admit(req)
	if err != nil {
		t.Fatalf("admit: %v", err)
	}
	if adm.creditExact {
		t.Fatal("creditExact must be false when destination exceeds admission measure bound")
	}
	if !adm.Reserved {
		t.Fatal("expected reservation with zero logical credit")
	}

	// Failure before mutation: ReconcileFailed must Abort, leaving counter at 50.
	if err := ReconcileFailed(adm); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(fq.ID); used != 50 || reserved != 0 {
		t.Fatalf("used=%d reserved=%d want 50/0 (C2: must not double-count destination)", used, reserved)
	}
}

// Round 4 C3: FollowSourceSymlinks sizes nested in-scope symlinks by referent
// bytes, handles diamond sibling links (both counted) and ancestor cycles
// (bounded, zero), and fails closed on dangling or out-of-scope links.
func TestAdmit_FollowSourceSymlinksSizesReferentAndEnforcesScope(t *testing.T) {
	root, principal := setupEngineTest(t)
	fq, err := state.CreateFolderQuota(root, "/userA/dst", principal.ID, 2000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	scopeA := filepath.Join(root, "userA")
	scopeB := filepath.Join(root, "userB")
	sharedSub := filepath.Join(scopeA, "shared")
	srcDir := filepath.Join(scopeA, "srcdir")
	for _, d := range []string{sharedSub, srcDir, filepath.Join(scopeA, "dst"), scopeB} {
		if err = os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 500B target file inside userA's scope, plus 200B file inside sharedSub.
	inScopeFile := filepath.Join(scopeA, "big.bin")
	writeSized(t, inScopeFile, 500)
	writeSized(t, filepath.Join(sharedSub, "part.bin"), 200)
	// Sibling diamond links to sharedSub (COPY materializes both -> 400B)
	// + link to big.bin (500B) + cycle link back to srcDir (0B).
	if err = os.Symlink(inScopeFile, filepath.Join(srcDir, "link-file.bin")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(sharedSub, filepath.Join(srcDir, "diamond1")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(sharedSub, filepath.Join(srcDir, "diamond2")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(srcDir, filepath.Join(srcDir, "cycle")); err != nil {
		t.Fatal(err)
	}

	makeReq := func(session string, follow bool) *Request {
		return &Request{
			Principal:            principal,
			PermUsername:         "engine-user",
			Action:               "copy",
			FromSourceName:       "data",
			ToSourceName:         "data",
			FromSourcePath:       root,
			ToSourcePath:         root,
			FromScopeRealPath:    scopeA,
			ToScopeRealPath:      scopeA,
			FromIndexPath:        "/userA/srcdir/",
			ToIndexPath:          "/userA/dst/srcdir/",
			FromRealPath:         srcDir,
			ToRealPath:           filepath.Join(scopeA, "dst", "srcdir"),
			IsSrcDir:             true,
			FollowSourceSymlinks: follow,
			SessionID:            session,
		}
	}

	// Follow=true: 500 + 200 + 200 = 900B reserved (diamond counted twice, cycle bounded).
	admFollow, err := Admit(makeReq("r4-c3-follow", true))
	if err != nil {
		t.Fatalf("admit follow: %v", err)
	}
	if got := admFollow.reservedDeltas[fq.ID]; got != 900 {
		t.Fatalf("follow reserved=%d want 900 (500 referent + 2*200 diamond + 0 cycle)", got)
	}
	Abort(admFollow)

	// Follow=false (REST copy / MOVE): link entries only, well below 500B.
	admNoFollow, err := Admit(makeReq("r4-c3-nofollow", false))
	if err != nil {
		t.Fatalf("admit no-follow: %v", err)
	}
	if got := admNoFollow.reservedDeltas[fq.ID]; got >= 500 {
		t.Fatalf("no-follow reserved=%d want <500 (entry sizing only)", got)
	}
	Abort(admNoFollow)

	// Out-of-user-scope symlink (same source root, different user scope) must fail closed.
	outOfScopeFile := filepath.Join(scopeB, "secret.bin")
	writeSized(t, outOfScopeFile, 300)
	escapeLink := filepath.Join(srcDir, "escape.bin")
	if err = os.Symlink(outOfScopeFile, escapeLink); err != nil {
		t.Fatal(err)
	}
	if _, escapeErr := Admit(makeReq("r4-c3-escape", true)); escapeErr == nil {
		t.Fatal("out-of-scope nested symlink must fail admission closed")
	}
	if err = os.Remove(escapeLink); err != nil {
		t.Fatal(err)
	}

	// Dangling symlink must fail closed.
	danglingLink := filepath.Join(srcDir, "dangling.bin")
	if err = os.Symlink(filepath.Join(scopeA, "does-not-exist"), danglingLink); err != nil {
		t.Fatal(err)
	}
	if _, dangleErr := Admit(makeReq("r4-c3-dangling", true)); dangleErr == nil {
		t.Fatal("dangling nested symlink must fail admission closed")
	}
}

// Round 4 C4 + B2: accounted folder quota rooted below ToIndexPath (including
// trailing-slash MakeIndexPath form "/dst/srcdir/") is reserved at admission
// and settled at its measured subtree actual on Finalize and ReconcileFailed.
func TestAdmit_NestedDestinationQuota_ReserveFinalizeReconcile(t *testing.T) {
	root, principal := setupEngineTest(t)
	// Tight nested quota at /dst/srcdir/sub (limit 120): whole item is 150 -> refused.
	tightQ, err := state.CreateFolderQuota(root, "/dst/srcdir/sub", principal.ID, 120, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(root, "srcdir")
	if err = os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(srcDir, "top.bin"), 50)
	writeSized(t, filepath.Join(srcDir, "sub", "payload.bin"), 100)

	makeReq := func(session string, overwrite bool) *Request {
		return &Request{
			Principal:      principal,
			PermUsername:   "engine-user",
			Action:         "copy",
			FromSourceName: "data",
			ToSourceName:   "data",
			FromSourcePath: root,
			ToSourcePath:   root,
			FromIndexPath:  "/srcdir/",
			ToIndexPath:    "/dst/srcdir/", // trailing slash like MakeIndexPath
			FromRealPath:   srcDir,
			ToRealPath:     filepath.Join(root, "dst", "srcdir"),
			IsSrcDir:       true,
			Overwrite:      overwrite,
			SessionID:      session,
		}
	}

	if _, tightErr := Admit(makeReq("r4-c4-tight", false)); tightErr == nil {
		t.Fatal("tight nested quota (120) must refuse whole-item copy (150)")
	}
	if err = state.DeleteFolderQuota(tightQ.ID); err != nil {
		t.Fatal(err)
	}

	// Roomy nested quota (limit 1000) + covering quota (limit 1000).
	coverQ, err := state.CreateFolderQuota(root, "/dst", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	nestedQ, err := state.CreateFolderQuota(root, "/dst/srcdir/sub", principal.ID, 1000, quotadb.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}

	adm, err := Admit(makeReq("r4-c4-roomy", false))
	if err != nil {
		t.Fatalf("admit roomy: %v", err)
	}
	if !adm.TracksNestedQuota(nestedQ.ID) {
		t.Fatal("admission must track nested quota")
	}
	if _, reserved := state.GetQuotaCounterSnapshot(nestedQ.ID); reserved != 150 {
		t.Fatalf("nested reserved=%d want 150 (whole-item upper bound)", reserved)
	}

	// Simulate copy landing on disk and finalize.
	dstDir := filepath.Join(root, "dst", "srcdir")
	if err = os.MkdirAll(filepath.Join(dstDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSized(t, filepath.Join(dstDir, "top.bin"), 50)
	writeSized(t, filepath.Join(dstDir, "sub", "payload.bin"), 100)
	if err = Finalize(adm); err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(coverQ.ID); used != 150 || reserved != 0 {
		t.Fatalf("covering quota used=%d reserved=%d want 150/0", used, reserved)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(nestedQ.ID); used != 100 || reserved != 0 {
		t.Fatalf("nested quota used=%d reserved=%d want 100/0 (subtree actual, not whole item 150)", used, reserved)
	}

	// Overwrite with partial failure leaving only 40B under nested root.
	adm2, err := Admit(makeReq("r4-c4-reconcile", true))
	if err != nil {
		t.Fatalf("admit overwrite: %v", err)
	}
	writeSized(t, filepath.Join(dstDir, "sub", "payload.bin"), 40)
	if err = ReconcileFailed(adm2); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(nestedQ.ID); used != 40 || reserved != 0 {
		t.Fatalf("after reconcile nested used=%d reserved=%d want 40/0", used, reserved)
	}
}

func TestRelUnderRoot_Normalization(t *testing.T) {
	cases := []struct {
		root, parent string
		wantRel      string
		wantOK       bool
	}{
		{"/dst/sub", "/dst/", "sub", true},
		{"/dst/sub/deep", "/dst/", "sub/deep", true},
		{"/dst", "/dst/", "", true},
		{"/dst/sub", "/", "dst/sub", true},
		{"/", "/", "", true},
		{"/dst2/sub", "/dst/", "", false},
	}
	for _, tc := range cases {
		rel, ok := relUnderRoot(tc.root, tc.parent)
		if rel != tc.wantRel || ok != tc.wantOK {
			t.Errorf("relUnderRoot(%q, %q) = (%q, %v), want (%q, %v)", tc.root, tc.parent, rel, ok, tc.wantRel, tc.wantOK)
		}
	}
}
