package access

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
)

func (s *Storage) CheckChildItemAccess(response *iteminfo.FileInfo, index *indexing.Index, username string) error {

	// Use standardized path with trailing slash for proper path construction
	// response is an ExtendedFileInfo which represents a directory (has Folders and Files)
	parentPath := index.MakeIndexPath(response.Path, true)

	// Collect all item names to check. A reserved trash is hidden from everyone, so a folder
	// with nothing else in it is empty rather than denied.
	allItemNames := make([]string, 0, len(response.Folders)+len(response.Files))
	addItemName := func(name string) {
		if !isReservedTrash(index.Path, parentPath.Join(name, true).String()) {
			allItemNames = append(allItemNames, name)
		}
	}
	for _, folder := range response.Folders {
		addItemName(folder.Name)
	}
	for _, file := range response.Files {
		addItemName(file.Name)
	}

	if !s.HasAnyVisibleItems(index.Path, parentPath, allItemNames, username) && len(allItemNames) > 0 {
		return errors.ErrAccessDenied
	}

	// Save original folders and files before filtering
	originalFolders := response.Folders
	originalFiles := response.Files

	// Filter and return only the items the user has access to
	response.Folders = make([]iteminfo.ItemInfo, 0)
	response.Files = make([]iteminfo.ExtendedItemInfo, 0)

	// Check each subfolder for access permissions
	for _, folder := range originalFolders {
		if s.Permitted(index.Path, parentPath.Join(folder.Name, true), username) {
			response.Folders = append(response.Folders, folder)
		}
	}

	for _, file := range originalFiles {
		if s.Permitted(index.Path, parentPath.Join(file.Name, false), username) {
			response.Files = append(response.Files, file)
		}
	}

	return nil
}

type FileOptionsExtended struct {
	utils.FileOptions
	Access *Storage
}
