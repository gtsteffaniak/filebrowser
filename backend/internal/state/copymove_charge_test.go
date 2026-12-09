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

	if CopyMoveNeedsDestinationCharge(principal, sourceName, sourcePath, "/box/a", "/box/b", "move", "", 0, 0) {
		t.Fatal("rename within folder quota root should not charge destination")
	}
	if !CopyMoveNeedsDestinationCharge(principal, sourceName, sourcePath, "/outside/x", "/box/y", "move", "", 0, 0) {
		t.Fatal("move into folder quota from outside should charge destination")
	}
	if !CopyMoveNeedsDestinationCharge(principal, sourceName, sourcePath, "/outside/x", "/box/y", "copy", "", 0, 0) {
		t.Fatal("copy into folder quota should charge destination")
	}
	if CopyMoveNeedsDestinationCharge(nil, sourceName, sourcePath, "/outside/x", "/box/y", "move", "", 0, 0) {
		t.Fatal("nil principal should not charge")
	}
}