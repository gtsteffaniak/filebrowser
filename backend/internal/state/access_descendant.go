package state

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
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
