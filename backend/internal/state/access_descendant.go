package state

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// DescendantDenied reports whether username is denied at any access rule path
// strictly under indexPath on sourcePath.
func DescendantDenied(sourcePath string, indexPath utils.IndexPath, username string) bool {
	if accessDb == nil {
		return false
	}
	for _, ruleKey := range accessDb.GetDescendantRules(sourcePath, indexPath) {
		child := utils.IndexPathFromNormalized(ruleKey, true)
		if !accessDb.Permitted(sourcePath, child, username) {
			return true
		}
	}
	return false
}

// DescendantRulesExist reports whether any access rule is stored strictly under
// indexPath on sourcePath, regardless of which users it applies to.
func DescendantRulesExist(sourcePath string, indexPath utils.IndexPath) bool {
	if accessDb == nil {
		return false
	}
	return len(accessDb.GetDescendantRules(sourcePath, indexPath.AsDirectory())) > 0
}

// DescendantDeniedForUser checks rules under BOTH the lexical (scoped) index path and
// the resolved index path of a real filesystem path. An alias symlink makes the two
// differ; a deny stored under either representation must be honored (M5/M10 mirror).
// Relocated from package web so internal/copymove can use it without an import cycle.
func DescendantDeniedForUser(sourcePath string, idx *indexing.Index, fullIndexPath, realPath string, isDir bool, username string) bool {
	lexical := utils.IndexPathFromNormalized(fullIndexPath, isDir).AsDirectory()
	if DescendantDenied(sourcePath, lexical, username) {
		return true
	}
	resolved := idx.MakeIndexPath(realPath, isDir).AsDirectory()
	if resolved.String() == lexical.String() {
		return false
	}
	return DescendantDenied(sourcePath, resolved, username)
}

// DescendantRulesUnderFolder reports whether any access rule is stored strictly under
// the lexical or resolved representation of a folder, regardless of user.
func DescendantRulesUnderFolder(sourcePath string, idx *indexing.Index, fullIndexPath, realPath string, isDir bool) bool {
	lexical := utils.IndexPathFromNormalized(fullIndexPath, isDir).AsDirectory()
	if DescendantRulesExist(sourcePath, lexical) {
		return true
	}
	resolved := idx.MakeIndexPath(realPath, isDir).AsDirectory()
	if resolved.String() == lexical.String() {
		return false
	}
	return DescendantRulesExist(sourcePath, resolved)
}
