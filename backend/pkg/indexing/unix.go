//go:build !windows

package indexing

import (
	"os"
	"strings"
	"syscall"

	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/go-logger/logger"
)

func CheckWindowsHidden(realpath string) bool {
	// Non-Windows platforms don't support hidden attributes in the same way
	return false
}

// getFileSizeByMode returns file size based on config mode
func getFileSizeByMode(stat *syscall.Stat_t, useLogicalSize bool) uint64 {
	if useLogicalSize {
		return uint64(stat.Size)
	}
	return uint64(stat.Blocks * 512)
}

// unixFileDetailsProvider lets platform-specific os.FileInfo implementations
// (e.g. Linux statx/fstatat directory listings) expose size, link count and
// inode without an extra path-based stat.
type unixFileDetailsProvider interface {
	unixFileDetails(useLogicalSize bool) (realSize uint64, nlink uint64, ino uint64)
}

func getFileDetails(sys any, filePath string, useLogicalSize bool) (uint64, uint64, uint64, bool) {
	// If useLogicalSize is true, we still need inode info for hardlink detection
	// but use logical size instead of allocated size
	if sys != nil {
		if provider, ok := sys.(unixFileDetailsProvider); ok {
			realSize, nlink, ino := provider.unixFileDetails(useLogicalSize)
			return realSize, nlink, ino, true
		}
		if stat, ok := sys.(*syscall.Stat_t); ok {
			realSize := getFileSizeByMode(stat, useLogicalSize)
			return realSize, uint64(stat.Nlink), stat.Ino, true
		}
	}

	// If file.Sys() didn't work, try direct stat syscall
	// On Unix, we should always have a file path and be able to stat
	if filePath == "" {
		// No file path available - this is an error condition on Unix
		// We cannot proceed without syscall info on Unix
		return 0, 1, 0, false
	}

	// Perform direct stat syscall - this should always work on Unix if file exists
	var stat syscall.Stat_t
	err := syscall.Stat(filePath, &stat)
	if err != nil {
		// On Unix, if stat fails, the file likely doesn't exist or we don't have permission
		// This is an error condition - we cannot proceed without syscall info on Unix
		return 0, 1, 0, false
	}

	realSize := getFileSizeByMode(&stat, useLogicalSize)
	return realSize, uint64(stat.Nlink), stat.Ino, true
}

// handleFile processes a file and returns its size and whether it should be counted
// On Unix, always uses syscall to get size (allocated or logical based on config)
// scanner parameter is optional - if nil (API refresh), creates temporary state
func (idx *Index) handleFile(file os.FileInfo, indexPath string, realFilePath string, isRoutineScan bool, scanner *Scanner) (size uint64, shouldCountSize bool) {
	var realSize uint64
	var nlink uint64
	var ino uint64
	canUseSyscall := false

	// Use provided realFilePath if available, otherwise construct it
	if realFilePath == "" {
		realFilePath = utils.JoinUnderSourceRoot(idx.Path, indexPath)
	}

	sys := file.Sys()
	realSize, nlink, ino, canUseSyscall = getFileDetails(sys, realFilePath, idx.Config.UseLogicalSize)

	if !canUseSyscall {
		logger.Errorf("Failed to get syscall info for file %s on Unix system - file may have been deleted or permission denied. Using file.Size() fallback.", realFilePath)
		realSize = uint64(file.Size())
	}

	if nlink > 1 {
		// It's a hard link - use scanner-specific state
		if scanner != nil {
			if _, exists := scanner.processedInodes[ino]; exists {
				// Already seen in this scan, don't count towards global total, or directory total.
				return realSize, false
			}
			// First time seeing this inode in this scan
			scanner.processedInodes[ino] = struct{}{}
			scanner.foundHardLinks[indexPath] = realSize
		}
	}
	return realSize, true // Count size for directory total.
}

// trimSourcePrefix strips the source root from a resolved host path.
func (idx *Index) trimSourcePrefix(path string) string {
	if idx.mock {
		// also do windows check for testing
		return trimWindowsSourcePrefix(idx.Path, path)
	}
	return strings.TrimPrefix(path, idx.Path)
}

// platform specific rules
func (idx *Index) MakeIndexPathPlatform(path string) string {
	if idx.mock {
		// also do windows check for testing
		split := strings.Split(path, "\\")
		if len(split) > 1 {
			path = strings.Join(split, "/")
		} else {
			path = "/" + strings.TrimPrefix(path, "/")
		}
	} else {
		path = "/" + strings.TrimPrefix(path, "/")
	}
	return path
}

// FileDiskUsage returns the bytes the index charges for a regular file: allocated blocks when
// useLogicalSize is false, or the logical length otherwise. It uses the same rule as the scanner.
func FileDiskUsage(fi os.FileInfo, realPath string, useLogicalSize bool) int64 {
	realSize, _, _, ok := getFileDetails(fi.Sys(), realPath, useLogicalSize)
	if !ok {
		return fi.Size()
	}
	return int64(realSize)
}
