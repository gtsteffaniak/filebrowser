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
