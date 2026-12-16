package share

import (
	"fmt"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
)

// FilePermissions maps share settings to per-source file operation flags.
func (l *Share) FilePermissions() users.SourceFilePermissions {
	return users.SourceFilePermissions{
		View:     !l.DisableFileViewer,
		Download: !l.DisableDownload,
		Modify:   l.AllowModify,
		Delete:   l.AllowDelete,
		Create:   l.AllowCreate,
	}
}

// sharePathWithinOwnerScope reports whether link.Path lies within the owner's current scope prefix.
// A scope of "/" allows any path under the source.
func sharePathWithinOwnerScope(linkPath, ownerScope string) bool {
	if ownerScope == "" || ownerScope == "/" {
		return true
	}
	scopePrefix := utils.AddTrailingSlashIfNotExists(ownerScope)
	linkNorm := utils.AddTrailingSlashIfNotExists(linkPath)
	return linkNorm == scopePrefix || strings.HasPrefix(linkNorm, scopePrefix)
}

// OwnerAllowsPublicShareAccess reports whether the owner still has access to the share's source and path.
// Admin owners always retain access. Widened scopes remain allowed; narrowed scopes may refuse the link.
func OwnerAllowsPublicShareAccess(owner *users.User, link *Share, sourceName string) bool {
	if owner == nil || link == nil || link.Hash == "" {
		return true
	}
	if owner.Permissions.Admin {
		return true
	}
	ownerScope, err := owner.GetScopeForSourceName(sourceName)
	if err != nil {
		return false
	}
	return sharePathWithinOwnerScope(link.Path, ownerScope)
}

// shareFilePermissionsForClamp returns stored share flags, applying the upload-share create baseline
// used at read time (legacy rows may have AllowCreate=false on upload shares).
func shareFilePermissionsForClamp(link *Share) users.SourceFilePermissions {
	perms := link.FilePermissions()
	if link != nil && link.ShareType == "upload" {
		perms.Create = true
	}
	return perms
}

// ClampShareToOwner intersects stored share flags with the owner's current per-source file permissions.
// It does not persist changes; admin owners are left unchanged.
func ClampShareToOwner(owner *users.User, link *Share, sourceName string) users.SourceFilePermissions {
	stored := shareFilePermissionsForClamp(link)
	if owner == nil || link == nil || link.Hash == "" || owner.Permissions.Admin {
		return stored
	}
	ownerPerms, err := owner.FilePermsForSourceName(sourceName)
	if err != nil {
		return users.DenyAllSourceFilePermissions()
	}
	return users.IntersectSourceFilePermissions(ownerPerms, stored)
}

// applyFilePermissionsToShare copies effective permissions onto the in-memory share (request context only).
func applyFilePermissionsToShare(link *Share, perms users.SourceFilePermissions) {
	if link == nil {
		return
	}
	link.DisableFileViewer = !perms.View
	link.DisableDownload = !perms.Download
	link.AllowModify = perms.Modify
	link.AllowDelete = perms.Delete
	link.AllowCreate = perms.Create
	if !perms.View {
		link.EnableOnlyOffice = false
	}
}

// ClampShareInPlace updates link's editable flags to the owner's current permissions (no DB write).
func ClampShareInPlace(owner *users.User, link *Share, sourceName string) {
	if owner == nil || link == nil {
		return
	}
	if link.ShareType == "upload" {
		link.AllowCreate = true
	}
	if owner.Permissions.Admin {
		return
	}
	applyFilePermissionsToShare(link, ClampShareToOwner(owner, link, sourceName))
	ownerPerms, err := owner.FilePermsForSourceName(sourceName)
	if err != nil || !ownerPerms.Modify {
		link.AllowReplacements = false
	}
}

// EffectiveFilePermissions returns share-scoped permissions clamped to the share owner's current access,
// or resolves permissions from the authenticated user when link is nil.
func EffectiveFilePermissions(user *users.User, link *Share, sourceName string) (users.SourceFilePermissions, error) {
	if link != nil && link.Hash != "" {
		return ClampShareToOwner(user, link, sourceName), nil
	}
	if user == nil {
		return users.DenyAllSourceFilePermissions(), fmt.Errorf("user context not set")
	}
	return user.FilePermsForSourceName(sourceName)
}

// ClampShareEditable limits client-requested share flags to what the owner is allowed on the source.
// It returns errors.ErrShareOwnerLacksCreate when shareType is upload but the owner cannot create on the source.
func ClampShareEditable(ownerPerms users.SourceFilePermissions, editable *ShareEditable) error {
	if editable == nil {
		return nil
	}
	editable.AllowModify = editable.AllowModify && ownerPerms.Modify
	editable.AllowCreate = editable.AllowCreate && ownerPerms.Create
	editable.AllowDelete = editable.AllowDelete && ownerPerms.Delete
	editable.AllowReplacements = editable.AllowReplacements && ownerPerms.Modify
	if !ownerPerms.Download {
		editable.DisableDownload = true
	}
	if !ownerPerms.View {
		editable.DisableFileViewer = true
		editable.EnableOnlyOffice = false
	}
	if editable.ShareType == "upload" && !ownerPerms.Create {
		return errors.ErrShareOwnerLacksCreate
	}
	return nil
}