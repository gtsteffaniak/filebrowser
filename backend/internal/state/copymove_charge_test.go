package state

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func TestCopyMoveNeedsDestinationCharge(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
	})

	const sourcePath = "/data"
	storeFolderQuota(quota.FolderQuota{
		ID:         "box",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})

	principal := &users.User{ID: 42}
	sourceName := "src"

	if CopyMoveNeedsDestinationCharge(principal, sourceName, sourceName, sourcePath, "/box/a", "/box/b", "move", "", 0) {
		t.Fatal("rename within folder quota root should not charge destination")
	}
	if !CopyMoveNeedsDestinationCharge(principal, sourceName, sourceName, sourcePath, "/outside/x", "/box/y", "move", "", 0) {
		t.Fatal("move into folder quota from outside should charge destination")
	}
	if !CopyMoveNeedsDestinationCharge(principal, sourceName, sourceName, sourcePath, "/outside/x", "/box/y", "copy", "", 0) {
		t.Fatal("copy into folder quota should charge destination")
	}
	if CopyMoveNeedsDestinationCharge(nil, sourceName, sourceName, sourcePath, "/outside/x", "/box/y", "move", "", 0) {
		t.Fatal("nil principal should not charge")
	}
	// Cross-source move (M3): the source index path textually sitting under the destination
	// quota root must not take the in-root exemption — the destination meter genuinely gains
	// the bytes, so admission must size the item.
	if !CopyMoveNeedsDestinationCharge(principal, "other", sourceName, sourcePath, "/box/a", "/box/b", "move", "", 0) {
		t.Fatal("cross-source move into folder quota root should charge destination")
	}
	if !CopyMoveNeedsDestinationCharge(principal, "other", sourceName, sourcePath, "/box/a", "/box/b", "rename", "", 0) {
		t.Fatal("cross-source rename into folder quota root should charge destination")
	}
}

// Overwrite credit depends on the real item size, which admission does not know yet, so it must
// never decide whether sizing is needed. CopyMoveNeedsDestinationCharge has no overwrite input; this
// pins that each destination meter (folder, scope, share) still asks for sizing on its own.
func TestCopyMoveNeedsDestinationCharge_ScopeAndShare(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
	})

	const sourcePath = "/data"
	principal := &users.User{
		ID: 42,
		BackendScopes: []users.BackendScope{{
			Path:  sourcePath,
			Scope: "/scope",
			Quota: &users.ScopeQuota{ID: "scope-q", LimitBytes: 1 << 20},
		}},
	}
	// The scope meter charges a copy from outside the scope, and exempts a move from inside it.
	if !CopyMoveNeedsDestinationCharge(principal, "src", "src", sourcePath, "/outside/x", "/scope/y", "copy", "", 0) {
		t.Fatal("copy into a scope quota should charge destination")
	}
	if CopyMoveNeedsDestinationCharge(principal, "src", "src", sourcePath, "/scope/a", "/scope/b", "move", "", 0) {
		t.Fatal("in-scope move should not charge destination")
	}
	// Cross-source (M3): a move whose source path textually sits under the destination scope
	// still charges that scope's meter.
	if !CopyMoveNeedsDestinationCharge(principal, "other", "src", sourcePath, "/scope/a", "/scope/b", "move", "", 0) {
		t.Fatal("cross-source move into scope quota should charge destination")
	}
	// A share quota charges every copy/move; without a limit it charges nothing.
	noScope := &users.User{ID: 42}
	if !CopyMoveNeedsDestinationCharge(noScope, "src", "src", sourcePath, "/a", "/b", "move", "hash", 1024) {
		t.Fatal("share quota should charge destination")
	}
	if CopyMoveNeedsDestinationCharge(noScope, "src", "src", sourcePath, "/a", "/b", "move", "hash", 0) {
		t.Fatal("share without a limit should not charge destination")
	}
}

// TestBuildCopyMoveReserveChecks_CrossSource pins the commit side of M3: a cross-source move
// whose source index path textually sits under the destination folder quota root must produce
// a destination reserve check (before the identity fix it silently produced none). A same-source
// in-root move still produces no check.
func TestBuildCopyMoveReserveChecks_CrossSource(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
	})

	const sourcePath = "/data"
	storeFolderQuota(quota.FolderQuota{
		ID:         "box",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})
	principal := &users.User{ID: 42}

	sameSource := BuildCopyMoveReserveChecks(principal, "src", "src", sourcePath, "/box/a", "/box/b", "move", 500, 500, 0, 0, "", 0)
	if len(sameSource) != 0 {
		t.Fatalf("same-source in-root move: expected no reserve checks, got %+v", sameSource)
	}

	crossSource := BuildCopyMoveReserveChecks(principal, "other", "src", sourcePath, "/box/a", "/box/b", "move", 500, 500, 0, 0, "", 0)
	if len(crossSource) != 1 {
		t.Fatalf("cross-source move: expected one reserve check, got %+v", crossSource)
	}
	if crossSource[0].QuotaID != "box" || crossSource[0].DeltaBytes != 500 {
		t.Fatalf("cross-source move: expected box charge of 500, got %+v", crossSource[0])
	}

	// Overwrite credit still applies cross-source: replacing 500 of 500 bytes charges nothing.
	credited := BuildCopyMoveReserveChecks(principal, "other", "src", sourcePath, "/box/a", "/box/b", "move", 500, 500, 500, 500, "", 0)
	if len(credited) != 0 {
		t.Fatalf("cross-source move with full overwrite credit: expected no checks, got %+v", credited)
	}
}

// TestBuildCopyMoveReserveChecks_PerMeterCredit pins M8: the accounted meter
// nets the LOGICAL credit, the index meter nets the INDEXED credit. With
// logical=1000/indexed=4000 sizes and logical=1000/indexed=4000 credits
// (tight-quota overwrite), neither meter charges.
func TestBuildCopyMoveReserveChecks_PerMeterCredit(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
		indexing.ClearTestIndices()
	})
	// EffectiveMeter stays on the configured index meter only when the source
	// has indexing enabled and a folder size at the quota root.
	indexing.SetTestIndex("src", "/data")
	if idx := indexing.GetIndex("src"); idx != nil {
		idx.SetFolderSize("/box/", 0)
	}

	const sourcePath = "/data"
	storeFolderQuota(quota.FolderQuota{
		ID:         "acc",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterAccounted,
		UserID:     42,
	})
	storeFolderQuota(quota.FolderQuota{
		ID:         "idx",
		Source:     sourcePath,
		Path:       "/box",
		LimitBytes: 1 << 20,
		Meter:      quota.MeterIndexSize,
		UserID:     42,
	})
	principal := &users.User{ID: 42}

	// Tight overwrite: item replaces equal-size destination on both meters.
	checks := BuildCopyMoveReserveChecks(principal, "src", "src", sourcePath, "/outside/a", "/box/b", "copy", 1000, 4000, 1000, 4000, "", 0)
	if len(checks) != 0 {
		t.Fatalf("tight overwrite: expected no checks (full per-meter credit), got %+v", checks)
	}

	// Partial credit: accounted nets logical credit only (1000-600=400),
	// index nets indexed credit only (4000-1000=3000). A scalar credit would
	// mischarge one of the two.
	partial := BuildCopyMoveReserveChecks(principal, "src", "src", sourcePath, "/outside/a", "/box/b", "copy", 1000, 4000, 600, 1000, "", 0)
	byID := map[string]int64{}
	for _, c := range partial {
		byID[c.QuotaID] = c.DeltaBytes
	}
	if byID["acc"] != 400 {
		t.Fatalf("accounted delta=%d want 400 (logical 1000 - logical credit 600); checks=%+v", byID["acc"], partial)
	}
	if byID["idx"] != 3000 {
		t.Fatalf("index delta=%d want 3000 (indexed 4000 - indexed credit 1000); checks=%+v", byID["idx"], partial)
	}
}

// Round 4 C4: NestedDestinationQuotas enumerates accounted folder quotas rooted
// at-or-below the destination for the principal (skipping index-meter and other
// users' quotas), and CopyMoveNeedsDestinationCharge gates sizing on them.
func TestNestedDestinationQuotasAndChargeGate(t *testing.T) {
	oldFolders, oldSources := folderQuotasByID, folderQuotasBySource
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	t.Cleanup(func() {
		folderQuotasByID, folderQuotasBySource = oldFolders, oldSources
		indexing.ClearTestIndices()
	})

	indexing.SetTestIndex("src", "/data")
	if idx := indexing.GetIndex("src"); idx != nil {
		idx.SetFolderSize("/dst/idx/", 4096)
	}

	const sourcePath = "/data"
	storeFolderQuota(quota.FolderQuota{ID: "cover", Source: sourcePath, Path: "/dst", LimitBytes: 1 << 20, Meter: quota.MeterAccounted, UserID: 42})
	storeFolderQuota(quota.FolderQuota{ID: "nested", Source: sourcePath, Path: "/dst/sub", LimitBytes: 1 << 20, Meter: quota.MeterAccounted, UserID: 42})
	storeFolderQuota(quota.FolderQuota{ID: "idx", Source: sourcePath, Path: "/dst/idx", LimitBytes: 1 << 20, Meter: quota.MeterIndexSize, UserID: 42})
	storeFolderQuota(quota.FolderQuota{ID: "other-user", Source: sourcePath, Path: "/dst/other", LimitBytes: 1 << 20, Meter: quota.MeterAccounted, UserID: 99})
	storeFolderQuota(quota.FolderQuota{ID: "elsewhere", Source: sourcePath, Path: "/unrelated", LimitBytes: 1 << 20, Meter: quota.MeterAccounted, UserID: 42})

	principal := &users.User{ID: 42}
	got := NestedDestinationQuotas(principal, "src", sourcePath, "/dst/")
	ids := map[string]bool{}
	for _, fq := range got {
		ids[fq.ID] = true
	}
	if !ids["nested"] || len(ids) != 1 {
		t.Fatalf("NestedDestinationQuotas ids=%v want only {nested} (cover at destIndexPath is handled by covering builders)", ids)
	}

	// Remove covering quota so only the nested quota remains: copy and
	// outside-move must charge; in-root move already under /dst/sub must not.
	delete(folderQuotasByID, "cover")
	if !CopyMoveNeedsDestinationCharge(principal, "src", "src", sourcePath, "/outside/item", "/dst/", "copy", "", 0) {
		t.Fatal("copy into folder with nested accounted quota must need destination charge")
	}
	if !CopyMoveNeedsDestinationCharge(principal, "src", "src", sourcePath, "/outside/item", "/dst/", "move", "", 0) {
		t.Fatal("move from outside into folder with nested accounted quota must need destination charge")
	}
	if CopyMoveNeedsDestinationCharge(principal, "src", "src", sourcePath, "/dst/sub/a", "/dst/", "move", "", 0) {
		t.Fatal("in-root move whose source already sits under the nested quota root must not charge")
	}
}
