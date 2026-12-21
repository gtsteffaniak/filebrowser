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
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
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

	idPattern = regexp.MustCompile(`^\d{8}T\d{6}-[0-9a-f]{8}$`)
)

// Entry describes one trashed item.
type Entry struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"` // original path, relative to the user's scope
	IsDir     bool      `json:"isDir"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deletedAt"`
	DeletedBy string    `json:"deletedBy,omitempty"`
}

// Trash is the trash folder of one user scope.
type Trash struct {
	idx   *indexing.Index
	scope string
	dir   string // real path of the trash folder, which may not exist yet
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
	return &Trash{idx: idx, scope: scope, dir: dir}, nil
}

// OriginalIndexPath returns the source-relative index path an entry was deleted from.
func (t *Trash) OriginalIndexPath(e Entry) string {
	return utils.JoinScopedIndexPath(t.scope, e.Path)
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
	if err := t.ensureDir(); err != nil {
		return err
	}
	suffix, err := utils.RandomHex(4)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	entry := Entry{
		ID:        now.Format("20060102T150405") + "-" + suffix,
		Name:      path.Base(relPath),
		Path:      relPath,
		IsDir:     isDir,
		Size:      size,
		DeletedAt: now,
		DeletedBy: deletedBy,
	}
	info, err := json.Marshal(entry)
	if err != nil {
		return err
	}

	entryDir := filepath.Join(t.dir, entry.ID)
	if err := os.Mkdir(entryDir, fileutils.EffectiveDirPerm()); err != nil {
		return err
	}
	stored := false
	defer func() {
		if !stored {
			_ = os.RemoveAll(entryDir)
		}
	}()
	// The info is written first so that an interrupted move can still be traced back.
	if err := os.WriteFile(filepath.Join(entryDir, infoFile), info, fileutils.EffectiveFilePerm()); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(entryDir, dataDir), fileutils.EffectiveDirPerm()); err != nil {
		return err
	}
	return files.RemoveEntry(t.idx.Name, boundIndexPath, indexPath, isDir, func(realPath string) error {
		var moveErr error
		stored, moveErr = fileutils.RelocateFile(realPath, t.DataRealPath(entry))
		return moveErr
	})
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
	if !idPattern.MatchString(id) || !t.exists() {
		return ErrNotFound
	}
	return os.RemoveAll(filepath.Join(t.dir, id))
}

// RemoveExpired permanently deletes entries that were trashed before cutoff.
func (t *Trash) RemoveExpired(cutoff time.Time) (removed int, err error) {
	entries, err := t.readAll()
	if err != nil {
		return 0, err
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
	return removed, errors.Join(errs...)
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
	if !idPattern.MatchString(id) || !t.exists() {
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
	var entry Entry
	if err := json.Unmarshal(data, &entry); err != nil {
		return Entry{}, err
	}
	relPath, ok := t.relative(utils.JoinScopedIndexPath(t.scope, entry.Path))
	if !ok || relPath != entry.Path || entry.Name != path.Base(relPath) {
		return Entry{}, fmt.Errorf("invalid trash info for %s", id)
	}
	entry.ID = id
	return entry, nil
}

func (t *Trash) hasData(e Entry) bool {
	if info, err := os.Lstat(filepath.Join(t.dir, e.ID, dataDir)); err != nil || !info.IsDir() {
		return false
	}
	_, err := os.Lstat(t.DataRealPath(e))
	return err == nil
}
