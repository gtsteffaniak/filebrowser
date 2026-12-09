package state

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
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

	if CopyMoveNeedsDestinationCharge(principal, sourceName, sourcePath, "/box/a", "/box/b", "move", "", 0) {
		t.Fatal("rename within folder quota root should not charge destination")
	}
	if !CopyMoveNeedsDestinationCharge(principal, sourceName, sourcePath, "/outside/x", "/box/y", "move", "", 0) {
		t.Fatal("move into folder quota from outside should charge destination")
	}
	if !CopyMoveNeedsDestinationCharge(principal, sourceName, sourcePath, "/outside/x", "/box/y", "copy", "", 0) {
		t.Fatal("copy into folder quota should charge destination")
	}
	if CopyMoveNeedsDestinationCharge(nil, sourceName, sourcePath, "/outside/x", "/box/y", "move", "", 0) {
		t.Fatal("nil principal should not charge")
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
	if !CopyMoveNeedsDestinationCharge(principal, "src", sourcePath, "/outside/x", "/scope/y", "copy", "", 0) {
		t.Fatal("copy into a scope quota should charge destination")
	}
	if CopyMoveNeedsDestinationCharge(principal, "src", sourcePath, "/scope/a", "/scope/b", "move", "", 0) {
		t.Fatal("in-scope move should not charge destination")
	}
	// A share quota charges every copy/move; without a limit it charges nothing.
	noScope := &users.User{ID: 42}
	if !CopyMoveNeedsDestinationCharge(noScope, "src", sourcePath, "/a", "/b", "move", "hash", 1024) {
		t.Fatal("share quota should charge destination")
	}
	if CopyMoveNeedsDestinationCharge(noScope, "src", sourcePath, "/a", "/b", "move", "hash", 0) {
		t.Fatal("share without a limit should not charge destination")
	}
}
