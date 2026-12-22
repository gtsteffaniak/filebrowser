//go:build !windows

package indexing

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// A named pipe without a writer, as in a container image layer's /dev, must not
// stall the scan of the folder it is in.
func TestGetDirInfoCoreWithNamedPipe(t *testing.T) {
	if indexDB == nil {
		var err error
		indexDB, _, err = dbsql.NewIndexDB("test_named_pipe", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
	}
	root := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(root, "initctl"), 0o600); err != nil {
		t.Skipf("cannot create a named pipe: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := &Index{
		Source: settings.Source{
			Name:   "test_named_pipe",
			Path:   root,
			Config: settings.SourceConfig{UseLogicalSize: true},
		},
		db:                  indexDB,
		scanUpdatedPaths:    make(map[string]bool),
		folderSizes:         make(map[string]uint64),
		folderSizesUnsynced: make(map[string]struct{}),
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	stat, err := dir.Stat()
	if err != nil {
		t.Fatal(err)
	}

	types := make(chan map[string]string, 1)
	go func() {
		got := map[string]string{}
		if info, _, err := idx.GetDirInfoCore(dir, stat, "/", Options{ShowHidden: true}, nil); err != nil {
			t.Errorf("GetDirInfoCore: %v", err)
		} else {
			for _, f := range info.Files {
				got[f.Name] = f.Type
			}
		}
		types <- got
	}()
	select {
	case got := <-types:
		if got["initctl"] != "blob" || got["notes.txt"] == "" {
			t.Fatalf("unexpected file types: %v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocked on a named pipe")
	}
}
