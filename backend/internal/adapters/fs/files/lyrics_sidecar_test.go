package files

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type sidecarGate struct {
	AccessGate
	store *access.Storage
}

func (g sidecarGate) AccessPermittedAtRealPath(idx *indexing.Index, username, realPath string, isDir bool) bool {
	return g.store.PermittedAtRealPath(idx, username, realPath, isDir)
}

func TestSidecarFilterSymlinkedDir(t *testing.T) {
	root := t.TempDir()
	realDir, alias := filepath.Join(root, "real"), filepath.Join(root, "alias")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, alias); err != nil {
		t.Skipf("symlinks required: %v", err)
	}
	for name, body := range map[string]string{"song.mp3": "x", "song.yaml": "denied", "song.lrc": "allowed"} {
		if err := os.WriteFile(filepath.Join(realDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: {Path: root}}
	store := access.NewStorage(nil)
	if err := store.DenyUser(root, utils.IndexPathFromNormalized("/alias/song.yaml", false), "user"); err != nil {
		t.Fatal(err)
	}
	previous := defaultService
	SetDefault(&Service{access: sidecarGate{store: store}})
	t.Cleanup(func() { SetDefault(previous) })

	idx := &indexing.Index{Source: settings.Source{Path: root}}
	opts := utils.FileOptions{Username: "user", SidecarDir: alias}
	text, format, err := ExtractLyrics(filepath.Join(realDir, "song.mp3"), idx, opts)
	if err != nil || format != "lrc" || text != "allowed" {
		t.Fatalf("got %q (%q), err %v", text, format, err)
	}
}

func TestLyricsSidecarSymlinkIsRejected(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	song, sidecar := filepath.Join(root, "song.mp3"), filepath.Join(root, "song.lrc")
	denied := filepath.Join(root, "denied.txt")
	external := filepath.Join(outside, "external.txt")
	for _, path := range []string{song, denied, external} {
		if err := os.WriteFile(path, []byte("SECRET"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: {Path: root}}
	store := access.NewStorage(nil)
	if err := store.DenyUser(root, utils.IndexPathFromNormalized("/denied.txt", false), "user"); err != nil {
		t.Fatal(err)
	}
	previous := defaultService
	SetDefault(&Service{access: sidecarGate{store: store}})
	t.Cleanup(func() { SetDefault(previous) })

	idx := &indexing.Index{Source: settings.Source{Path: root}}
	opts := utils.FileOptions{Username: "user", SidecarDir: root}
	for _, target := range []string{denied, external} {
		_ = os.Remove(sidecar)
		if err := os.Symlink(target, sidecar); err != nil {
			t.Skipf("symlinks required: %v", err)
		}
		if SidecarAllowed(idx, opts, sidecar) {
			t.Fatalf("symlink to %s allowed", target)
		}
		if text, _, _ := ExtractLyrics(song, idx, opts); text != "" {
			t.Fatalf("symlink to %s returned %q", target, text)
		}
	}
}
