package state

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

var (
	accessPolicyMu       sync.RWMutex
	accessPolicyReloadMu sync.Mutex
	accessPolicy         *access.PolicySnapshot
)

type policyAccessImpl struct{}

// InitAccessPolicy loads group-managed source policy, imports frozen v2.2 scopes once,
// and installs the request-time resolver. BackendScopes in user JSON are never rewritten.
func InitAccessPolicy() error {
	if sqlDb == nil {
		return fmt.Errorf("sqlDb not initialized")
	}
	snap, err := sqlDb.LoadAccessPolicy()
	if err != nil {
		return fmt.Errorf("load access policy: %w", err)
	}
	if !snap.Meta.Initialized {
		if err = importLegacySourceAccess(snap); err != nil {
			return fmt.Errorf("import source access: %w", err)
		}
		snap, err = sqlDb.LoadAccessPolicy()
		if err != nil {
			return fmt.Errorf("reload access policy: %w", err)
		}
	}
	if err = upgradeImplicitSourceGrants(snap); err != nil {
		return fmt.Errorf("upgrade source access: %w", err)
	}
	snap, err = sqlDb.LoadAccessPolicy()
	if err != nil {
		return fmt.Errorf("reload access policy: %w", err)
	}
	if err = ensureConfiguredSources(snap); err != nil {
		return err
	}
	if live := CurrentAccessPolicy(); live != nil {
		snap = live
	}
	setAccessPolicy(snap)
	if err = applyConfigAccessGroups(); err != nil {
		return fmt.Errorf("apply config accessGroups: %w", err)
	}
	if err = reloadAccessPolicy(); err != nil {
		return err
	}
	if !testing.Testing() {
		users.SetPolicyAccess(policyAccessImpl{})
	}
	snap = CurrentAccessPolicy()
	if snap == nil {
		return fmt.Errorf("access policy not published")
	}
	logger.Infof("access policy revision %d initialized=%v sources=%d groups=%d bindings=%d",
		snap.Meta.Revision, snap.Meta.Initialized, len(snap.Sources), len(snap.Groups), len(snap.Bindings))
	return nil
}

// InstallProductionPolicyAccessForTest installs the real group-policy resolver
// for tests that need EffectiveScope/createUserDir behavior.
func InstallProductionPolicyAccessForTest(t testing.TB) {
	t.Helper()
	users.SetPolicyAccess(policyAccessImpl{})
	t.Cleanup(func() { users.SetPolicyAccess(nil) })
}

func setAccessPolicy(snap *access.PolicySnapshot) {
	accessPolicyReloadMu.Lock()
	defer accessPolicyReloadMu.Unlock()
	publishAccessPolicy(snap)
}

func publishAccessPolicy(snap *access.PolicySnapshot) {
	if snap != nil && snap.NeedsIndex() {
		snap.Index()
	}
	accessPolicyMu.Lock()
	accessPolicy = snap
	accessPolicyMu.Unlock()
}

func reloadAccessPolicy() error {
	if sqlDb == nil {
		return fmt.Errorf("sqlDb not initialized")
	}
	accessPolicyReloadMu.Lock()
	defer accessPolicyReloadMu.Unlock()
	snap, err := sqlDb.LoadAccessPolicy()
	if err != nil {
		return err
	}
	publishAccessPolicy(snap)
	return nil
}

// CurrentAccessPolicy returns the in-memory policy snapshot (may be nil).
func CurrentAccessPolicy() *access.PolicySnapshot {
	accessPolicyMu.RLock()
	defer accessPolicyMu.RUnlock()
	return accessPolicy
}

func (policyAccessImpl) ScopeForSourcePath(userID uint64, username, sourcePath string) (string, error) {
	return (policyAccessImpl{}).EffectiveScope(userID, username, sourcePath, "")
}

func (policyAccessImpl) EffectiveScope(userID uint64, username, sourcePath, jsonScope string) (string, error) {
	scope, _, err := resolveSourceAccess(userID, username, sourcePath, jsonScope)
	return scope, err
}

func (policyAccessImpl) HasSourcePath(userID uint64, username, sourcePath string) bool {
	p := CurrentAccessPolicy()
	if len(p.BindingRoots(access.PolicyUserID(userID), sourcePath)) > 0 {
		return true
	}
	if !yamlDefaultEnabledApplies(userID, username) {
		return false
	}
	_, ok := yamlDefaultEnabledActions(sourcePath)
	return ok
}

func (policyAccessImpl) SourcePaths(userID uint64, username string) []string {
	return grantedSourcePaths(userID, username)
}

func (policyAccessImpl) FilePermsForSourcePath(userID uint64, username, sourcePath, jsonScope string) (users.SourceFilePermissions, bool) {
	_, perms, ok := (policyAccessImpl{}).ResolveSource(userID, username, sourcePath, jsonScope)
	return perms, ok
}

func (policyAccessImpl) ResolveSource(userID uint64, username, sourcePath, jsonScope string) (string, users.SourceFilePermissions, bool) {
	scope, d, err := resolveSourceAccess(userID, username, sourcePath, jsonScope)
	if err != nil || !d.OK {
		return "", users.DenyAllSourceFilePermissions(), false
	}
	return scope, users.MarkSourceFilePermissionsConfigured(users.SourceFilePermissions{
		View:     d.Actions.Read,
		Download: d.Actions.Download,
		Create:   d.Actions.Create,
		Modify:   d.Actions.Modify,
		Delete:   d.Actions.Delete,
	}), true
}

func resolveSourceAccess(userID uint64, username, sourcePath, jsonScope string) (string, access.Decision, error) {
	p := CurrentAccessPolicy()
	if p == nil {
		return "", access.Decision{Reason: "no policy"}, fmt.Errorf("scope not found for source %v", sourcePath)
	}
	uid := access.PolicyUserID(userID)
	roots := p.BindingRoots(uid, sourcePath)
	yamlOK := false
	var yamlActions access.FileActions
	if yamlDefaultEnabledApplies(userID, username) {
		yamlActions, yamlOK = yamlDefaultEnabledActions(sourcePath)
	}
	if len(roots) == 0 {
		if !yamlOK {
			return "", access.Decision{Reason: "no matching group binding"}, fmt.Errorf("scope not found for source %v", sourcePath)
		}
		roots = []string{"/"}
	}
	home := ""
	applyHome := false
	if !policyUserIsAdmin(p, uid) {
		home = createUserDirHome(username, sourcePath)
		applyHome = home != ""
	}
	scope := access.ResolveEffectiveScope(roots, jsonScope, home, applyHome)
	if scope == "" {
		return "", access.Decision{Reason: "scope conflict"}, fmt.Errorf("scope not found for source %v", sourcePath)
	}
	ip := utils.IndexPathFromNormalized(scope, true)
	// Path visibility is enforced on listing and item requests. Binding
	// membership must still expose the source when denyByDefault hides `/`.
	d := p.Decide(uid, username, sourcePath, ip, nil)
	if d.OK {
		return scope, d, nil
	}
	if yamlOK {
		return scope, access.Decision{
			OK:      true,
			Browse:  true,
			Actions: yamlActions,
			Root:    "/",
		}, nil
	}
	return scope, d, nil
}

func policyUserIsAdmin(p *access.PolicySnapshot, userID string) bool {
	if p == nil {
		return false
	}
	for _, gid := range p.GroupIDsForUser(userID) {
		g, ok := p.GroupByID(gid)
		if ok && g.Name == access.AdministratorsGroup && g.Origin == access.OriginSystem {
			return true
		}
	}
	return false
}

func createUserDirHome(username, sourcePath string) string {
	src, ok := settings.Config.Server.SourceMap[sourcePath]
	if !ok || src == nil {
		return ""
	}
	if !SourceCreateUserDir(src) {
		return ""
	}
	cleaned := users.CleanUsername(username)
	if cleaned == "" || cleaned == "-" || cleaned == "." {
		return ""
	}
	// defaultUserScope is deprecated and ignored; homes are always /{username}.
	return "/" + cleaned
}

// DecideFileAccess evaluates group bindings, visibility, and action overrides.
func DecideFileAccess(userID uint64, username, sourcePath, indexPath string) access.Decision {
	p := CurrentAccessPolicy()
	if p == nil {
		return access.Decision{Reason: "no policy"}
	}
	ip := utils.IndexPathFromNormalized(indexPath, true)
	d := p.Decide(access.PolicyUserID(userID), username, sourcePath, ip, AccessPermitted)
	if d.OK {
		return d
	}
	if !yamlDefaultEnabledApplies(userID, username) {
		return d
	}
	actions, ok := yamlDefaultEnabledActions(sourcePath)
	if !ok {
		return d
	}
	if !AccessPermitted(sourcePath, ip, username) {
		return access.Decision{Reason: "path not visible"}
	}
	return access.Decision{
		OK:      true,
		Browse:  true,
		Actions: actions,
		Root:    "/",
	}
}

func yamlDefaultEnabledApplies(userID uint64, username string) bool {
	if userID == 0 || username == users.AnonymousUserName {
		return false
	}
	return true
}

func yamlDefaultEnabledSource(sourcePath string) *settings.Source {
	if src, ok := settings.Config.Server.SourceMap[sourcePath]; ok && src != nil {
		return src
	}
	for _, src := range settings.Config.Server.Sources {
		if src != nil && src.Path == sourcePath {
			return src
		}
	}
	return nil
}

func yamlDefaultEnabledActions(sourcePath string) (access.FileActions, bool) {
	src := yamlDefaultEnabledSource(sourcePath)
	if src == nil || src.Config.Disabled || !src.Config.DefaultEnabled {
		return access.FileActions{}, false
	}
	p := settings.NormalizeSourceFilePermissions(src.Config.DefaultPermissions)
	return access.FileActions{
		Read:     p.View,
		Download: p.Download,
		Create:   p.Create,
		Modify:   p.Modify,
		Delete:   p.Delete,
	}, true
}

func yamlDefaultEnabledSourcePaths() []string {
	var out []string
	for _, src := range settings.Config.Server.Sources {
		if src == nil || src.Path == "" || src.Config.Disabled || !src.Config.DefaultEnabled {
			continue
		}
		out = append(out, src.Path)
	}
	return out
}

func grantedSourcePaths(userID uint64, username string) []string {
	bound := CurrentAccessPolicy().BoundSources(access.PolicyUserID(userID))
	seen := make(map[string]struct{}, len(bound)+len(settings.Config.Server.Sources))
	out := make([]string, 0, len(bound)+len(settings.Config.Server.Sources))
	for _, path := range bound {
		if path == "" {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		out = append(out, path)
	}
	if !yamlDefaultEnabledApplies(userID, username) {
		return out
	}
	for _, path := range yamlDefaultEnabledSourcePaths() {
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		out = append(out, path)
	}
	return out
}

func ensureConfiguredSources(snap *access.PolicySnapshot) error {
	if snap == nil {
		return nil
	}
	byPath := make(map[string]access.AccessSource, len(snap.Sources))
	for _, s := range snap.Sources {
		byPath[s.CanonicalPath] = s
	}
	changed := false
	for _, src := range settings.Config.Server.Sources {
		if src == nil || src.Path == "" {
			continue
		}
		if _, ok := byPath[src.Path]; ok {
			continue
		}
		id, err := newPolicyID("src")
		if err != nil {
			return err
		}
		name := src.Name
		if name == "" {
			name = src.Path
		}
		snap.Sources = append(snap.Sources, access.AccessSource{
			ID:            id,
			CanonicalPath: src.Path,
			DisplayName:   name,
			Active:        true,
		})
		changed = true
	}
	if !changed {
		return nil
	}
	if err := sqlDb.ReplaceAccessPolicy(snap.Meta.Revision, snap, "0", "ensure-sources"); err != nil {
		return fmt.Errorf("ensure configured sources: %w", err)
	}
	return reloadAccessPolicy()
}

func newPolicyID(prefix string) (string, error) {
	n, err := utils.RandomUint64ID()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%d", prefix, n), nil
}

// FilterUsedProviderGroups keeps claim names that FileBrowser actually uses:
// adminGroup, login userGroups, provider-origin groups, bound source groups,
// and path-ACL group names.
func FilterUsedProviderGroups(origin string, claim []string) []string {
	used := usedProviderGroupNames(origin)
	if len(used) == 0 {
		return nil
	}
	var out []string
	seen := map[string]struct{}{}
	for _, key := range claim {
		key = strings.TrimSpace(key)
		if !access.IsUsableSyncedGroupName(key) {
			continue
		}
		lk := strings.ToLower(key)
		if _, ok := used[lk]; !ok {
			continue
		}
		if _, dup := seen[lk]; dup {
			continue
		}
		seen[lk] = struct{}{}
		out = append(out, key)
	}
	return out
}

// ProviderNeedsGroups reports whether login, admin, source grants, or path ACLs
// consult groups for this origin.
func ProviderNeedsGroups(origin string) bool {
	return len(usedProviderGroupNames(origin)) > 0
}

func usedProviderGroupNames(origin string) map[string]string {
	used := map[string]string{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		k := strings.ToLower(name)
		if _, ok := used[k]; !ok {
			used[k] = name
		}
	}
	switch origin {
	case access.OriginOIDC:
		add(settings.Config.Auth.Methods.OidcAuth.AdminGroup)
		for _, g := range settings.Config.Auth.Methods.OidcAuth.UserGroups {
			add(g)
		}
	case access.OriginLDAP:
		add(settings.Config.Auth.Methods.LdapAuth.AdminGroup)
		for _, g := range settings.Config.Auth.Methods.LdapAuth.UserGroups {
			add(g)
		}
	case access.OriginJWT:
		add(settings.Config.Auth.Methods.JwtAuth.AdminGroup)
		for _, g := range settings.Config.Auth.Methods.JwtAuth.UserGroups {
			add(g)
		}
	case access.OriginProxy:
		add(settings.Config.Auth.Methods.ProxyAuth.AdminGroup)
		for _, g := range settings.Config.Auth.Methods.ProxyAuth.UserGroups {
			add(g)
		}
	}
	p := CurrentAccessPolicy()
	if p != nil {
		bound := map[string]struct{}{}
		for _, b := range p.Bindings {
			bound[b.GroupID] = struct{}{}
		}
		for _, g := range p.Groups {
			if g.Inactive || g.Origin == access.OriginSystem {
				continue
			}
			if g.Origin == origin {
				add(g.Name)
				add(g.ExternalKey)
			}
			if _, ok := bound[g.ID]; ok {
				add(g.Name)
				add(g.ExternalKey)
			}
		}
	}
	if accessDb != nil {
		for _, name := range accessDb.PathACLGroupNames() {
			add(name)
		}
	}
	return used
}

func providerRevokeNames(origin string) map[string]struct{} {
	used := usedProviderGroupNames(origin)
	names := make(map[string]struct{}, len(used))
	for k := range used {
		names[k] = struct{}{}
	}
	return names
}

func groupNameMatches(g access.AccessGroup, key string) bool {
	key = strings.TrimSpace(key)
	return strings.EqualFold(g.Name, key) || strings.EqualFold(g.ExternalKey, key)
}

// SyncProviderMemberships updates access_memberships for one origin without touching
// unrelated local groups. An omitted or empty claim is an empty used-group list.
func SyncProviderMemberships(userID uint64, origin, providerID string, groupKeys []string, present bool) error {
	if sqlDb == nil {
		return nil
	}
	if !present {
		groupKeys = nil
	}
	p := CurrentAccessPolicy()
	if p == nil {
		return nil
	}
	uid := access.PolicyUserID(userID)
	want := map[string]struct{}{}
	for _, key := range groupKeys {
		if !access.IsUsableSyncedGroupName(key) {
			continue
		}
		gid, err := sqlDb.EnsureAccessGroup(access.AccessGroup{
			Name:        key,
			Origin:      origin,
			ProviderID:  providerID,
			ExternalKey: key,
		})
		if err != nil {
			return err
		}
		want[gid] = struct{}{}
		if err := sqlDb.UpsertAccessMembership(uid, gid, origin); err != nil {
			return err
		}
		mapped := 0
		for _, g := range p.Groups {
			if g.Inactive || g.Origin == access.OriginSystem {
				continue
			}
			if !groupNameMatches(g, key) {
				continue
			}
			if g.Origin != origin && g.Origin != access.OriginLocal && g.Origin != access.OriginMigration {
				continue
			}
			mapped++
			if mapped > 1 && g.Origin != origin {
				return fmt.Errorf("ambiguous group name %q", key)
			}
			want[g.ID] = struct{}{}
			if err := sqlDb.UpsertAccessMembership(uid, g.ID, origin); err != nil {
				return err
			}
		}
	}
	revoke := providerRevokeNames(origin)
	for _, m := range p.Memberships {
		if m.UserID != uid {
			continue
		}
		if _, keep := want[m.GroupID]; keep {
			continue
		}
		g, ok := p.GroupByID(m.GroupID)
		if !ok || g.Origin == access.OriginSystem {
			continue
		}
		drop := g.Origin == origin || m.Provenance == origin
		if !drop {
			if _, named := revoke[strings.ToLower(g.Name)]; named {
				drop = true
			}
			if _, named := revoke[strings.ToLower(g.ExternalKey)]; named {
				drop = true
			}
		}
		if !drop {
			continue
		}
		if err := sqlDb.DeleteAccessMembership(uid, m.GroupID); err != nil {
			return err
		}
	}
	return reloadAccessPolicy()
}

// SyncAdministratorsMembership adds or removes the protected Administrators group row.
func SyncAdministratorsMembership(userID uint64, isAdmin bool) error {
	if sqlDb == nil {
		return nil
	}
	gid, err := sqlDb.EnsureAccessGroup(access.AccessGroup{
		Name:        access.AdministratorsGroup,
		Origin:      access.OriginSystem,
		ProviderID:  "",
		ExternalKey: access.AdministratorsGroup,
	})
	if err != nil {
		return err
	}
	uid := access.PolicyUserID(userID)
	if isAdmin {
		if err := sqlDb.UpsertAccessMembership(uid, gid, access.OriginSystem); err != nil {
			return err
		}
	} else {
		if err := sqlDb.DeleteAccessMembership(uid, gid); err != nil {
			return err
		}
	}
	return reloadAccessPolicy()
}

// UserHasBoundSources reports whether the user can enter any source via group
// bindings or YAML defaultEnabled.
func UserHasBoundSources(userID uint64) bool {
	return len(grantedSourcePaths(userID, "")) > 0
}

func policyGroupNamesForUsername(username string) []string {
	p := CurrentAccessPolicy()
	if p == nil || username == "" {
		return nil
	}
	u, err := GetUserByUsername(username)
	if err != nil {
		return nil
	}
	var names []string
	for _, gid := range p.GroupIDsForUser(access.PolicyUserID(u.ID)) {
		g, ok := p.GroupByID(gid)
		if !ok || g.Inactive {
			continue
		}
		names = append(names, g.Name)
	}
	return names
}

func mergePolicyGroupNames(dst, extra []string) []string {
	seen := make(map[string]struct{}, len(dst)+len(extra))
	for _, n := range dst {
		seen[n] = struct{}{}
	}
	for _, n := range extra {
		if n == "" {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		dst = append(dst, n)
	}
	return dst
}

// SyncEditablePolicyMemberships applies User-editor group changes to local and
// migration policy memberships. System and IdP groups are left unchanged.
func SyncEditablePolicyMemberships(username string, groupNames []string) error {
	if sqlDb == nil {
		return nil
	}
	p := CurrentAccessPolicy()
	if p == nil {
		return nil
	}
	u, err := GetUserByUsername(username)
	if err != nil {
		return err
	}
	want := make(map[string]struct{}, len(groupNames))
	for _, n := range groupNames {
		n = strings.TrimSpace(n)
		if n != "" {
			want[n] = struct{}{}
		}
	}
	uid := access.PolicyUserID(u.ID)
	inGroup := make(map[string]struct{})
	for _, gid := range p.GroupIDsForUser(uid) {
		inGroup[gid] = struct{}{}
	}
	changed := false
	for _, g := range p.Groups {
		if g.Inactive {
			continue
		}
		if g.Origin != access.OriginLocal && g.Origin != access.OriginMigration {
			continue
		}
		_, should := want[g.Name]
		_, member := inGroup[g.ID]
		if should && !member {
			if err := sqlDb.UpsertAccessMembership(uid, g.ID, g.Origin); err != nil {
				return err
			}
			changed = true
		}
		if !should && member {
			if err := sqlDb.DeleteAccessMembership(uid, g.ID); err != nil {
				return err
			}
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return reloadAccessPolicy()
}

// EnsurePolicyFromUserScopes mirrors BackendScopes into a local group binding.
// It does not rewrite user JSON. Used on create and by tests that change in-memory scopes.
func EnsurePolicyFromUserScopes(user *users.User) error {
	return ensureUserPolicyFromScopes(user)
}

func ensureUserPolicyFromScopes(user *users.User) error {
	if user == nil || sqlDb == nil || len(user.BackendScopes) == 0 {
		return nil
	}
	p := CurrentAccessPolicy()
	if p == nil {
		return nil
	}
	gid, err := sqlDb.EnsureAccessGroup(access.AccessGroup{
		Name:        fmt.Sprintf("user-%d", user.ID),
		Origin:      access.OriginLocal,
		ExternalKey: fmt.Sprintf("user-%d", user.ID),
	})
	if err != nil {
		return err
	}
	uid := access.PolicyUserID(user.ID)
	if err := sqlDb.UpsertAccessMembership(uid, gid, access.OriginLocal); err != nil {
		return err
	}
	byPath := make(map[string]access.AccessSource, len(p.Sources))
	for _, s := range p.Sources {
		byPath[s.CanonicalPath] = s
	}
	for _, scope := range user.BackendScopes {
		src, ok := byPath[scope.Path]
		if !ok {
			id, err := sqlDb.EnsureAccessSource(scope.Path, scope.Path)
			if err != nil {
				return err
			}
			src = access.AccessSource{ID: id, CanonicalPath: scope.Path, DisplayName: scope.Path, Active: true}
			byPath[scope.Path] = src
		}
		root := scope.Scope
		if root == "" {
			root = "/"
		}
		perms := scope.Permissions
		actions := access.FileActions{
			Read:     perms.View,
			Download: perms.Download,
			Create:   perms.Create,
			Modify:   perms.Modify,
			Delete:   perms.Delete,
		}
		if !actions.Read && !actions.Download && !actions.Create && !actions.Modify && !actions.Delete {
			continue
		}
		if err := sqlDb.DeleteAccessBindings(src.ID, gid); err != nil {
			return err
		}
		if err := sqlDb.EnsureAccessBinding(src.ID, gid, root, actions); err != nil {
			return err
		}
	}
	return reloadAccessPolicy()
}
