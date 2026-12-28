package state

import (
	"fmt"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// AccessSourceCatalogEntry is one configured source as seen by an admin,
// including sources they cannot browse.
type AccessSourceCatalogEntry struct {
	Name             string `json:"name"`
	Path             string `json:"path"`
	BindingCount     int    `json:"bindingCount"`
	CanBrowse        bool   `json:"canBrowse"`
	DefaultUserScope string `json:"defaultUserScope"`
	CreateUserDir    bool   `json:"createUserDir"`
}

// AccessBindingView is a group binding on a source.
type AccessBindingView struct {
	ID      string             `json:"id"`
	Group   string             `json:"group"`
	Root    string             `json:"root"`
	Actions access.FileActions `json:"actions"`
}

// AccessSourceCatalog lists every configured source with binding counts.
func AccessSourceCatalog(userID uint64) []AccessSourceCatalogEntry {
	p := CurrentAccessPolicy()
	uid := access.PolicyUserID(userID)
	byPath := map[string]access.AccessSource{}
	bindCount := map[string]int{}
	if p != nil {
		for _, s := range p.Sources {
			byPath[s.CanonicalPath] = s
		}
		for _, b := range p.Bindings {
			bindCount[b.SourceID]++
		}
	}
	var out []AccessSourceCatalogEntry
	for _, src := range settings.Config.Server.Sources {
		if src == nil || src.Path == "" {
			continue
		}
		name := src.Name
		if name == "" {
			name = src.Path
		}
		entry := AccessSourceCatalogEntry{
			Name:             name,
			Path:             src.Path,
			DefaultUserScope: SourceDefaultUserScope(src),
			CreateUserDir:    SourceCreateUserDir(src),
		}
		if pol, ok := byPath[src.Path]; ok {
			entry.BindingCount = bindCount[pol.ID]
			entry.CanBrowse = len(p.BindingRoots(uid, src.Path)) > 0
		}
		out = append(out, entry)
	}
	return out
}

// ListSourceBindings returns policy bindings for a configured source name.
func ListSourceBindings(sourceName string) ([]AccessBindingView, error) {
	src, err := configuredSource(sourceName)
	if err != nil {
		return nil, err
	}
	p := CurrentAccessPolicy()
	if p == nil {
		return []AccessBindingView{}, nil
	}
	pol, ok := policySourceByPath(p, src.Path)
	if !ok {
		return []AccessBindingView{}, nil
	}
	var out []AccessBindingView
	for _, b := range p.Bindings {
		if b.SourceID != pol.ID {
			continue
		}
		g, ok := p.GroupByID(b.GroupID)
		if !ok || g.Inactive {
			continue
		}
		root := b.RootTemplate
		if root == "" {
			root = "/"
		}
		out = append(out, AccessBindingView{
			ID:      b.ID,
			Group:   g.Name,
			Root:    root,
			Actions: b.Actions,
		})
	}
	return out, nil
}

// UpsertSourceBinding creates the group if needed and writes a source binding.
func UpsertSourceBinding(sourceName, groupName string, actions access.FileActions, members []string, membersSet bool) error {
	if sqlDb == nil {
		return fmt.Errorf("database not initialized")
	}
	src, err := configuredSource(sourceName)
	if err != nil {
		return err
	}
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		return fmt.Errorf("group is required")
	}
	existed := GroupExists(groupName)
	if !existed {
		if _, nerr := access.NormalizeGroupName(groupName); nerr != nil {
			return nerr
		}
	}
	display := src.Name
	if display == "" {
		display = src.Path
	}
	sourceID, err := sqlDb.EnsureAccessSource(src.Path, display)
	if err != nil {
		return err
	}
	gid, err := ensureNamedPolicyGroup(groupName)
	if err != nil {
		return err
	}
	p := CurrentAccessPolicy()
	roots := existingBindingRoots(p, sourceID, gid)
	if len(roots) == 0 {
		roots = []string{"/"}
	}
	for _, root := range roots {
		if err := sqlDb.EnsureAccessBinding(sourceID, gid, root, actions); err != nil {
			return err
		}
	}
	if groupName != access.AdministratorsGroup {
		if membersSet {
			if members == nil {
				members = []string{}
			}
			if err := SetGroupMembers(groupName, members); err != nil {
				return err
			}
			return nil
		}
		if !existed {
			if members == nil {
				members = []string{}
			}
			if err := SetGroupMembers(groupName, members); err != nil {
				return err
			}
			return nil
		}
	}
	return reloadAccessPolicy()
}

func existingBindingRoots(p *access.PolicySnapshot, sourceID, groupID string) []string {
	if p == nil {
		return nil
	}
	seen := map[string]struct{}{}
	var roots []string
	for _, b := range p.Bindings {
		if b.SourceID != sourceID || b.GroupID != groupID {
			continue
		}
		root := b.RootTemplate
		if root == "" {
			root = "/"
		}
		if _, ok := seen[root]; ok {
			continue
		}
		seen[root] = struct{}{}
		roots = append(roots, root)
	}
	return roots
}

// DeleteSourceBinding removes every binding for the group on a source.
func DeleteSourceBinding(sourceName, groupName string) error {
	if sqlDb == nil {
		return fmt.Errorf("database not initialized")
	}
	src, err := configuredSource(sourceName)
	if err != nil {
		return err
	}
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		return fmt.Errorf("group is required")
	}
	p := CurrentAccessPolicy()
	if p == nil {
		return fmt.Errorf("source not found: %s", sourceName)
	}
	pol, ok := policySourceByPath(p, src.Path)
	if !ok {
		return fmt.Errorf("source not found: %s", sourceName)
	}
	gid, ok := policyGroupIDByName(p, groupName)
	if !ok {
		return fmt.Errorf("group not found: %s", groupName)
	}
	if err := sqlDb.DeleteAccessBindings(pol.ID, gid); err != nil {
		return err
	}
	return reloadAccessPolicy()
}

func policySourceByPath(p *access.PolicySnapshot, path string) (access.AccessSource, bool) {
	if p == nil {
		return access.AccessSource{}, false
	}
	for _, s := range p.Sources {
		if s.CanonicalPath == path {
			return s, true
		}
	}
	return access.AccessSource{}, false
}

func applyConfigGroupAccess() error {
	for _, src := range settings.Config.Server.Sources {
		if src == nil || len(src.Config.GroupAccess) == 0 {
			continue
		}
		name := src.Name
		if name == "" {
			name = src.Path
		}
		for group, acts := range src.Config.GroupAccess {
			group = strings.TrimSpace(group)
			if group == "" {
				return fmt.Errorf("groupAccess on source %q: empty group name", name)
			}
			if err := UpsertSourceBinding(name, group, access.FileActions{
				Read:     acts.Read,
				Download: acts.Download,
				Create:   acts.Create,
				Modify:   acts.Modify,
				Delete:   acts.Delete,
			}, nil, false); err != nil {
				return fmt.Errorf("source %q group %q: %w", name, group, err)
			}
		}
	}
	return nil
}

func configuredSource(name string) (*settings.Source, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("source is required")
	}
	if src, ok := settings.Config.Server.NameToSource[name]; ok && src != nil {
		return src, nil
	}
	for _, src := range settings.Config.Server.Sources {
		if src != nil && (src.Name == name || src.Path == name) {
			return src, nil
		}
	}
	return nil, fmt.Errorf("source not found: %s", name)
}

func ensureNamedPolicyGroup(name string) (string, error) {
	p := CurrentAccessPolicy()
	if id, ok := policyGroupIDByName(p, name); ok {
		return id, nil
	}
	origin := access.OriginLocal
	if name == access.AdministratorsGroup {
		origin = access.OriginSystem
	}
	return sqlDb.EnsureAccessGroup(access.AccessGroup{
		Name:        name,
		Origin:      origin,
		ExternalKey: name,
	})
}

func policyGroupIDByName(p *access.PolicySnapshot, name string) (string, bool) {
	if p == nil {
		return "", false
	}
	fallback := ""
	for _, g := range p.Groups {
		if g.Inactive || g.Name != name {
			continue
		}
		if g.Origin == access.OriginSystem {
			return g.ID, true
		}
		fallback = g.ID
	}
	if fallback != "" {
		return fallback, true
	}
	return "", false
}

func replaceLocalPolicyMembers(groupName string, usernames []string) error {
	if sqlDb == nil {
		return nil
	}
	gid, err := ensureNamedPolicyGroup(groupName)
	if err != nil {
		return err
	}
	keep := map[string]struct{}{}
	for _, username := range usernames {
		username = strings.TrimSpace(username)
		if username == "" {
			continue
		}
		u, err := GetUserByUsername(username)
		if err != nil {
			if err == errors.ErrNotExist {
				continue
			}
			return err
		}
		uid := access.PolicyUserID(u.ID)
		keep[uid] = struct{}{}
		if err := sqlDb.UpsertAccessMembership(uid, gid, access.OriginLocal); err != nil {
			return err
		}
	}
	p := CurrentAccessPolicy()
	if p != nil {
		for _, m := range p.Memberships {
			if m.GroupID != gid {
				continue
			}
			if m.Provenance != access.OriginLocal && m.Provenance != access.OriginMigration {
				continue
			}
			if _, ok := keep[m.UserID]; ok {
				continue
			}
			if err := sqlDb.DeleteAccessMembership(m.UserID, gid); err != nil {
				return err
			}
		}
	}
	return reloadAccessPolicy()
}

func addPolicyMemberByUsername(groupName, username string) error {
	if sqlDb == nil {
		return nil
	}
	u, err := GetUserByUsername(username)
	if err != nil {
		if err == errors.ErrNotExist {
			return reloadAccessPolicy()
		}
		return err
	}
	gid, err := ensureNamedPolicyGroup(groupName)
	if err != nil {
		return err
	}
	if err := sqlDb.UpsertAccessMembership(access.PolicyUserID(u.ID), gid, access.OriginLocal); err != nil {
		return err
	}
	return reloadAccessPolicy()
}

func removePolicyMemberByUsername(groupName, username string) error {
	if sqlDb == nil {
		return nil
	}
	u, err := GetUserByUsername(username)
	if err != nil {
		if err == errors.ErrNotExist {
			return reloadAccessPolicy()
		}
		return err
	}
	p := CurrentAccessPolicy()
	gid, ok := policyGroupIDByName(p, groupName)
	if !ok {
		return reloadAccessPolicy()
	}
	if err := sqlDb.DeleteAccessMembership(access.PolicyUserID(u.ID), gid); err != nil {
		return err
	}
	return reloadAccessPolicy()
}

func deletePolicyGroupByName(groupName string) error {
	if sqlDb == nil {
		return nil
	}
	p := CurrentAccessPolicy()
	gid, ok := policyGroupIDByName(p, groupName)
	if !ok {
		return reloadAccessPolicy()
	}
	if err := sqlDb.DeleteAccessGroup(gid); err != nil {
		return err
	}
	return reloadAccessPolicy()
}
