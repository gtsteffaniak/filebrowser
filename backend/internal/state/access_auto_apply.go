package state

import (
	"fmt"
	"strings"
	"sync"
	"unicode"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

var (
	autoApplyMu       sync.RWMutex
	autoApplyGroupIDs = map[string]struct{}{}
)

func setAutoApplyGroupIDs(ids map[string]struct{}) {
	autoApplyMu.Lock()
	defer autoApplyMu.Unlock()
	autoApplyGroupIDs = ids
	if autoApplyGroupIDs == nil {
		autoApplyGroupIDs = map[string]struct{}{}
	}
}

func isAutoApplyGroupID(id string) bool {
	autoApplyMu.RLock()
	defer autoApplyMu.RUnlock()
	_, ok := autoApplyGroupIDs[id]
	return ok
}

func autoApplyGroupIDList() []string {
	autoApplyMu.RLock()
	defer autoApplyMu.RUnlock()
	out := make([]string, 0, len(autoApplyGroupIDs))
	for id := range autoApplyGroupIDs {
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

func convertedDefaultPermissionsGroupName(sourceName string) string {
	clean := cleanAccessGroupSourceName(sourceName)
	if clean == "" {
		clean = "source"
	}
	return "defaultPermissions-" + clean
}

func cleanAccessGroupSourceName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func fileActionsFromDefaultPermissions(p *users.SourceFilePermissions) access.FileActions {
	acts := settings.EffectiveSourceFilePermissions(p)
	return access.FileActions{
		Read:     acts.View,
		Download: acts.Download,
		Create:   acts.Create,
		Modify:   acts.Modify,
		Delete:   acts.Delete,
	}
}

func convertedDefaultActions(src *settings.Source) access.FileActions {
	if src == nil {
		return access.FileActions{}
	}
	if p, ok := yamlConvertedPermissions(src.Path); ok {
		return fileActionsFromDefaultPermissions(p)
	}
	return fileActionsFromDefaultPermissions(src.Config.DefaultPermissions)
}

var (
	yamlDefaultPermsMu     sync.Mutex
	yamlDefaultPermsPaths  = map[string]struct{}{}
	yamlDefaultPermsByPath = map[string]*users.SourceFilePermissions{}
)

// CaptureYAMLDefaultPermissionSources records YAML defaultEnabled/defaultPermissions
// before global source defaults are copied onto every source. view maps to Read.
func CaptureYAMLDefaultPermissionSources() {
	yamlDefaultPermsMu.Lock()
	defer yamlDefaultPermsMu.Unlock()
	yamlDefaultPermsPaths = map[string]struct{}{}
	yamlDefaultPermsByPath = map[string]*users.SourceFilePermissions{}
	for _, src := range settings.Config.Server.Sources {
		if src == nil || src.Path == "" {
			continue
		}
		p := src.Config.DefaultPermissions
		if p != nil {
			cp := *p
			yamlDefaultPermsPaths[src.Path] = struct{}{}
			yamlDefaultPermsByPath[src.Path] = &cp
			continue
		}
		if src.Config.DefaultEnabled {
			yamlDefaultPermsByPath[src.Path] = nil
		}
	}
}

func yamlConvertedPermissions(path string) (*users.SourceFilePermissions, bool) {
	yamlDefaultPermsMu.Lock()
	defer yamlDefaultPermsMu.Unlock()
	p, ok := yamlDefaultPermsByPath[path]
	return p, ok
}

func sourceHadYAMLDefaultPermissions(path string) bool {
	yamlDefaultPermsMu.Lock()
	defer yamlDefaultPermsMu.Unlock()
	_, ok := yamlDefaultPermsPaths[path]
	return ok
}

func sourceWantsDeprecatedDefaultConversion(src *settings.Source) bool {
	if src == nil || src.Config.Disabled {
		return false
	}
	if src.Config.DefaultEnabled {
		return true
	}
	return sourceHadYAMLDefaultPermissions(src.Path)
}

func markAutoApplyGroup(autoIDs map[string]struct{}, groupName string) {
	if isSystemAdministratorsName(groupName) {
		logger.Warningf("accessGroups defaultEnabled is ignored for the system %s group", access.AdministratorsGroup)
		return
	}
	gid := policyGroupIDForConfig(CurrentAccessPolicy(), groupName)
	if gid == "" {
		return
	}
	g, ok := CurrentAccessPolicy().GroupByID(gid)
	if ok && g.Origin == access.OriginSystem {
		logger.Warningf("accessGroups defaultEnabled is ignored for system group %q", g.Name)
		return
	}
	autoIDs[gid] = struct{}{}
}

// ApplyYAMLAccessGroups upserts config.yaml accessGroups and converts deprecated
// root defaultEnabled/defaultPermissions into auto-apply groups.
func ApplyYAMLAccessGroups() error {
	return applyConfigAccessGroups()
}

func applyConfigAccessGroups() error {
	autoIDs := map[string]struct{}{}
	convertedNames := map[string]string{}
	for _, src := range settings.Config.Server.Sources {
		if src == nil {
			continue
		}
		name := src.Name
		if name == "" {
			name = src.Path
		}
		if sourceWantsDeprecatedDefaultConversion(src) {
			groupName := convertedDefaultPermissionsGroupName(name)
			if other, ok := convertedNames[groupName]; ok {
				return fmt.Errorf("converted group name %q collides for sources %q and %q; rename a source", groupName, other, name)
			}
			convertedNames[groupName] = name
			if err := upsertConfigSourceBinding(name, groupName, convertedDefaultActions(src)); err != nil {
				return fmt.Errorf("source %q converted group %q: %w", name, groupName, err)
			}
			markAutoApplyGroup(autoIDs, groupName)
			logger.Warningf("source %q: defaultEnabled/defaultPermissions are deprecated; converted to group %q. Move this grant into accessGroups with defaultEnabled: true and manage members in Settings → Access", name, groupName)
		}
		for group, acts := range src.Config.AccessGroups {
			group = strings.TrimSpace(group)
			if group == "" {
				return fmt.Errorf("accessGroups on source %q: empty group name", name)
			}
			if err := upsertConfigSourceBinding(name, group, access.FileActions{
				Read:     acts.Read,
				Download: acts.Download,
				Create:   acts.Create,
				Modify:   acts.Modify,
				Delete:   acts.Delete,
			}); err != nil {
				return fmt.Errorf("source %q group %q: %w", name, group, err)
			}
			if acts.DefaultEnabled {
				markAutoApplyGroup(autoIDs, group)
			}
		}
	}
	setAutoApplyGroupIDs(autoIDs)
	return EnsureAutoApplyMembershipsForAllUsers()
}

func skipAutoApplyUser(userID uint64, username string) bool {
	return userID == 0 || username == users.AnonymousUserName
}

// EnsureAutoApplyMemberships adds the user to every YAML auto-apply group.
func EnsureAutoApplyMemberships(userID uint64, username string) error {
	if sqlDb == nil || skipAutoApplyUser(userID, username) {
		return nil
	}
	uid := access.PolicyUserID(userID)
	for _, gid := range autoApplyGroupIDList() {
		if userHasNonAutoApplyBindingOnGroupSources(uid, gid) {
			continue
		}
		if err := sqlDb.InsertAccessMembershipIfAbsent(uid, gid, access.OriginLocal); err != nil {
			return err
		}
	}
	return reloadAccessPolicy()
}

// EnsureAutoApplyMembershipsForAllUsers applies YAML auto-apply groups to every real user.
func EnsureAutoApplyMembershipsForAllUsers() error {
	if sqlDb == nil {
		return nil
	}
	gids := autoApplyGroupIDList()
	if len(gids) == 0 {
		return nil
	}
	list, err := GetAllUsers()
	if err != nil {
		return err
	}
	for i := range list {
		u := &list[i]
		if skipAutoApplyUser(u.ID, u.Username) {
			continue
		}
		uid := access.PolicyUserID(u.ID)
		for _, gid := range gids {
			if userHasNonAutoApplyBindingOnGroupSources(uid, gid) {
				continue
			}
			if err := sqlDb.InsertAccessMembershipIfAbsent(uid, gid, access.OriginLocal); err != nil {
				return err
			}
		}
	}
	return reloadAccessPolicy()
}

func userHasNonAutoApplyBindingOnGroupSources(userID, autoGroupID string) bool {
	p := CurrentAccessPolicy()
	if p == nil || autoGroupID == "" {
		return false
	}
	sources := map[string]struct{}{}
	for _, b := range p.Bindings {
		if b.GroupID == autoGroupID {
			sources[b.SourceID] = struct{}{}
		}
	}
	if len(sources) == 0 {
		return false
	}
	for sourceID := range sources {
		for _, b := range p.BindingsForUserSource(userID, sourceID) {
			if b.GroupID != autoGroupID && !isAutoApplyGroupID(b.GroupID) {
				return true
			}
		}
	}
	return false
}

func sourceAutoApplyBinding(p *access.PolicySnapshot, sourcePath string) (access.FileActions, bool) {
	if p == nil {
		return access.FileActions{}, false
	}
	pol, ok := policySourceByPath(p, sourcePath)
	if !ok {
		return access.FileActions{}, false
	}
	for _, b := range p.Bindings {
		if b.SourceID != pol.ID || !isAutoApplyGroupID(b.GroupID) {
			continue
		}
		return b.Actions, true
	}
	return access.FileActions{}, false
}
