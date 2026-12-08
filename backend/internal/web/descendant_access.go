package web

import (
	"errors"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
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

func appendMoveCopyFailure(d *Context, response *MoveCopyResponse, item MoveCopyItem, clientFromPath, clientToPath string) {
	if d.Share.Hash != "" {
		response.Failed = append(response.Failed, MoveCopyItem{Message: item.Message})
		return
	}
	response.Failed = append(response.Failed, moveCopyWithClientPaths(item, clientFromPath, clientToPath))
}
