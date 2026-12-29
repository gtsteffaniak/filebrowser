package web

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
)
func TestFileInfo_SidecarSetsHasLyrics(t *testing.T) {
	root, user := setupSubtitlesHTTPTest(t)
	mp3 := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 256)...)
	for name, body := range map[string][]byte{"song.mp3": mp3, "song.lrc": []byte("[00:01.00]hello")} {
		if err := os.WriteFile(filepath.Join(root, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hasLyrics := func() bool {
		info, err := files.FileInfoFaster(utils.FileOptions{Source: "Downloads", Path: "/song.mp3", FollowSymlinks: true, Expand: true, Metadata: true}, user)
		if err != nil || info.Metadata == nil {
			t.Fatalf("no metadata: %v", err)
		}
		return info.Metadata.HasLyrics
	}
	if !hasLyrics() {
		t.Fatal("sidecar did not set HasLyrics")
	}
	if err := state.DenyUser(root, utils.IndexPathFromNormalized("/song.lrc", false), "admin"); err != nil {
		t.Fatal(err)
	}
	if hasLyrics() {
		t.Fatal("denied sidecar set HasLyrics")
	}
}
