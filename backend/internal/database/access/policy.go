package access

import (
	"strconv"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
)

const (
	OriginLocal           = "local"
	OriginOIDC            = "oidc"
	OriginLDAP            = "ldap"
	OriginJWT             = "jwt"
	OriginProxy           = "proxy"
	OriginMigration       = "migration"
	OriginSystem          = "system"
	AdministratorsGroup   = "Administrators"
	SettingAccessPolicy   = "accessPolicy"
	PrincipalUser         = "user"
	PrincipalGroup        = "group"
	ChoiceInherit         = "inherit"
	ChoiceAllow           = "allow"
	ChoiceDeny            = "deny"
)

// FileActions are the v2.3 per-path file operations. Browse (listing) is
// membership plus path visibility, not an action bit.
type FileActions struct {
	Read     bool `json:"read"`
	Download bool `json:"download"`
	Create   bool `json:"create"`
	Modify   bool `json:"modify"`
	Delete   bool `json:"delete"`
}

func (a FileActions) Allows(op string) bool {
	switch strings.ToLower(op) {
	case "browse", "list", "propfind":
		return true
	case "read":
		return a.Read
	case "download":
		return a.Download
	case "create":
		return a.Create
	case "modify":
		return a.Modify
	case "delete":
		return a.Delete
	default:
		return false
	}
}

func UnionActions(dst, src FileActions) FileActions {
	return FileActions{
		Read:     dst.Read || src.Read,
		Download: dst.Download || src.Download,
		Create:   dst.Create || src.Create,
		Modify:   dst.Modify || src.Modify,
		Delete:   dst.Delete || src.Delete,
	}
}

// ActionOverride is Inherit/Allow/Deny per action. Empty is Inherit.
type ActionOverride struct {
	Read     string `json:"read,omitempty"`
	Download string `json:"download,omitempty"`
	Create   string `json:"create,omitempty"`
	Modify   string `json:"modify,omitempty"`
	Delete   string `json:"delete,omitempty"`
}

func (o ActionOverride) apply(base FileActions) FileActions {
	return FileActions{
		Read:     applyChoice(o.Read, base.Read),
		Download: applyChoice(o.Download, base.Download),
		Create:   applyChoice(o.Create, base.Create),
		Modify:   applyChoice(o.Modify, base.Modify),
		Delete:   applyChoice(o.Delete, base.Delete),
	}
}

func applyChoice(choice string, inherited bool) bool {
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case ChoiceAllow:
		return true
	case ChoiceDeny:
		return false
	default:
		return inherited
	}
}

type AccessSource struct {
	ID            string `json:"id"`
	CanonicalPath string `json:"canonicalPath"`
	DisplayName   string `json:"displayName"`
	Active        bool   `json:"active"`
}

type AccessGroup struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Origin      string `json:"origin"`
	ProviderID  string `json:"providerId"`
	ExternalKey string `json:"externalKey"`
	Inactive    bool   `json:"inactive"`
}

type AccessMembership struct {
	UserID     string `json:"userId"`
	GroupID    string `json:"groupId"`
	Provenance string `json:"provenance"`
}

type AccessBinding struct {
	ID           string      `json:"id"`
	SourceID     string      `json:"sourceId"`
	GroupID      string      `json:"groupId"`
	RootTemplate string      `json:"rootTemplate"`
	Actions      FileActions `json:"actions"`
}

type AccessOverride struct {
	SourceID      string         `json:"sourceId"`
	Path          string         `json:"path"`
	PrincipalKind string         `json:"principalKind"`
	PrincipalID   string         `json:"principalId"`
	Actions       ActionOverride `json:"actions"`
}

type PolicyMeta struct {
	Initialized      bool   `json:"initialized"`
	Revision         int    `json:"revision"`
	Fingerprint      string `json:"fingerprint,omitempty"`
	MigrationVersion int    `json:"migrationVersion"`
}

type PolicySnapshot struct {
	Meta            PolicyMeta
	Sources         []AccessSource
	Groups          []AccessGroup
	Memberships     []AccessMembership
	Bindings        []AccessBinding
	Overrides       []AccessOverride
	sourcesByID     map[string]AccessSource
	sourcesByPath   map[string]AccessSource
	groupsByID      map[string]AccessGroup
	groupsByUser    map[string][]string
	bindingsBySource      map[string][]AccessBinding
	bindingsByGroup       map[string][]AccessBinding
	bindingsBySourceGroup map[string][]AccessBinding
	overridesByKey        map[string][]AccessOverride
}

// NeedsIndex reports whether Index() has not been compiled on this snapshot.
func (p *PolicySnapshot) NeedsIndex() bool {
	return p == nil || p.sourcesByID == nil
}

func (p *PolicySnapshot) Index() {
	p.sourcesByID = make(map[string]AccessSource, len(p.Sources))
	p.sourcesByPath = make(map[string]AccessSource, len(p.Sources))
	for _, s := range p.Sources {
		p.sourcesByID[s.ID] = s
		p.sourcesByPath[s.CanonicalPath] = s
	}
	p.groupsByID = make(map[string]AccessGroup, len(p.Groups))
	for _, g := range p.Groups {
		p.groupsByID[g.ID] = g
	}
	p.groupsByUser = make(map[string][]string)
	seenGroup := make(map[string]map[string]struct{})
	for _, m := range p.Memberships {
		g, ok := p.groupsByID[m.GroupID]
		if !ok || g.Inactive {
			continue
		}
		if seenGroup[m.UserID] == nil {
			seenGroup[m.UserID] = make(map[string]struct{})
		}
		if _, dup := seenGroup[m.UserID][m.GroupID]; dup {
			continue
		}
		seenGroup[m.UserID][m.GroupID] = struct{}{}
		p.groupsByUser[m.UserID] = append(p.groupsByUser[m.UserID], m.GroupID)
	}
	p.bindingsBySource = make(map[string][]AccessBinding, len(p.Sources))
	p.bindingsByGroup = make(map[string][]AccessBinding)
	p.bindingsBySourceGroup = make(map[string][]AccessBinding)
	for _, b := range p.Bindings {
		p.bindingsBySource[b.SourceID] = append(p.bindingsBySource[b.SourceID], b)
		p.bindingsByGroup[b.GroupID] = append(p.bindingsByGroup[b.GroupID], b)
		sg := b.SourceID + "\x1f" + b.GroupID
		p.bindingsBySourceGroup[sg] = append(p.bindingsBySourceGroup[sg], b)
	}
	p.overridesByKey = make(map[string][]AccessOverride, len(p.Overrides))
	for _, o := range p.Overrides {
		key := overrideLookupKey(o.SourceID, o.Path, o.PrincipalKind)
		p.overridesByKey[key] = append(p.overridesByKey[key], o)
	}
}

func overrideLookupKey(sourceID, path, kind string) string {
	return sourceID + "\x1f" + path + "\x1f" + kind
}

func PolicyUserID(id uint64) string {
	return strconv.FormatUint(id, 10)
}

func (p *PolicySnapshot) GroupIDsForUser(userID string) []string {
	if p == nil {
		return nil
	}
	return p.groupsByUser[userID]
}

func (p *PolicySnapshot) BindingsForUserSource(userID, sourceID string) []AccessBinding {
	if p == nil {
		return nil
	}
	var out []AccessBinding
	for _, gid := range p.groupsByUser[userID] {
		out = append(out, p.bindingsBySourceGroup[sourceID+"\x1f"+gid]...)
	}
	return out
}

func (p *PolicySnapshot) GroupByID(id string) (AccessGroup, bool) {
	if p == nil {
		return AccessGroup{}, false
	}
	g, ok := p.groupsByID[id]
	return g, ok
}

// BindingRoots returns unique binding root templates for the user on sourcePath.
func (p *PolicySnapshot) BindingRoots(userID, sourcePath string) []string {
	if p == nil {
		return nil
	}
	src, ok := p.sourcesByPath[sourcePath]
	if !ok || !src.Active {
		return nil
	}
	seen := make(map[string]struct{})
	var roots []string
	for _, b := range p.BindingsForUserSource(userID, src.ID) {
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

func NormalizeOverridePath(path string) string {
	p := utils.IndexPathFromNormalized(path, true)
	return strings.ToLower(p.RuleKey())
}
