package fileutils

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"syscall"

	"github.com/gtsteffaniak/go-logger/logger"
)

var PermFile os.FileMode
var PermDir os.FileMode

const (
	ownerDirPerm   os.FileMode = 0o700
	ownerWritePerm os.FileMode = 0o200
)

func tempDirMode(srcMode os.FileMode) os.FileMode {
	return srcMode.Perm() | ownerDirPerm
}

func finalDirPerm(srcPerm os.FileMode, existed bool, origPerm os.FileMode, copyErr error) os.FileMode {
	if copyErr != nil && existed {
		return origPerm & srcPerm
	}
	return srcPerm
}

// SetFsPermissions sets create modes from Unix chmod(2)-style values (for example
// values produced by strconv.ParseUint(s, 8, 32)). setuid, setgid, and sticky
// bits must be converted for Go's os.FileMode; a plain cast from Unix octal is
// incorrect for those bits.
func SetFsPermissions(unixFileMode, unixDirMode uint32) {
	PermFile = unixModeToFileMode(unixFileMode)
	PermDir = unixModeToFileMode(unixDirMode)
}

// EffectiveDirPerm returns [PermDir] if [SetFsPermissions] was called, otherwise 0o755. On Unix,
// [os.Mkdir] with perm 0 fails with permission denied, so use this (or [PermFile]) for creates when
// the process has not set globals yet.
func EffectiveDirPerm() os.FileMode {
	if PermDir == 0 {
		return 0o755
	}
	return PermDir
}

// EffectiveFilePerm returns [PermFile] if set, otherwise 0o644.
func EffectiveFilePerm() os.FileMode {
	if PermFile == 0 {
		return 0o644
	}
	return PermFile
}

func unixModeToFileMode(u uint32) os.FileMode {
	m := os.FileMode(u & 0777)
	if u&0o4000 != 0 {
		m |= os.ModeSetuid
	}
	if u&0o2000 != 0 {
		m |= os.ModeSetgid
	}
	if u&0o1000 != 0 {
		m |= os.ModeSticky
	}
	return m
}

// removeDestinationSymlinkIfPresent deletes dest when it is a symlink so a copy or
// cross-device move replaces the link entry instead of writing through it.
func removeDestinationSymlinkIfPresent(dest string) error {
	info, err := os.Lstat(dest)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return os.Remove(dest)
	}
	return nil
}

// MoveFile moves a file from src to dst.
// By default, the rename system call is used. If src and dst are on different volumes,
// CopyFile is used as a fallback and the source is removed synchronously on success.
func MoveFile(src, dst string) error {
	if err := os.Rename(src, dst); err != nil {
		if !isCrossDeviceRenameError(err) {
			return err
		}
		if err := CopyFile(src, dst); err != nil {
			return err
		}
		return os.RemoveAll(src)
	}
	return nil
}

func preserveFileMode(path string, mode os.FileMode) error {
	return os.Chmod(path, mode.Perm())
}

// CopyFile copies a file or directory from source to dest and returns an error if any.
func CopyFile(source, dest string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return copySymlink(source, dest)
	}
	if info.IsDir() {
		return copyDirectory(source, dest)
	}
	return copySingleFile(source, dest)
}

func copySymlink(source, dest string) error {
	target, err := os.Readlink(source)
	if err != nil {
		return err
	}
	destDir := filepath.Dir(dest)
	if err = os.MkdirAll(destDir, EffectiveDirPerm()); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(destDir, ".fb-link-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpPath := filepath.Join(tmpDir, "link")
	if err := os.Symlink(target, tmpPath); err != nil {
		return err
	}
	return os.Rename(tmpPath, dest)
}

// copySingleFile handles copying a single file.
func copySingleFile(source, dest string) error {
	// Get source file info to preserve permissions
	srcInfo, err := os.Stat(source)
	if err != nil {
		return err
	}
	sourcePerms := srcInfo.Mode().Perm()

	// Open the source file.
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()

	// Create the destination directory if needed.
	err = os.MkdirAll(filepath.Dir(dest), EffectiveDirPerm())
	if err != nil {
		return err
	}

	if err = removeDestinationSymlinkIfPresent(dest); err != nil {
		return err
	}

	// Create the destination file with source permissions
	dst, err := os.OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_TRUNC, sourcePerms)
	if err != nil {
		return err
	}
	defer dst.Close()

	// Copy the contents of the file.
	if err = copyFileContents(dst, src); err != nil {
		return err
	}

	// Preserve source file permissions
	// Handle chmod errors gracefully (e.g., in rootless containers where chmod may be restricted)
	err = os.Chmod(dest, sourcePerms)
	if err != nil {
		// Log but don't fail - chmod may be restricted in some environments
		// The file was copied successfully, so we continue
		logger.Debugf("Could not set file permissions for %s (this may be expected in restricted environments): %v", dest, err)
	}
	// Preserve source file mod time
	if err := os.Chtimes(dest, srcInfo.ModTime(), srcInfo.ModTime()); err != nil {
		logger.Debugf("Could not preserve modification time for %s: %v", dest, err)
	}
	return nil
}

func copyFileContents(dst io.Writer, src io.Reader) error {
	_, err := io.Copy(dst, src)
	if !errors.Is(err, syscall.EBADF) {
		return err
	}

	// Some FUSE filesystems reject copy_file_range. Hide the optional fast-path
	// methods so io.Copy retries from the current offsets with buffered I/O.
	_, err = io.Copy(struct{ io.Writer }{dst}, struct{ io.Reader }{src})
	return err
}

// ensureRealDir ensures dest exists as a real (non-symlink) owner-writable directory
// without exceeding tempMode. If dest is a symlink (including dangling or pointing to
// a file/directory), the link entry is removed and replaced with a real directory so
// copies never follow it.
func ensureRealDir(dest string, tempMode os.FileMode) (existed bool, origPerm os.FileMode, err error) {
	dest = filepath.Clean(dest)
	info, err := os.Lstat(dest)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, 0, err
		}
		if parent := filepath.Dir(dest); parent != "" && parent != dest {
			if mkErr := os.MkdirAll(parent, EffectiveDirPerm()); mkErr != nil {
				return false, 0, mkErr
			}
		}
		return false, 0, os.Mkdir(dest, tempMode)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if rmErr := os.Remove(dest); rmErr != nil {
			return false, 0, rmErr
		}
		return false, 0, os.Mkdir(dest, tempMode)
	}
	if !info.IsDir() {
		return false, 0, &os.PathError{Op: "mkdir", Path: dest, Err: syscall.ENOTDIR}
	}
	existingPerm := info.Mode().Perm()
	// Ensure owner rwx so children can be created, while restricting any
	// permission bits not allowed by tempMode (e.g. copying a 0700 source into
	// an existing 0755 destination).
	desiredPerm := (existingPerm & tempMode) | ownerDirPerm
	if existingPerm != desiredPerm {
		if chmodErr := os.Chmod(dest, desiredPerm); chmodErr != nil {
			logger.Debugf("Could not adjust directory permissions for %s: %v", dest, chmodErr)
		}
	}
	return true, existingPerm, nil
}

func removeRootSymlinkIfPresent(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return root.Remove(name)
	}
	return nil
}

func ensureRootDir(parent *os.Root, name string, tempMode os.FileMode) (existed bool, origPerm os.FileMode, err error) {
	info, err := parent.Lstat(name)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, 0, err
		}
		return false, 0, parent.Mkdir(name, tempMode)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if rmErr := parent.Remove(name); rmErr != nil {
			return false, 0, rmErr
		}
		return false, 0, parent.Mkdir(name, tempMode)
	}
	if !info.IsDir() {
		return false, 0, &os.PathError{Op: "mkdir", Path: filepath.Join(parent.Name(), name), Err: syscall.ENOTDIR}
	}
	existingPerm := info.Mode().Perm()
	desiredPerm := (existingPerm & tempMode) | ownerDirPerm
	if existingPerm != desiredPerm {
		if chmodErr := parent.Chmod(name, desiredPerm); chmodErr != nil {
			logger.Debugf("Could not adjust directory permissions for %s: %v", filepath.Join(parent.Name(), name), chmodErr)
		}
	}
	return true, existingPerm, nil
}

// openRealDirRoot opens dest as an *os.Root and verifies that dest is a real
// (non-symlink) directory referring to the same underlying directory as the
// opened root handle.
func openRealDirRoot(dest string) (*os.Root, error) {
	dest = filepath.Clean(dest)
	openedRoot, err := os.OpenRoot(dest)
	if err != nil {
		return nil, err
	}
	if err := verifyOpenedDirRoot(dest, openedRoot); err != nil {
		_ = openedRoot.Close()
		return nil, err
	}
	return openedRoot, nil
}

func verifyOpenedDirRoot(dest string, openedRoot *os.Root) error {
	dest = filepath.Clean(dest)
	lstatInfo, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if lstatInfo.Mode()&os.ModeSymlink != 0 {
		return &os.PathError{Op: "open", Path: dest, Err: syscall.ELOOP}
	}
	if !lstatInfo.IsDir() {
		return &os.PathError{Op: "open", Path: dest, Err: syscall.ENOTDIR}
	}
	rootInfo, err := openedRoot.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(rootInfo, lstatInfo) {
		return &os.PathError{Op: "open", Path: dest, Err: syscall.ELOOP}
	}
	return nil
}

// copyDirectory handles copying directories recursively without following
// symlinks at the destination root or any nested destination subdirectory.
func copyDirectory(source, dest string) (err error) {
	dest = filepath.Clean(dest)
	srcInfo, err := os.Lstat(source)
	if err != nil {
		return err
	}
	srcPerm := srcInfo.Mode().Perm()
	existed, origPerm, err := ensureRealDir(dest, tempDirMode(srcInfo.Mode()))
	if err != nil {
		return err
	}

	destRoot, err := openRealDirRoot(dest)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := destRoot.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	defer func() {
		targetPerm := finalDirPerm(srcPerm, existed, origPerm, err)
		if chmodErr := destRoot.Chmod(".", targetPerm); chmodErr != nil {
			logger.Debugf("Could not set directory permissions for %s: %v", dest, chmodErr)
		}
	}()

	if err = copyDirectoryEntries(source, destRoot); err != nil {
		return err
	}
	if err = destRoot.Chtimes(".", srcInfo.ModTime(), srcInfo.ModTime()); err != nil {
		return err
	}
	return nil
}

func copyDirectoryEntries(source string, destRoot *os.Root) error {
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		name := entry.Name()
		srcPath := filepath.Join(source, name)

		if entry.Type()&os.ModeSymlink != 0 {
			linkTarget, readErr := os.Readlink(srcPath)
			if readErr != nil {
				return readErr
			}
			if rmErr := removeRootSymlinkIfPresent(destRoot, name); rmErr != nil {
				return rmErr
			}
			if symErr := createSymlinkInRoot(destRoot, name, linkTarget, srcPath); symErr != nil {
				return symErr
			}
			continue
		}
		if entry.IsDir() {
			if dirErr := copySubdirectoryInRoot(srcPath, destRoot, name); dirErr != nil {
				return dirErr
			}
			continue
		}
		if fileErr := copyFileInRoot(srcPath, destRoot, name); fileErr != nil {
			return fileErr
		}
	}
	return nil
}

func copySubdirectoryInRoot(source string, parentRoot *os.Root, name string) (err error) {
	srcInfo, err := os.Lstat(source)
	if err != nil {
		return err
	}
	srcPerm := srcInfo.Mode().Perm()
	existed, origPerm, err := ensureRootDir(parentRoot, name, tempDirMode(srcInfo.Mode()))
	if err != nil {
		return err
	}

	childRoot, err := parentRoot.OpenRoot(name)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := childRoot.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	defer func() {
		targetPerm := finalDirPerm(srcPerm, existed, origPerm, err)
		if chmodErr := childRoot.Chmod(".", targetPerm); chmodErr != nil {
			logger.Debugf("Could not set directory permissions for %s: %v", filepath.Join(parentRoot.Name(), name), chmodErr)
		}
	}()

	if err = copyDirectoryEntries(source, childRoot); err != nil {
		return err
	}
	if err = childRoot.Chtimes(".", srcInfo.ModTime(), srcInfo.ModTime()); err != nil {
		return err
	}
	return nil
}

func copyFileInRoot(source string, destRoot *os.Root, name string) error {
	srcInfo, err := os.Stat(source)
	if err != nil {
		return err
	}
	sourcePerms := srcInfo.Mode().Perm()

	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()

	if err = removeRootSymlinkIfPresent(destRoot, name); err != nil {
		return err
	}

	dst, err := destRoot.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, sourcePerms|ownerWritePerm)
	if err != nil {
		return err
	}
	if err = copyFileContents(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	if err = dst.Close(); err != nil {
		return err
	}

	destPath := filepath.Join(destRoot.Name(), name)
	if err = destRoot.Chtimes(name, srcInfo.ModTime(), srcInfo.ModTime()); err != nil {
		logger.Debugf("Could not preserve modification time for %s: %v", destPath, err)
	}
	if err = destRoot.Chmod(name, sourcePerms); err != nil {
		logger.Debugf("Could not set file permissions for %s (this may be expected in restricted environments): %v", destPath, err)
	}
	return nil
}

// PreserveModTimes copies the mod times from src onto dst, this is used by the webdav COPY handler
func PreserveModTimes(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return os.Chtimes(dst, info.ModTime(), info.ModTime())
	}
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			logger.Debugf("Error accessing %s to set mod time: %v", p, err)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			logger.Debugf("Error getting info for %s: %v", p, err)
			return nil
		}
		if err := os.Chtimes(filepath.Join(dst, rel), info.ModTime(), info.ModTime()); err != nil {
			logger.Debugf("Could not preserve modification time for %s: %v", filepath.Join(dst, rel), err)
		}
		return nil
	})
}

// CommonPrefix returns the common directory path of provided files.
func CommonPrefix(sep byte, paths ...string) string {
	// Handle special cases.
	switch len(paths) {
	case 0:
		return ""
	case 1:
		return path.Clean(paths[0])
	}

	// Treat string as []byte, not []rune as is often done in Go.
	c := []byte(path.Clean(paths[0]))

	// Add a trailing sep to handle the case where the common prefix directory
	// is included in the path list.
	c = append(c, sep)

	// Ignore the first path since it's already in c.
	for _, v := range paths[1:] {
		// Clean up each path before testing it.
		v = path.Clean(v) + string(sep)

		// Find the first non-common byte and truncate c.
		if len(v) < len(c) {
			c = c[:len(v)]
		}
		for i := 0; i < len(c); i++ {
			if v[i] != c[i] {
				c = c[:i]
				break
			}
		}
	}

	// Remove trailing non-separator characters and the final separator.
	for i := len(c) - 1; i >= 0; i-- {
		if c[i] == sep {
			c = c[:i]
			break
		}
	}

	return string(c)
}

func ClearCacheDir(cacheDir string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		logger.Errorf("failed clear cache dir: %v", err)
	}

	for _, entry := range entries {
		path := filepath.Join(cacheDir, entry.Name())
		err = os.RemoveAll(path)
		if err != nil {
			logger.Errorf("failed clear cache dir: %v", err)
		}
	}

}

// ClearDirectoryContents removes all files and subdirectories inside dir; dir itself remains.
// If dir does not exist, returns nil.
func ClearDirectoryContents(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}
