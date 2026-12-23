// Package trash keeps deleted items restorable.
//
// Each user scope on a source with trash enabled has its own trash folder:
//
//	<scope>/.trash/<id>/info.json       what was deleted, from where, by whom and when
//	<scope>/.trash/<id>/data/<name>     the item itself
//
// Items are stored with the original path relative to the scope, so a trash stays valid
// when the scope folder is renamed. This package only deals with storage: callers must
// authorize every operation against the access rules of an entry's original path.
package trash

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/go-logger/logger"
)

const (
	infoFile = "info.json"
	dataDir  = "data"
)

var (
	ErrDisabled      = errors.New("trash is not enabled for this source")
	ErrNotFound      = errors.New("item not found in trash")
	ErrParentMissing = errors.New("the original folder no longer exists")
	ErrExists        = errors.New("an item already exists at the original location")
)

// recordScope records that a scope holds trashed items.
var recordScope = state.AddTrashScope

// SetScopeRecorderForTesting replaces how trash scopes are recorded and returns a
// function that restores the original.
func SetScopeRecorderForTesting(record func(sourcePath, scope string) error) (restore func()) {
	old := recordScope
	recordScope = record
	return func() { recordScope = old }
}

// Entry describes one trashed item.
type Entry struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"` // original path, relative to the user's scope
	IsDir     bool      `json:"isDir"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deletedAt"`
	DeletedBy string    `json:"deletedBy,omitempty"`

	// Path with symlinked parents resolved, as of the deletion. Not for clients.
	resolvedPath string
}

// entryInfo is the content of an entry's info file.
type entryInfo struct {
	Entry
	ResolvedPath string `json:"resolvedPath,omitempty"`
}

// Trash is the trash folder of one user scope.
type Trash struct {
	idx   *indexing.Index
	scope string
	dir   string // real path of the trash folder, which may not exist yet

	resolvedScope string // index path of the scope with symlinks resolved
}

// Enabled reports whether deletes on a source go to the trash.
func Enabled(source string) bool {
	idx := indexing.GetIndex(source)
	return idx != nil && idx.Config.Trash.Enabled
}

// Open returns the trash for a user scope. Nothing is created on disk until Put.
func Open(source, scope string) (*Trash, error) {
	idx := indexing.GetIndex(source)
	if idx == nil {
		return nil, fmt.Errorf("could not get index: %v", source)
	}
	if !idx.Config.Trash.Enabled {
		return nil, ErrDisabled
	}
	dir, err := idx.GetRealPathForRemoval(scope, utils.JoinScopedIndexPath(scope, utils.TrashDirName))
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(idx.Path)
	if err != nil {
		return nil, err
	}
	resolvedScope, err := filepath.Rel(root, filepath.Dir(dir))
	if err != nil {
		return nil, err
	}
	return &Trash{idx: idx, scope: scope, dir: dir, resolvedScope: "/" + filepath.ToSlash(resolvedScope)}, nil
}

// OriginalIndexPath returns the source-relative index path an entry was deleted from.
func (t *Trash) OriginalIndexPath(e Entry) string {
	return utils.JoinScopedIndexPath(t.scope, e.Path)
}

// ResolvedIndexPath is OriginalIndexPath with symlinks resolved as they were when the entry
// was deleted. Access rules can be stored under either path. Looking the symlinks up again
// would not do: they may be gone by now.
func (t *Trash) ResolvedIndexPath(e Entry) string {
	return path.Join(t.resolvedScope, e.resolvedPath)
}

// DataIndexPath returns the source-relative index path an entry's item is stored at.
func (t *Trash) DataIndexPath(e Entry) string {
	return utils.JoinScopedIndexPath(t.scope, path.Join(utils.TrashDirName, e.ID, dataDir, e.Name))
}

// DataRealPath returns the real path an entry's item is stored at.
func (t *Trash) DataRealPath(e Entry) string {
	return filepath.Join(t.dir, e.ID, dataDir, e.Name)
}

// Put moves the item at indexPath into the trash. boundIndexPath limits path resolution
// as in files.DeleteFiles. The item is never deleted: any failure leaves it in place.
func (t *Trash) Put(boundIndexPath, indexPath string, isDir bool, size int64, deletedBy string) error {
	relPath, ok := t.relative(indexPath)
	if !ok {
		return fmt.Errorf("cannot move %s to the trash of %s", indexPath, t.scope)
	}
	// The scope is recorded before anything is moved, so that cleanup still finds the
	// item if the server stops right after it and the scope has no user left.
	if err := recordScope(t.idx.Path, t.scope); err != nil {
		return fmt.Errorf("could not record the trash location: %w", err)
	}
	if err := t.ensureDir(); err != nil {
		return err
	}
	suffix, err := utils.RandomHex(4)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	entry := entryInfo{Entry: Entry{
		ID:        now.Format("20060102T150405") + "-" + suffix,
		Name:      path.Base(relPath),
		Path:      relPath,
		IsDir:     isDir,
		Size:      size,
		DeletedAt: now,
		DeletedBy: deletedBy,
	}}

	entryDir := filepath.Join(t.dir, entry.ID)
	if err = os.Mkdir(entryDir, fileutils.EffectiveDirPerm()); err != nil {
		return err
	}
	stored := false
	err = files.RemoveEntry(t.idx.Name, boundIndexPath, indexPath, isDir, func(realPath string) (storeErr error) {
		stored, storeErr = t.store(entry, realPath)
		return storeErr
	})
	if !stored {
		_ = os.RemoveAll(entryDir)
		return err
	}
	if err != nil {
		// The item is in the trash but part of it may still be at its source.
		return fmt.Errorf("moved %s to trash entry %s, but could not fully remove it: %w", relPath, entry.ID, err)
	}
	return nil
}

// store fills the folder of a new entry with its info and the item at realPath. stored is
// true with an error when the item is in the trash but could not be fully removed.
func (t *Trash) store(entry entryInfo, realPath string) (stored bool, err error) {
	resolved, err := filepath.Rel(filepath.Dir(t.dir), realPath)
	if err != nil {
		return false, err
	}
	entry.ResolvedPath = "/" + filepath.ToSlash(resolved)
	info, err := json.Marshal(entry)
	if err != nil {
		return false, err
	}
	// The info is written first so that an interrupted move can still be traced back.
	entryDir := filepath.Join(t.dir, entry.ID)
	if err = os.WriteFile(filepath.Join(entryDir, infoFile), info, fileutils.EffectiveFilePerm()); err != nil {
		return false, err
	}
	if err = os.Mkdir(filepath.Join(entryDir, dataDir), fileutils.EffectiveDirPerm()); err != nil {
		return false, err
	}
	return fileutils.RelocateFile(realPath, t.DataRealPath(entry.Entry))
}

// List returns the trashed items, most recently deleted first.
func (t *Trash) List() ([]Entry, error) {
	entries, err := t.readAll()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(entries, func(e Entry) bool { return !t.hasData(e) }), nil
}

// Get returns a single trashed item.
func (t *Trash) Get(id string) (Entry, error) {
	entry, err := t.read(id)
	if err != nil || !t.hasData(entry) {
		return Entry{}, ErrNotFound
	}
	return entry, nil
}

// RestoreTarget resolves the real path an entry would be restored to. It fails with
// ErrExists when something is there, and with ErrParentMissing when the folder it was
// deleted from is gone, unless createParents is set.
func (t *Trash) RestoreTarget(e Entry, createParents bool) (string, error) {
	target, err := t.idx.GetRealPathForRemoval(t.scope, t.OriginalIndexPath(e))
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(target); err == nil {
		return "", ErrExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if !createParents && !utils.CheckPathExists(filepath.Dir(target)) {
		return "", ErrParentMissing
	}
	return target, nil
}

// Restore moves an entry to target, as returned by RestoreTarget, creating missing parents.
func (t *Trash) Restore(e Entry, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), fileutils.EffectiveDirPerm()); err != nil {
		return err
	}
	complete, err := fileutils.RelocateFile(t.DataRealPath(e), target)
	if !complete {
		if errors.Is(err, os.ErrExist) {
			return ErrExists
		}
		return err
	}
	if err := t.Remove(e.ID); err != nil {
		logger.Warningf("restored %s but could not clean up its trash entry: %v", target, err)
	}
	t.refreshRestored(target, e.IsDir)
	return nil
}

// Remove permanently deletes an entry.
func (t *Trash) Remove(id string) error {
	if !utils.IsTrashID(id) || !t.exists() {
		return ErrNotFound
	}
	return os.RemoveAll(filepath.Join(t.dir, id))
}

// RemoveExpired permanently deletes entries that were trashed before cutoff, and reports how
// many were deleted and how many are left.
func (t *Trash) RemoveExpired(cutoff time.Time) (removed, left int, err error) {
	entries, err := t.readAll()
	if err != nil {
		return 0, 0, err
	}
	var errs []error
	for _, e := range entries {
		if !e.DeletedAt.Before(cutoff) {
			continue
		}
		if err := t.Remove(e.ID); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, len(entries) - removed, errors.Join(errs...)
}

// refreshRestored indexes a restored item, then its parent, whose totals depend on it.
func (t *Trash) refreshRestored(target string, isDir bool) {
	refresh := func(realPath string, recursive bool) {
		if err := files.RefreshIndex(t.idx.Name, realPath, true, recursive); err != nil {
			logger.Errorf("failed to refresh %s after restore: %v", realPath, err)
		}
	}
	if !isDir {
		refresh(filepath.Dir(target), false)
		return
	}
	// A large tree takes a while to index, so do not hold up the caller.
	go func() {
		refresh(target, true)
		refresh(filepath.Dir(target), false)
	}()
}

// relative returns indexPath relative to the scope. Items outside the scope, the scope
// itself and the trash folder cannot be trashed.
func (t *Trash) relative(indexPath string) (string, bool) {
	full := utils.JoinScopedIndexPath("/", indexPath)
	scope := strings.TrimSuffix(utils.JoinScopedIndexPath("/", t.scope), "/")
	rel, ok := strings.CutPrefix(full, scope+"/")
	if !ok || rel == "" || utils.IsTrashPath(rel) {
		return "", false
	}
	return "/" + rel, true
}

// exists reports whether the trash folder is a real directory. A symlink is refused so
// that it cannot redirect the trash to another part of the filesystem.
func (t *Trash) exists() bool {
	info, err := os.Lstat(t.dir)
	return err == nil && info.IsDir()
}

func (t *Trash) ensureDir() error {
	if err := os.Mkdir(t.dir, fileutils.EffectiveDirPerm()); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("could not create the trash folder: %w", err)
	}
	if !t.exists() {
		return fmt.Errorf("%s exists but is not a folder", utils.TrashDirName)
	}
	return nil
}

func (t *Trash) readAll() ([]Entry, error) {
	entries := []Entry{}
	if !t.exists() {
		return entries, nil
	}
	dirEntries, err := os.ReadDir(t.dir)
	if err != nil {
		return nil, err
	}
	for _, dirEntry := range dirEntries {
		entry, err := t.read(dirEntry.Name())
		if err != nil {
			logger.Debugf("ignoring %s in trash: %v", dirEntry.Name(), err)
			continue
		}
		entries = append(entries, entry)
	}
	slices.SortStableFunc(entries, func(a, b Entry) int { return b.DeletedAt.Compare(a.DeletedAt) })
	return entries, nil
}

// read loads an entry's info. The folder may predate enabling the trash, so its content
// is not trusted to be well-formed.
func (t *Trash) read(id string) (Entry, error) {
	if !utils.IsTrashID(id) || !t.exists() {
		return Entry{}, ErrNotFound
	}
	entryDir := filepath.Join(t.dir, id)
	if info, err := os.Lstat(entryDir); err != nil || !info.IsDir() {
		return Entry{}, ErrNotFound
	}
	data, err := os.ReadFile(filepath.Join(entryDir, infoFile))
	if err != nil {
		return Entry{}, err
	}
	var info entryInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return Entry{}, err
	}
	entry := info.Entry
	relPath, ok := t.relative(utils.JoinScopedIndexPath(t.scope, entry.Path))
	if !ok || relPath != entry.Path || entry.Name != path.Base(relPath) {
		return Entry{}, fmt.Errorf("invalid trash info for %s", id)
	}
	// The checks above only know "/". Windows has more ways to leave a folder. A negative
	// size would lower quota usage on restore.
	if !isPlainPath(relPath) || entry.Size < 0 {
		return Entry{}, fmt.Errorf("invalid trash info for %s", id)
	}
	entry.ID = id
	entry.resolvedPath = info.ResolvedPath
	if entry.resolvedPath == "" {
		entry.resolvedPath = relPath
	}
	return entry, nil
}

// isPlainPath reports whether every segment of a "/" separated path is a plain name on this
// system, without other separators, volume names or alternate data streams.
func isPlainPath(relPath string) bool {
	for segment := range strings.SplitSeq(strings.TrimPrefix(relPath, "/"), "/") {
		if !filepath.IsLocal(segment) || filepath.Base(segment) != segment {
			return false
		}
	}
	return true
}

func (t *Trash) hasData(e Entry) bool {
	if info, err := os.Lstat(filepath.Join(t.dir, e.ID, dataDir)); err != nil || !info.IsDir() {
		return false
	}
	_, err := os.Lstat(t.DataRealPath(e))
	return err == nil
}
