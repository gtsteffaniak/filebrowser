//go:build windows

package indexing

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
)

func TestJunctionListing(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(root, "junction"), target).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	listing, err := symlinkTestIndex(root).GetFileInfo(FileInfoRequest{IndexPath: "/", FollowSymlinks: true, Expand: true, SkipExtendedAttrs: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range listing.Folders {
		if folder.Name == "junction" {
			return
		}
	}
	t.Fatal("junction missing from folders")
}

func TestNonLinkIrregularEntry(t *testing.T) {
	if iteminfo.IsFollowableLink(t.TempDir(), os.ModeIrregular) {
		t.Fatal("followed an irregular entry without a link reparse tag")
	}
}
