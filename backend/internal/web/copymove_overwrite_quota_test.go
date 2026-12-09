package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	databasequota "github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// Overwrite credit must not decide whether an un-rolled-up source needs sizing. These tests copy an
// 18 KiB directory that the index has not rolled up yet over a 4-byte destination, with overwrite
// credit set, into a 12 KiB accounted quota (folder, scope or share). Before the fix the one-byte
// probe was reduced by the credit, no size was requested, no reservation was made and the copy was
// admitted.

const (
	overwriteQuotaLimit     = 12 * 1024
	overwriteQuotaSourceLen = 18 * 1024
	overwriteQuotaDestLen   = 4
)

// setupUnrolledSourceDir returns the Downloads source path and a user, with /unrolled holding an
// 18 KiB file that was created after the last index refresh so the index has no rollup for it.
func setupUnrolledSourceDir(t *testing.T) (string, users.User) {
	t.Helper()
	sourcePath := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if mkErr := os.MkdirAll(filepath.Join(sourcePath, "limited"), 0755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if refreshErr := indexing.GetIndex("Downloads").RefreshDirectory("/", true); refreshErr != nil {
		t.Fatal(refreshErr)
	}
	unrolled := filepath.Join(sourcePath, "unrolled")
	if mkErr := os.MkdirAll(unrolled, 0755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if writeErr := os.WriteFile(filepath.Join(unrolled, "large.bin"), []byte(strings.Repeat("x", overwriteQuotaSourceLen)), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if _, ok := state.IndexedPathBytes("Downloads", "/unrolled", true); ok {
		t.Fatal("test setup: /unrolled must have no index rollup")
	}
	return sourcePath, user
}

// overwriteCopyContext builds a copy of /unrolled onto an existing 4-byte destination.
func overwriteCopyContext(principal *users.User, sourcePath, sessionID string) quota.CopyMoveContext {
	return quota.CopyMoveContext{
		Principal:      principal,
		Action:         "copy",
		FromSourceName: "Downloads",
		ToSourceName:   "Downloads",
		FromSourcePath: sourcePath,
		ToSourcePath:   sourcePath,
		FromIndexPath:  "/unrolled",
		ToIndexPath:    "/limited/unrolled",
		IsSrcDir:       true,
		OverwriteBytes: overwriteQuotaDestLen,
		SessionID:      sessionID,
	}
}

// requireQuotaCode fails unless err is a quota error with the wanted code.
func requireQuotaCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("copy over quota was admitted; want %s", code)
	}
	qe, ok := quota.AsError(err)
	if !ok || qe.Code != code {
		t.Fatalf("err=%v want quota code %s", err, code)
	}
}

func TestReserveCopyMove_OverwriteUnrolledSourceFolderQuota(t *testing.T) {
	sourcePath, user := setupUnrolledSourceDir(t)
	limited, err := state.CreateFolderQuota(sourcePath, "/limited", user.ID, overwriteQuotaLimit, databasequota.MeterAccounted)
	if err != nil {
		t.Fatal(err)
	}
	ctx := overwriteCopyContext(&user, sourcePath, "overwrite-folder-unsized")
	requireQuotaCode(t, quota.ReserveCopyMove(ctx), quota.CodeUsageUnknown)

	ctx.SessionID = "overwrite-folder-sized"
	ctx.ItemLogical, ctx.ItemIndexed, ctx.HasItemSizes = overwriteQuotaSourceLen, overwriteQuotaSourceLen, true
	requireQuotaCode(t, quota.ReserveCopyMove(ctx), quota.CodeExceeded)

	// Overwrite credit still applies once the real size is known: a 12 KiB item fits only because
	// the 4-byte destination it replaces is credited, and the reservation is the net growth.
	ctx.SessionID = "overwrite-folder-fits"
	ctx.ItemLogical, ctx.ItemIndexed = overwriteQuotaLimit, overwriteQuotaLimit
	if err = quota.ReserveCopyMove(ctx); err != nil {
		t.Fatalf("net growth within quota was rejected: %v", err)
	}
	t.Cleanup(func() { state.ReleaseQuota(ctx.SessionID) })
	if _, reserved := state.GetQuotaCounterSnapshot(limited.ID); reserved != overwriteQuotaLimit-overwriteQuotaDestLen {
		t.Fatalf("reserved=%d want %d", reserved, overwriteQuotaLimit-overwriteQuotaDestLen)
	}
}

func TestReserveCopyMove_OverwriteUnrolledSourceScopeQuota(t *testing.T) {
	sourcePath, user := setupUnrolledSourceDir(t)
	principal := user
	principal.BackendScopes = []users.BackendScope{{
		Path:  sourcePath,
		Scope: "/limited",
		Quota: &users.ScopeQuota{ID: "overwrite-scope-quota", LimitBytes: overwriteQuotaLimit, Meter: databasequota.MeterAccounted},
	}}
	ctx := overwriteCopyContext(&principal, sourcePath, "overwrite-scope-unsized")
	requireQuotaCode(t, quota.ReserveCopyMove(ctx), quota.CodeUsageUnknown)

	ctx.SessionID = "overwrite-scope-sized"
	ctx.ItemLogical, ctx.ItemIndexed, ctx.HasItemSizes = overwriteQuotaSourceLen, overwriteQuotaSourceLen, true
	requireQuotaCode(t, quota.ReserveCopyMove(ctx), quota.CodeExceeded)
}

func TestReserveCopyMove_OverwriteUnrolledSourceShareQuota(t *testing.T) {
	sourcePath, user := setupUnrolledSourceDir(t)
	ctx := overwriteCopyContext(&user, sourcePath, "overwrite-share-unsized")
	ctx.ShareHash = "overwrite-share-hash"
	ctx.ShareLimitBytes = overwriteQuotaLimit
	requireQuotaCode(t, quota.ReserveCopyMove(ctx), quota.CodeUsageUnknown)

	ctx.SessionID = "overwrite-share-sized"
	ctx.ItemLogical, ctx.ItemIndexed, ctx.HasItemSizes = overwriteQuotaSourceLen, overwriteQuotaSourceLen, true
	requireQuotaCode(t, quota.ReserveCopyMove(ctx), quota.CodeExceeded)
}

// A move whose source already lies under the folder quota root adds no bytes, so it still needs no
// sizing even when the source has no rollup and overwrite credit is set.
func TestReserveCopyMove_OverwriteInRootMoveKeepsExemption(t *testing.T) {
	sourcePath, user := setupUnrolledSourceDir(t)
	if _, err := state.CreateFolderQuota(sourcePath, "/unrolled", user.ID, overwriteQuotaLimit, databasequota.MeterAccounted); err != nil {
		t.Fatal(err)
	}
	ctx := overwriteCopyContext(&user, sourcePath, "overwrite-inroot-move")
	ctx.Action = "move"
	ctx.FromIndexPath = "/unrolled/large.bin"
	ctx.ToIndexPath = "/unrolled/renamed.bin"
	ctx.IsSrcDir = false
	if err := quota.ReserveCopyMove(ctx); err != nil {
		t.Fatalf("in-root move was refused: %v", err)
	}
}
