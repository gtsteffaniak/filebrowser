package web

import (
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"os"

	"github.com/gtsteffaniak/filebrowser/backend/internal/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/copymove"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/trash"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/go-logger/logger"
)

// Failure codes let clients react to a failed trash operation without parsing messages.
const (
	trashFailureParentMissing = "parentMissing"
	trashFailureExists        = "exists"
)

// TrashListResponse is the content of the caller's trash on one source.
type TrashListResponse struct {
	Items         []trash.Entry `json:"items"`
	RetentionDays int           `json:"retentionDays"` // 0 means items are kept until the trash is emptied
}

// TrashRequest selects trashed items for a restore or permanent delete.
type TrashRequest struct {
	Source        string   `json:"source"`
	IDs           []string `json:"ids"`
	All           bool     `json:"all,omitempty"`           // delete only: every item the caller can see, instead of ids
	CreateParents bool     `json:"createParents,omitempty"` // restore only: recreate original folders that no longer exist
}

// TrashFailure explains why one trashed item could not be processed.
type TrashFailure struct {
	ID      string `json:"id"`
	Path    string `json:"path,omitempty"`
	Code    string `json:"code,omitempty"` // "parentMissing", "exists" or empty
	Message string `json:"message"`
}

// TrashResponse is the per-item outcome of a restore or permanent delete.
type TrashResponse struct {
	Succeeded []string       `json:"succeeded"`
	Failed    []TrashFailure `json:"failed"`
}

// deleteOrTrash removes an item on behalf of a delete request: to the trash of userScope
// when the source has it enabled, permanently otherwise. Share visitors cannot opt out of
// the trash, since the files belong to the share owner.
func deleteOrTrash(r *http.Request, d *Context, source, userScope, boundIndexPath, fullIndexPath string, isDir bool, size int64) error {
	permanent := d.Share.Hash == "" && r.URL.Query().Get("permanent") == "true"
	if permanent || !trash.Enabled(source) {
		return files.DeleteFiles(source, boundIndexPath, fullIndexPath, isDir)
	}
	if isDir {
		size, _ = state.IndexedPathBytes(source, fullIndexPath, true)
	}
	username := ""
	if d.User != nil {
		username = d.User.Username
	}
	return moveToTrash(source, userScope, boundIndexPath, fullIndexPath, isDir, size, username)
}

func moveToTrash(source, userScope, boundIndexPath, fullIndexPath string, isDir bool, size int64, username string) error {
	t, err := trash.Open(source, userScope)
	if err != nil {
		return err
	}
	return t.Put(boundIndexPath, fullIndexPath, isDir, size, username)
}

// trashSession is one user's view of the trash on one source.
type trashSession struct {
	*trash.Trash
	d      *Context
	source string
	idx    *indexing.Index
	perms  users.SourceFilePermissions
}

func openTrashSession(d *Context, source string) (*trashSession, int, error) {
	if source == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("source is required")
	}
	scope, err := d.User.GetScopeForSourceName(source)
	if err != nil {
		return nil, http.StatusForbidden, fmt.Errorf("user does not have access to source %s", source)
	}
	perms, err := effectiveFilePerms(d, source)
	if err != nil {
		return nil, http.StatusForbidden, err
	}
	idx := indexing.GetIndex(source)
	if idx == nil {
		return nil, http.StatusNotFound, fmt.Errorf("source %s not found", source)
	}
	t, err := trash.Open(source, scope)
	if stderrors.Is(err, trash.ErrDisabled) {
		return nil, http.StatusBadRequest, err
	} else if err != nil {
		status, clientErr := trashStorageError(source, err)
		return nil, status, clientErr
	}
	return &trashSession{Trash: t, d: d, source: source, idx: idx, perms: perms}, 0, nil
}

// allowed reports whether the user may see and act on an entry. Users can share a scope,
// and with it a trash, so the access rules of the original path keep applying, including
// rules for paths inside a trashed folder and rules for what a symlinked path led to.
func (s *trashSession) allowed(e trash.Entry) bool {
	for _, p := range []string{s.OriginalIndexPath(e), s.ResolvedIndexPath(e)} {
		indexPath := utils.IndexPathFromNormalized(p, e.IsDir)
		if !state.AccessPermitted(s.idx.Path, indexPath, s.d.User.Username) ||
			checkDescendantAccess(s.d, s.idx.Path, indexPath, e.IsDir) != nil {
			return false
		}
	}
	return true
}

func (s *trashSession) list() ([]trash.Entry, error) {
	entries, err := s.List()
	if err != nil {
		return nil, err
	}
	visible := make([]trash.Entry, 0, len(entries))
	for _, e := range entries {
		if s.allowed(e) {
			visible = append(visible, e)
		}
	}
	return visible, nil
}

func (s *trashSession) get(id string) (trash.Entry, error) {
	e, err := s.Get(id)
	if err != nil || !s.allowed(e) {
		return trash.Entry{}, trash.ErrNotFound
	}
	return e, nil
}

// restore puts an entry back at its original path.
func (s *trashSession) restore(e trash.Entry, createParents bool) error {
	target, err := s.RestoreTarget(e, createParents)
	if err != nil {
		return err
	}
	if !state.AccessPermittedAtRealPath(s.idx, s.d.User.Username, target, e.IsDir) {
		return trash.ErrNotFound
	}
	// Charge a symlink what trashing it released, which is the size of its target.
	var sourceBytes *int64
	info, err := os.Lstat(s.DataRealPath(e))
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		sourceBytes = &e.Size
	}
	// Trashing released the item's quota, so restoring has to pay for it like a copy. A
	// move would be free for any quota that covers both the trash and the original path.
	admission, err := copymove.Admit(&copymove.Request{
		Principal:      quota.PrincipalForUpload(s.d.User, 0, ""),
		PermUsername:   s.d.User.Username,
		Action:         "copy",
		FromSourceName: s.source,
		ToSourceName:   s.source,
		FromSourcePath: s.idx.Path,
		ToSourcePath:   s.idx.Path,
		FromIndexPath:  s.DataIndexPath(e),
		ToIndexPath:    s.OriginalIndexPath(e),
		FromRealPath:   s.DataRealPath(e),
		ToRealPath:     target,
		IsSrcDir:       e.IsDir,
		SessionID:      newQuotaSessionID(),
		SourceBytes:    sourceBytes,
	})
	if err != nil {
		return err
	}
	if err := s.Restore(e, target); err != nil {
		copymove.Abort(admission)
		return err
	}
	if err := copymove.Finalize(admission); err != nil {
		if retryErr := copymove.Finalize(admission); retryErr != nil {
			logger.Warningf("quota finalize after trash restore failed: %v (retry: %v)", err, retryErr)
		}
	}
	return nil
}

// Filesystem errors carry real paths, which users must not see.
var errTrashOperation = stderrors.New("operation failed, admin must check the logs")

func trashStorageError(source string, err error) (int, error) {
	logger.Errorf("could not read the trash of source %s: %v", source, err)
	return ErrToStatus(err), errTrashOperation
}

func newTrashFailure(id, path string, err error) TrashFailure {
	failure := TrashFailure{ID: id, Path: path}
	switch {
	case stderrors.Is(err, trash.ErrParentMissing):
		failure.Code = trashFailureParentMissing
		failure.Message = err.Error()
	case stderrors.Is(err, trash.ErrExists):
		failure.Code = trashFailureExists
		failure.Message = err.Error()
	case stderrors.Is(err, trash.ErrNotFound), stderrors.Is(err, os.ErrNotExist):
		failure.Message = trash.ErrNotFound.Error()
	case stderrors.Is(err, copymove.ErrDescendantDenied):
		failure.Message = errDescendantAccessDenied.Error()
	default:
		if qe, ok := quota.AsError(err); ok {
			failure.Message = qe.DisplayMessage()
			break
		}
		logger.Errorf("trash operation failed for %s: %v", path, err)
		failure.Message = errTrashOperation.Error()
	}
	return failure
}

func renderTrashResponse(w http.ResponseWriter, r *http.Request, response TrashResponse) (int, error) {
	if len(response.Failed) > 0 {
		return RenderJSON(w, r, response, http.StatusMultiStatus)
	}
	return RenderJSON(w, r, response)
}

// trashListHandler lists the caller's trash on a source.
// @Summary List trashed items
// @Description Lists the items in the user's trash on a source, most recently deleted first. The trash belongs to the user's scope, so users with the same scope share it. Items whose original path the user cannot access are left out.
// @Tags Trash
// @Accept json
// @Produce json
// @Param source query string true "Source name"
// @Success 200 {object} TrashListResponse "Trashed items"
// @Failure 400 {object} map[string]string "Missing source, or trash is not enabled for it"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Source not found"
// @Router /api/trash [get]
func trashListHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	session, status, err := openTrashSession(d, r.URL.Query().Get("source"))
	if err != nil {
		return status, err
	}
	if !session.perms.View {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to view")
	}
	entries, err := session.list()
	if err != nil {
		return trashStorageError(session.source, err)
	}
	return RenderJSON(w, r, TrashListResponse{
		Items:         entries,
		RetentionDays: max(session.idx.Config.Trash.RetentionDays, 0),
	})
}

// trashRestoreHandler moves trashed items back to where they were deleted from.
// @Summary Restore trashed items
// @Description Moves trashed items back to their original location. An item fails with code "parentMissing" when its original folder no longer exists, unless createParents is set, and with code "exists" when something else is at the original location.
// @Tags Trash
// @Accept json
// @Produce json
// @Param request body TrashRequest true "Source and ids of the items to restore"
// @Success 200 {object} TrashResponse "All items restored"
// @Success 207 {object} TrashResponse "Some items could not be restored"
// @Failure 400 {object} map[string]string "Invalid request, or trash is not enabled for the source"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Source not found"
// @Router /api/trash/restore [post]
func trashRestoreHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	var req TrashRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return http.StatusBadRequest, fmt.Errorf("invalid JSON body: %v", err)
	}
	if len(req.IDs) == 0 {
		return http.StatusBadRequest, fmt.Errorf("ids cannot be empty")
	}
	session, status, err := openTrashSession(d, req.Source)
	if err != nil {
		return status, err
	}
	if !session.perms.Create {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to create")
	}
	if status, err := denyIfSourceReadOnly(req.Source); err != nil {
		return status, err
	}

	response := TrashResponse{Succeeded: []string{}, Failed: []TrashFailure{}}
	for _, id := range req.IDs {
		entry, err := session.get(id)
		if err == nil {
			err = session.restore(entry, req.CreateParents)
		}
		if err != nil {
			response.Failed = append(response.Failed, newTrashFailure(id, entry.Path, err))
			continue
		}
		response.Succeeded = append(response.Succeeded, id)
		activity.RecordPatchItem(r, toActor(d), "move", activity.MoveCopyItem{
			FromSource: req.Source,
			FromPath:   utils.JoinPathAsUnix("/", utils.TrashDirName, entry.Name),
			ToPath:     entry.Path,
		})
	}
	return renderTrashResponse(w, r, response)
}

// trashDeleteHandler permanently deletes trashed items.
// @Summary Permanently delete trashed items
// @Description Permanently deletes the given trashed items, or every item in the user's trash on the source if all is true.
// @Tags Trash
// @Accept json
// @Produce json
// @Param request body TrashRequest true "Source, and either ids of the items to delete or all"
// @Success 200 {object} TrashResponse "All items deleted"
// @Success 207 {object} TrashResponse "Some items could not be deleted"
// @Failure 400 {object} map[string]string "Invalid request, or trash is not enabled for the source"
// @Failure 403 {object} map[string]string "Forbidden"
// @Failure 404 {object} map[string]string "Source not found"
// @Router /api/trash [delete]
func trashDeleteHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	var req TrashRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return http.StatusBadRequest, fmt.Errorf("invalid JSON body: %v", err)
	}
	if req.All == (len(req.IDs) > 0) {
		return http.StatusBadRequest, fmt.Errorf("either ids or all is required")
	}
	session, status, err := openTrashSession(d, req.Source)
	if err != nil {
		return status, err
	}
	if !session.perms.Delete {
		return http.StatusForbidden, fmt.Errorf("user is not allowed to delete")
	}
	if status, err := denyIfSourceReadOnly(req.Source); err != nil {
		return status, err
	}
	if req.All {
		entries, err := session.list()
		if err != nil {
			return trashStorageError(session.source, err)
		}
		for _, e := range entries {
			req.IDs = append(req.IDs, e.ID)
		}
	}

	response := TrashResponse{Succeeded: []string{}, Failed: []TrashFailure{}}
	deleted := make([]activity.BulkDeleteItem, 0, len(req.IDs))
	for _, id := range req.IDs {
		entry, err := session.get(id)
		if err == nil {
			err = session.Remove(id)
		}
		if err != nil {
			response.Failed = append(response.Failed, newTrashFailure(id, entry.Path, err))
			continue
		}
		response.Succeeded = append(response.Succeeded, id)
		deleted = append(deleted, activity.BulkDeleteItem{
			Source: req.Source,
			Path:   utils.JoinPathAsUnix("/", utils.TrashDirName, entry.Name),
		})
	}
	activity.RecordBulkDelete(r, toActor(d), deleted)
	return renderTrashResponse(w, r, response)
}
