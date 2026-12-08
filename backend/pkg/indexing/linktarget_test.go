package indexing

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
)

func TestResolveSymlinksContainedRejectsOutOfRootLink(t *testing.T) {
	base := t.TempDir()
	sourceRoot := filepath.Join(base, "source")
	insideSubdir := filepath.Join(sourceRoot, "subdir")
	outsideDir := filepath.Join(base, "outside")

	if err := os.MkdirAll(insideSubdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}

	insideLink := filepath.Join(sourceRoot, "inside_link")
	if err := os.Symlink(insideSubdir, insideLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	outsideLink := filepath.Join(sourceRoot, "outside_link")
	if err := os.Symlink(outsideDir, outsideLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	idx := symlinkTestIndex(sourceRoot)

	if _, err := idx.resolveSymlinksContained(outsideLink, "/"); !errors.Is(err, liberrors.ErrPathEscapesScope) {
		t.Fatalf("expected ErrPathEscapesScope for out-of-root link, got %v", err)
	}

	got, err := idx.resolveSymlinksContained(insideLink, "/")
	if err != nil {
		t.Fatalf("expected in-root link to resolve, got error: %v", err)
	}
	want, _, err := iteminfo.ResolveSymlinks(insideSubdir)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("resolveSymlinksContained(%q) = %q, want %q", insideLink, got, want)
	}
}
