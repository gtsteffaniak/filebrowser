package web

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
)

// A depth-one PROPFIND only needs Stat on child directories. Read metadata
// in bulk from the open parent, retaining only names in the filtered listing.
// Links, missing or unreadable entries and failed scans use the normal per-path checks.
func (ff *filteredFile) snapshotDirectories(folders []iteminfo.ItemInfo) {
	fs := ff.fs
	idx := indexing.GetIndex(fs.source)
	if idx == nil {
		return
	}
	scope, err := fs.user.GetScopeForSourceName(fs.source)
	if err != nil {
		return
	}
	parent, err := idx.GetRealPathForMutation(scope, utils.JoinScopedIndexPath(scope, strings.TrimPrefix(ff.requestPath, "/")))
	if err != nil {
		return
	}
	entries, err := ff.File.Readdir(0)
	if err != nil {
		return
	}
	dirs := make(map[string]os.FileInfo, len(folders))
	for _, entry := range entries {
		if entry.Mode().Type() == os.ModeDir {
			dirs[entry.Name()] = entry
		}
	}
	fs.listingDirs = make(map[string]os.FileInfo, len(folders))
	for _, folder := range folders {
		info := dirs[folder.Name]
		realPath := filepath.Join(parent, folder.Name)
		if info == nil || !state.AccessPermittedAtRealPath(idx, fs.user.Username, realPath, true) {
			continue
		}
		// The parent's metadata does not show whether the server can read the child.
		dir, err := os.Open(realPath)
		if err != nil {
			continue
		}
		_ = dir.Close()
		fs.listingDirs[path.Join(ff.requestPath, folder.Name)] = info
	}
}

// Property lookups never grant access to a child's contents.
type directoryProperties struct{ info os.FileInfo }

func (d directoryProperties) Stat() (os.FileInfo, error)       { return d.info, nil }
func (directoryProperties) Close() error                       { return nil }
func (directoryProperties) Read([]byte) (int, error)           { return 0, os.ErrPermission }
func (directoryProperties) Write([]byte) (int, error)          { return 0, os.ErrPermission }
func (directoryProperties) Seek(int64, int) (int64, error)     { return 0, os.ErrPermission }
func (directoryProperties) Readdir(int) ([]os.FileInfo, error) { return nil, os.ErrPermission }
