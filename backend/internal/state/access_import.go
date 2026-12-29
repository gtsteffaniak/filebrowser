package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

const accessMigrationVersion = 3

type importHold struct {
	UserID uint64 `json:"userId"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

type importBucket struct {
	sourceID string
	root     string
	actions  access.FileActions
	users    []uint64
}

func importLegacySourceAccess(existing *access.PolicySnapshot) error {
	all, err := GetAllUsers()
	if err != nil {
		return err
	}
	fp := fingerprintUsers(all)
	if existing != nil && existing.Meta.Fingerprint != "" && existing.Meta.Fingerprint == fp && existing.Meta.Initialized {
		return nil
	}

	snap := &access.PolicySnapshot{
		Meta: access.PolicyMeta{
			Fingerprint:      fp,
			MigrationVersion: accessMigrationVersion,
		},
	}

	srcIDs := map[string]string{}
	for _, src := range settings.Config.Server.Sources {
		if src == nil || src.Path == "" {
			continue
		}
		id, idErr := newPolicyID("src")
		if idErr != nil {
			return idErr
		}
		name := src.Name
		if name == "" {
			name = src.Path
		}
		snap.Sources = append(snap.Sources, access.AccessSource{
			ID: id, CanonicalPath: src.Path, DisplayName: name, Active: true,
		})
		srcIDs[src.Path] = id
	}

	adminGID, err := newPolicyID("g")
	if err != nil {
		return err
	}
	snap.Groups = append(snap.Groups, access.AccessGroup{
		ID:          adminGID,
		Name:        access.AdministratorsGroup,
		Origin:      access.OriginSystem,
		ExternalKey: access.AdministratorsGroup,
	})

	buckets := map[string]*importBucket{}
	var holds []importHold
	for _, u := range all {
		uid := access.PolicyUserID(u.ID)
		if u.Permissions.Admin {
			snap.Memberships = append(snap.Memberships, access.AccessMembership{
				UserID: uid, GroupID: adminGID, Provenance: access.OriginSystem,
			})
			// Admins are not imported into migrated-* groups. File access requires
			// an explicit source binding, not the admin flag or frozen JSON scopes.
			continue
		}
		for _, scope := range u.BackendScopes {
			sourceID, ok := srcIDs[scope.Path]
			if !ok {
				holds = append(holds, importHold{UserID: u.ID, Source: scope.Path, Reason: "unknown source"})
				continue
			}
			perms := scope.Permissions
			if perms.IsUnset() && u.BackendSourcePermissions != nil {
				if legacy, ok := u.BackendSourcePermissions[scope.Path]; ok {
					perms = legacy
				}
			}
			if !perms.View && (perms.Download || perms.Create || perms.Modify || perms.Delete) {
				holds = append(holds, importHold{UserID: u.ID, Source: scope.Path, Reason: "view false with other rights"})
				continue
			}
			if !perms.View && !perms.Download && !perms.Create && !perms.Modify && !perms.Delete {
				holds = append(holds, importHold{UserID: u.ID, Source: scope.Path, Reason: "no effective rights"})
				continue
			}
			root := scope.Scope
			if root == "" {
				root = "/"
			}
			actions := access.FileActions{
				Read:     perms.View,
				Download: perms.Download,
				Create:   perms.Create,
				Modify:   perms.Modify,
				Delete:   perms.Delete,
			}
			key := fmt.Sprintf("%s|%s|%t|%t|%t|%t|%t", sourceID, root, actions.Read, actions.Download, actions.Create, actions.Modify, actions.Delete)
			b := buckets[key]
			if b == nil {
				b = &importBucket{sourceID: sourceID, root: root, actions: actions}
				buckets[key] = b
			}
			b.users = append(b.users, u.ID)
		}
	}

	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, key := range keys {
		b := buckets[key]
		gid, err := newPolicyID("g")
		if err != nil {
			return err
		}
		bid, err := newPolicyID("b")
		if err != nil {
			return err
		}
		name := fmt.Sprintf("migrated-%d", i+1)
		snap.Groups = append(snap.Groups, access.AccessGroup{
			ID:          gid,
			Name:        name,
			Origin:      access.OriginMigration,
			ExternalKey: name,
		})
		snap.Bindings = append(snap.Bindings, access.AccessBinding{
			ID: bid, SourceID: b.sourceID, GroupID: gid, RootTemplate: b.root, Actions: b.actions,
		})
		for _, uid := range b.users {
			snap.Memberships = append(snap.Memberships, access.AccessMembership{
				UserID: access.PolicyUserID(uid), GroupID: gid, Provenance: access.OriginMigration,
			})
		}
	}

	if len(holds) > 0 {
		raw, _ := json.Marshal(holds)
		logger.Warningf("source access import omitted %d user/source pairs (never expanded): %s", len(holds), string(raw))
	}

	if err := sqlDb.ReplaceAccessPolicy(0, snap, "0", "legacy-import"); err != nil {
		return err
	}
	logger.Infof("imported group-managed source access: groups=%d bindings=%d holds=%d", len(snap.Groups), len(snap.Bindings), len(holds))
	return nil
}

// upgradeImplicitSourceGrants removes v2.3.0-dev grants that were not an assigned
// group: Administrators source bindings, per-user user-{id} groups, and migrated
// memberships for users who are already in Administrators.
func upgradeImplicitSourceGrants(snap *access.PolicySnapshot) error {
	if snap == nil || sqlDb == nil {
		return nil
	}
	if snap.Meta.MigrationVersion >= accessMigrationVersion {
		return nil
	}
	stripImplicitSourceGrants(snap)
	snap.Meta.MigrationVersion = accessMigrationVersion
	if err := sqlDb.ReplaceAccessPolicy(snap.Meta.Revision, snap, "0", "strip-implicit-grants"); err != nil {
		return err
	}
	logger.Infof("stripped implicit source grants: remaining bindings=%d", len(snap.Bindings))
	return nil
}

func stripImplicitSourceGrants(snap *access.PolicySnapshot) bool {
	if snap == nil {
		return false
	}
	adminGroupIDs := map[string]struct{}{}
	dropGroup := map[string]struct{}{}
	dropBindingsFor := map[string]struct{}{}
	byID := make(map[string]access.AccessGroup, len(snap.Groups))
	for _, g := range snap.Groups {
		byID[g.ID] = g
		if g.Name == access.AdministratorsGroup {
			adminGroupIDs[g.ID] = struct{}{}
			dropBindingsFor[g.ID] = struct{}{}
		}
		if g.Origin == access.OriginLocal && strings.HasPrefix(g.Name, "user-") {
			dropGroup[g.ID] = struct{}{}
		}
	}
	adminUsers := map[string]struct{}{}
	for _, m := range snap.Memberships {
		if _, ok := adminGroupIDs[m.GroupID]; ok {
			adminUsers[m.UserID] = struct{}{}
		}
	}

	var memberships []access.AccessMembership
	remainingMembers := map[string]int{}
	for _, m := range snap.Memberships {
		if _, ok := dropGroup[m.GroupID]; ok {
			continue
		}
		if g, ok := byID[m.GroupID]; ok && g.Origin == access.OriginMigration {
			if _, isAdmin := adminUsers[m.UserID]; isAdmin {
				continue
			}
		}
		memberships = append(memberships, m)
		remainingMembers[m.GroupID]++
	}
	for _, g := range snap.Groups {
		if g.Origin == access.OriginMigration && remainingMembers[g.ID] == 0 {
			dropGroup[g.ID] = struct{}{}
		}
	}

	var groups []access.AccessGroup
	for _, g := range snap.Groups {
		if _, ok := dropGroup[g.ID]; ok {
			continue
		}
		groups = append(groups, g)
	}
	var bindings []access.AccessBinding
	for _, b := range snap.Bindings {
		if _, ok := dropGroup[b.GroupID]; ok {
			continue
		}
		if _, ok := dropBindingsFor[b.GroupID]; ok {
			continue
		}
		bindings = append(bindings, b)
	}
	changed := len(groups) != len(snap.Groups) || len(bindings) != len(snap.Bindings) || len(memberships) != len(snap.Memberships)
	snap.Groups = groups
	snap.Bindings = bindings
	snap.Memberships = memberships
	return changed
}

func fingerprintUsers(all []users.User) string {
	type row struct {
		ID     uint64               `json:"id"`
		Scopes []users.BackendScope `json:"scopes"`
	}
	rows := make([]row, 0, len(all))
	for _, u := range all {
		rows = append(rows, row{ID: u.ID, Scopes: u.BackendScopes})
	}
	raw, _ := json.Marshal(rows)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
