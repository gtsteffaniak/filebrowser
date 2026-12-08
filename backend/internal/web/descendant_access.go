package web

import (
	"errors"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// errDescendantAccessDenied is returned when a recursive filesystem operation
// would affect a path the caller cannot access.
var errDescendantAccessDenied = errors.New("access denied to a path inside the folder")

func checkDescendantAccess(d *Context, sourcePath string, indexPath utils.IndexPath, isDir bool) error {
	ip := utils.IndexPathFromNormalized(indexPath.String(), isDir).AsDirectory()
	if state.DescendantDenied(sourcePath, ip, accessCheckUsername(d)) {
		return errDescendantAccessDenied
	}
	return nil
}

func descendantDeniedForUser(sourcePath string, idx *indexing.Index, fullIndexPath, realPath string, isDir bool, username string) bool {
	if state.DescendantDenied(sourcePath, utils.IndexPathFromNormalized(fullIndexPath, isDir).AsDirectory(), username) {
		return true
	}
	lexical := utils.IndexPathFromNormalized(fullIndexPath, isDir).AsDirectory()
	resolved := idx.MakeIndexPath(realPath, isDir).AsDirectory()
	if resolved.String() == lexical.String() {
		return false
	}
	return state.DescendantDenied(sourcePath, resolved, username)
}

func descendantRulesUnderFolder(sourcePath string, idx *indexing.Index, fullIndexPath, realPath string, isDir bool) bool {
	lexical := utils.IndexPathFromNormalized(fullIndexPath, isDir).AsDirectory()
	if state.DescendantRulesExist(sourcePath, lexical) {
		return true
	}
	resolved := idx.MakeIndexPath(realPath, isDir).AsDirectory()
	if resolved.String() == lexical.String() {
		return false
	}
	return state.DescendantRulesExist(sourcePath, resolved)
}

func checkDescendantAccessForRemoval(d *Context, idx *indexing.Index, boundScope, fullIndexPath string, isDir bool) error {
	requested := utils.IndexPathFromNormalized(fullIndexPath, isDir)
	if err := checkDescendantAccess(d, idx.Path, requested, isDir); err != nil {
		return err
	}
	realPath, err := idx.GetRealPathForRemoval(boundScope, fullIndexPath)
	if err != nil {
		return err
	}
	resolved := idx.MakeIndexPath(realPath, isDir)
	if resolved.String() == requested.String() {
		return nil
	}
	return checkDescendantAccess(d, idx.Path, resolved, isDir)
}

func appendMoveCopyFailure(d *Context, response *MoveCopyResponse, item MoveCopyItem, clientFromPath, clientToPath string) {
	if d.Share.Hash != "" {
		response.Failed = append(response.Failed, MoveCopyItem{Message: item.Message})
		return
	}
	response.Failed = append(response.Failed, moveCopyWithClientPaths(item, clientFromPath, clientToPath))
}