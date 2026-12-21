package utils

import "strings"

// TrashDirName is the folder that holds trashed items, at the root of a user's scope.
const TrashDirName = ".trash"

// IsTrashDirName reports whether name is the trash folder. Case is ignored because the
// folder is reachable under any casing on case-insensitive filesystems.
func IsTrashDirName(name string) bool {
	return strings.EqualFold(name, TrashDirName)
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
