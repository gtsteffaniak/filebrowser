package utils

import (
	"regexp"
	"strings"
)

// TrashDirName is the folder that holds trashed items, at the root of a user's scope.
const TrashDirName = ".trash"

const trashIDLength = len("20060102T150405-01234567")

var trashIDPattern = regexp.MustCompile(`(?i)^\d{8}T\d{6}-[0-9a-f]{8}$`)

// IsTrashDirName reports whether name is the trash folder. Case is ignored because the
// folder is reachable under any casing on case-insensitive filesystems.
func IsTrashDirName(name string) bool {
	return strings.EqualFold(name, TrashDirName)
}

// IsTrashID reports whether name has the form of a trash entry's folder name.
func IsTrashID(name string) bool {
	return len(name) == trashIDLength && trashIDPattern.MatchString(name)
}

// IsTrashPath reports whether an index path is a trash folder or lies inside one.
func IsTrashPath(indexPath string) bool {
	for segment := range strings.SplitSeq(indexPath, "/") {
		if IsTrashDirName(segment) {
			return true
		}
	}
	return false
}

// IsTrashEntryPath reports whether an index path is a trash entry or lies inside one.
func IsTrashEntryPath(indexPath string) bool {
	inTrash := false
	for segment := range strings.SplitSeq(indexPath, "/") {
		if inTrash && IsTrashID(segment) {
			return true
		}
		inTrash = IsTrashDirName(segment)
	}
	return false
}
