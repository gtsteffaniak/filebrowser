package indexing

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestRefreshDirectoryUpdatesFolderSizeWhenMetadataPersistFails(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}

	db, _, err := dbsql.NewIndexDB("folder_size_test", "OFF", 1000, 32, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	idx := &Index{
		Source: settings.Source{
			Name: "test",
			Path: root,
			Config: settings.SourceConfig{
				UseLogicalSize: true,
			},
		},
		db:                  db,
		scanUpdatedPaths:    make(map[string]bool),
		folderSizes:         make(map[string]uint64),
		folderSizesUnsynced: make(map[string]struct{}),
	}

	if err := idx.RefreshDirectory("/", true); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/dir"); !ok || size != 20 {
		t.Fatalf("initial folder size: got %d ok=%v, want 20", size, ok)
	}
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { SetTestBulkInsertHook(nil) })
	SetTestBulkInsertHook(func(_ string, items []*iteminfo.FileInfo) error {
		for _, item := range items {
			if item.Path == "/dir/" {
				return errors.New("injected metadata write failure")
			}
		}
		return nil
	})
	if err := idx.RefreshDirectory("/dir/", false); err == nil {
		t.Fatal("expected metadata persistence error")
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/dir"); !ok || size != 10 {
		t.Fatalf("folder size not updated despite metadata failure: got %d ok=%v, want 10", size, ok)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/"); !ok || size != 10 {
		t.Fatalf("parent folder size not propagated: got %d ok=%v, want 10", size, ok)
	}

	SetTestBulkInsertHook(nil)
	if err := idx.RefreshDirectory("/dir/", false); err != nil {
		t.Fatalf("retry refresh: %v", err)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/dir"); !ok || size != 10 {
		t.Fatalf("folder size after retry: got %d ok=%v, want 10", size, ok)
	}
}
