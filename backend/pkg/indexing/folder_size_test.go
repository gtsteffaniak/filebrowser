package indexing

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	ierrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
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

func newFolderSizeTestIndex(t *testing.T, root string, cfg settings.SourceConfig) *Index {
	t.Helper()
	db, _, err := dbsql.NewIndexDB("folder_size_test", "OFF", 1000, 32, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if cfg.UseLogicalSize == false {
		cfg.UseLogicalSize = true
	}
	return &Index{
		Source:              settings.Source{Name: "test", Path: root, Config: cfg},
		db:                  db,
		scanUpdatedPaths:    make(map[string]bool),
		folderSizes:         make(map[string]uint64),
		folderSizesUnsynced: make(map[string]struct{}),
	}
}

func TestRefreshDirectoryPropagatesMetadataPersistFromRecursiveChild(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "parent", "child")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(child, "file.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := newFolderSizeTestIndex(t, root, settings.SourceConfig{})

	t.Cleanup(func() { SetTestBulkInsertHook(nil) })
	SetTestBulkInsertHook(func(_ string, items []*iteminfo.FileInfo) error {
		for _, item := range items {
			if item.Path == "/parent/child/" {
				return errors.New("injected child metadata failure")
			}
		}
		return nil
	})
	err := idx.RefreshDirectory("/", true)
	if !errors.Is(err, ErrMetadataPersist) {
		t.Fatalf("expected ErrMetadataPersist from recursive refresh, got %v", err)
	}
}

func TestRefreshDirectorySkipsEmptyChildWithoutPropagatingMetadataError(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "parent", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "parent", "file.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := newFolderSizeTestIndex(t, root, settings.SourceConfig{
		ResolvedRules: settings.ResolvedRulesConfig{IgnoreAllZeroSizeFolders: true},
	})
	if err := idx.RefreshDirectory("/parent/", true); err != nil {
		t.Fatalf("empty child must be skipped without failing recursive refresh: %v", err)
	}
}

func TestEmptyFolderExcludedUpdatesZeroSizeAndAncestors(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "empty")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "only.txt")
	if err := os.WriteFile(file, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := newFolderSizeTestIndex(t, root, settings.SourceConfig{
		ResolvedRules: settings.ResolvedRulesConfig{IgnoreAllZeroSizeFolders: true},
	})
	if err := idx.RefreshDirectory("/", true); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/empty"); !ok || size != 10 {
		t.Fatalf("initial /empty size=%d ok=%v, want 10", size, ok)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	err := idx.RefreshDirectory("/empty/", false)
	if !errors.Is(err, ErrEmptyFolderExcluded) || !errors.Is(err, ierrors.ErrNotIndexed) {
		t.Fatalf("expected ErrEmptyFolderExcluded wrapping ErrNotIndexed, got %v", err)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/empty"); !ok || size != 0 {
		t.Fatalf("empty /empty size=%d ok=%v, want 0", size, ok)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/"); !ok || size != 0 {
		t.Fatalf("empty ancestor / size=%d ok=%v, want 0", size, ok)
	}

	idx.SetFolderSize("/empty/", 7)
	idx.RecalculateFolderSize("/empty/")
	if size, ok := idx.GetFolderSizeForIndexPath("/empty"); !ok || size != 0 {
		t.Fatalf("recalculated /empty size=%d ok=%v, want 0", size, ok)
	}
}

func TestNonEmptyExcludedErrorsDoNotZeroFolderSize(t *testing.T) {
	root := t.TempDir()
	hidden := filepath.Join(root, ".secret")
	if err := os.MkdirAll(hidden, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hidden, "file.txt"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := newFolderSizeTestIndex(t, root, settings.SourceConfig{
		ResolvedRules: settings.ResolvedRulesConfig{IgnoreAllHidden: true, IgnoreAllZeroSizeFolders: true},
	})
	idx.SetFolderSize("/.secret/", 9)
	err := idx.RefreshDirectory("/.secret/", false)
	if err == nil || !errors.Is(err, ierrors.ErrNotIndexed) || errors.Is(err, ErrEmptyFolderExcluded) {
		t.Fatalf("expected plain ErrNotIndexed for hidden folder, got %v", err)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/.secret"); !ok || size != 9 {
		t.Fatalf("hidden folder size changed to %d ok=%v, want 9", size, ok)
	}

	idx.SetFolderSize("/missing/", 9)
	idx.RecalculateFolderSize("/missing/")
	if size, ok := idx.GetFolderSizeForIndexPath("/missing"); !ok || size != 9 {
		t.Fatalf("missing folder size changed to %d ok=%v, want 9", size, ok)
	}
}

func TestRefreshDirectoryProcessesSiblingsAfterChildPersistenceError(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("12345"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idx := newFolderSizeTestIndex(t, root, settings.SourceConfig{})
	t.Cleanup(func() { SetTestBulkInsertHook(nil) })
	var attempted []string
	SetTestBulkInsertHook(func(_ string, items []*iteminfo.FileInfo) error {
		for _, item := range items {
			switch item.Path {
			case "/a/", "/b/", "/c/", "/":
				attempted = append(attempted, item.Path)
				if item.Path == "/a/" || item.Path == "/c/" {
					return errors.New("injected child metadata failure")
				}
			}
		}
		return nil
	})
	err := idx.RefreshDirectory("/", true)
	if !errors.Is(err, ErrMetadataPersist) {
		t.Fatalf("expected ErrMetadataPersist, got %v", err)
	}
	for _, want := range []string{"/a/", "/b/", "/c/"} {
		if !slices.Contains(attempted, want) {
			t.Fatalf("sibling %s was not processed (attempted=%v)", want, attempted)
		}
	}
	if slices.Contains(attempted, "/") {
		t.Fatalf("parent metadata must not be written after child persistence error: %v", attempted)
	}
	if size, ok := idx.GetFolderSizeForIndexPath("/b"); !ok || size != 5 {
		t.Fatalf("sibling /b size=%d ok=%v, want 5", size, ok)
	}
}
