package state

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// TestCopyMoveNeedsSourceDebit_CrossSource pins the M3 mirror on the debit leg:
// A:/box/a -> B:/box/b must debit A's /box quota even though /box/b textually
// sits under it — the in-root exemption only applies within one source. Before
// the identity fix DebitSource stayed false and A's usage never decreased.
func TestCopyMoveNeedsSourceDebit_CrossSource(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
	})

	const sourcePath = "/data-a"
	storeFolderQuota(quota.FolderQuota{
		ID:         "box",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})
	principal := &users.User{ID: 42}

	// Same-source in-root rename: exempt.
	if CopyMoveNeedsSourceDebit(principal, "a", sourcePath, "a", "/box/a", "/box/b", "move") {
		t.Fatal("same-source in-root move should not debit")
	}
	// Same-source move out of the root: debit.
	if !CopyMoveNeedsSourceDebit(principal, "a", sourcePath, "a", "/box/a", "/outside/b", "move") {
		t.Fatal("same-source move out of quota root should debit")
	}
	// Cross-source move with identical destination path text: MUST debit.
	if !CopyMoveNeedsSourceDebit(principal, "a", sourcePath, "b", "/box/a", "/box/b", "move") {
		t.Fatal("cross-source move a:/box/a -> b:/box/b should debit A's /box quota")
	}
	if !CopyMoveNeedsSourceDebit(principal, "a", sourcePath, "b", "/box/a", "/box/b", "rename") {
		t.Fatal("cross-source rename should debit")
	}
	// Copies never debit.
	if CopyMoveNeedsSourceDebit(principal, "a", sourcePath, "b", "/box/a", "/box/b", "copy") {
		t.Fatal("copy should never debit the source")
	}
}

// TestApplyCopyMoveSourceDebit_CrossSource pins the apply side: the debit
// actually lands on the source counter for a cross-source move, and an
// in-root same-source move leaves it untouched.
func TestApplyCopyMoveSourceDebit_CrossSource(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
	})

	const sourcePath = "/data-a"
	storeFolderQuota(quota.FolderQuota{
		ID:         "box",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})
	principal := &users.User{ID: 42}
	seedCounter(t, "box", 500)

	if err := ApplyCopyMoveSourceDebit(principal, "a", sourcePath, "a", "/box/a", "/box/b", "move", "", 200); err != nil {
		t.Fatal(err)
	}
	if used, _ := GetQuotaCounterSnapshot("box"); used != 500 {
		t.Fatalf("in-root move must not debit: used=%d want 500", used)
	}
	if err := ApplyCopyMoveSourceDebit(principal, "a", sourcePath, "b", "/box/a", "/box/b", "move", "", 200); err != nil {
		t.Fatal(err)
	}
	if used, _ := GetQuotaCounterSnapshot("box"); used != 300 {
		t.Fatalf("cross-source move must debit 200: used=%d want 300", used)
	}
}

func seedCounter(t *testing.T, id string, used int64) {
	t.Helper()
	quotasMux.Lock()
	defer quotasMux.Unlock()
	// Insert directly: these tests run without a sqlDb, so the ensure path
	// (which persists) is unavailable; applyCounterDeltaLocked only needs the
	// in-memory entry.
	if quotaCounters == nil {
		quotaCounters = make(map[string]*quotaCounterMem)
	}
	quotaCounters[id] = &quotaCounterMem{UsedBytes: used}
	t.Cleanup(func() {
		quotasMux.Lock()
		delete(quotaCounters, id)
		quotasMux.Unlock()
	})
}

// Round 2 (#10): an in-root move overwriting a counted destination releases
// the replaced bytes. /box accounts 40 (source) + 100 (destination); moving
// the 40-byte source over the destination leaves 40 on disk, so the signed
// delta for the /box quota must be -100, not the old exempt 0 (which left
// the counter at 140 forever). A fresh in-root destination (credit 0) still
// nets to zero.
func TestBuildCopyMoveSignedChecks_InRootOverwriteReleasesCredit(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
	})

	const sourcePath = "/data-a"
	storeFolderQuota(quota.FolderQuota{
		ID:         "box",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})
	principal := &users.User{ID: 42}
	seedCounter(t, "box", 140)

	// Overwrite: item 40, credit 100 -> delta -100.
	checks := BuildCopyMoveSignedChecks(principal, "a", "a", sourcePath, "/box/src.bin", "/box/dst.bin", "move", 40, 40, 100, 100, "", 0)
	var found *QuotaReserveCheck
	for i := range checks {
		if checks[i].QuotaID == "box" {
			found = &checks[i]
		}
	}
	if found == nil {
		t.Fatal("expected a signed check for /box on in-root overwrite (got none — credit swallowed)")
	}
	if found.DeltaBytes != -100 {
		t.Fatalf("delta=%d want -100 (release replaced bytes; counter 140 -> 40)", found.DeltaBytes)
	}
	if err := ApplyQuotaCounterDeltas(map[string]int64{"box": found.DeltaBytes}); err != nil {
		t.Fatal(err)
	}
	if used, _ := GetQuotaCounterSnapshot("box"); used != 40 {
		t.Fatalf("used=%d want 40 after in-root overwrite release", used)
	}

	// Fresh destination in-root: credit 0 -> no check, counter unchanged.
	checks = BuildCopyMoveSignedChecks(principal, "a", "a", sourcePath, "/box/src.bin", "/box/new.bin", "move", 40, 40, 0, 0, "", 0)
	for _, chk := range checks {
		if chk.QuotaID == "box" {
			t.Fatalf("fresh in-root move must emit no /box check, got delta=%d", chk.DeltaBytes)
		}
	}
}

// Round 2 (#4/#8): the source debit pre-initializes ALL its counters before
// applying any debit. With sqlDb unavailable for a missing counter, the
// first folder counter must stay untouched so a Finalize retry debits once.
func TestApplyCopyMoveSourceDebit_PreInitAtomicity(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
	})

	const sourcePath = "/data-a"
	storeFolderQuota(quota.FolderQuota{
		ID:         "box-good",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})
	storeFolderQuota(quota.FolderQuota{
		ID:         "box-gone",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})
	principal := &users.User{ID: 42}
	seedCounter(t, "box-good", 500)
	// "box-gone" deliberately has no in-memory counter and no sqlDb in this
	// test binary state, so its ensure fails.

	err := ApplyCopyMoveSourceDebit(principal, "a", sourcePath, "b", "/box/a", "/other/b", "move", "", 200)
	if err == nil {
		t.Fatal("expected ensure failure for the missing counter")
	}
	if used, _ := GetQuotaCounterSnapshot("box-good"); used != 500 {
		t.Fatalf("box-good mutated despite abort: used=%d want 500 (debit must be atomic on init failure)", used)
	}
}
