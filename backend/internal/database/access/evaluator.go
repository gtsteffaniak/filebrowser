package access

import (
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
)

// Decision is one path-level authorization result.
type Decision struct {
	OK       bool
	Browse   bool
	Actions  FileActions
	Root     string
	SourceID string
	Reason   string
}

type VisibilityFunc func(sourcePath string, indexPath utils.IndexPath, username string) bool

// Decide evaluates group binding, root, visibility, and per-action overrides.
// vis is existing path visibility (computePermitted). Errors and missing policy deny.
func (p *PolicySnapshot) Decide(userID, username, sourcePath string, indexPath utils.IndexPath, vis VisibilityFunc) Decision {
	if p == nil {
		return Decision{Reason: "no policy"}
	}
	src, ok := p.sourcesByPath[sourcePath]
	if !ok || !src.Active {
		return Decision{Reason: "unknown or inactive source"}
	}
	groupIDs := p.groupsByUser[userID]
	if len(groupIDs) == 0 {
		return Decision{Reason: "no group membership"}
	}
	inGroup := make(map[string]struct{}, len(groupIDs))
	for _, id := range groupIDs {
		inGroup[id] = struct{}{}
	}

	type scored struct {
		b     AccessBinding
		depth int
		root  utils.IndexPath
	}
	var matches []scored
	for _, b := range p.BindingsForUserSource(userID, src.ID) {
		root := utils.IndexPathFromNormalized(b.RootTemplate, true)
		if !pathUnderRoot(indexPath, root) {
			continue
		}
		matches = append(matches, scored{b: b, depth: len(root.Parts), root: root})
	}
	if len(matches) == 0 {
		return Decision{Reason: "no matching group binding"}
	}
	maxDepth := 0
	for _, m := range matches {
		if m.depth > maxDepth {
			maxDepth = m.depth
		}
	}
	var baseline FileActions
	var chosenRoot utils.IndexPath
	for _, m := range matches {
		if m.depth != maxDepth {
			continue
		}
		baseline = UnionActions(baseline, m.b.Actions)
		chosenRoot = m.root
	}

	if vis != nil && !vis(sourcePath, indexPath, username) {
		return Decision{SourceID: src.ID, Root: chosenRoot.String(), Reason: "path not visible"}
	}

	actions := baseline
	pathKey := strings.ToLower(indexPath.AsDirectory().RuleKey())
	current := indexPath.AsDirectory()
	for {
		key := strings.ToLower(current.RuleKey())
		userAllow, userDeny, userHit := p.overrideAt(src.ID, key, PrincipalUser, userID)
		groupAllow, groupDeny, groupHit := p.overrideAtGroups(src.ID, key, inGroup)
		if userHit || groupHit {
			merged := ActionOverride{
				Read:     mergeChoice(userAllow.Read, userDeny.Read, groupAllow.Read, groupDeny.Read),
				Download: mergeChoice(userAllow.Download, userDeny.Download, groupAllow.Download, groupDeny.Download),
				Create:   mergeChoice(userAllow.Create, userDeny.Create, groupAllow.Create, groupDeny.Create),
				Modify:   mergeChoice(userAllow.Modify, userDeny.Modify, groupAllow.Modify, groupDeny.Modify),
				Delete:   mergeChoice(userAllow.Delete, userDeny.Delete, groupAllow.Delete, groupDeny.Delete),
			}
			actions = merged.apply(actions)
			break
		}
		if current.IsRoot() || !pathUnderRoot(current, chosenRoot) {
			break
		}
		parent := current.Parent()
		if parent.String() == current.String() {
			break
		}
		current = parent
		_ = pathKey
	}

	return Decision{
		OK:       true,
		Browse:   true,
		Actions:  actions,
		Root:     chosenRoot.String(),
		SourceID: src.ID,
	}
}

func (p *PolicySnapshot) overrideAt(sourceID, path, kind, id string) (allow, deny ActionOverride, hit bool) {
	for _, o := range p.overridesByKey[overrideLookupKey(sourceID, path, kind)] {
		if o.PrincipalID != id {
			continue
		}
		hit = true
		allow, deny = splitOverride(o.Actions)
		return
	}
	return
}

func (p *PolicySnapshot) overrideAtGroups(sourceID, path string, inGroup map[string]struct{}) (allow, deny ActionOverride, hit bool) {
	for _, o := range p.overridesByKey[overrideLookupKey(sourceID, path, PrincipalGroup)] {
		if _, ok := inGroup[o.PrincipalID]; !ok {
			continue
		}
		hit = true
		a, d := splitOverride(o.Actions)
		allow = mergeOverrideBits(allow, a)
		deny = mergeOverrideBits(deny, d)
	}
	return
}

func splitOverride(o ActionOverride) (allow, deny ActionOverride) {
	return ActionOverride{
			Read:     only(o.Read, ChoiceAllow),
			Download: only(o.Download, ChoiceAllow),
			Create:   only(o.Create, ChoiceAllow),
			Modify:   only(o.Modify, ChoiceAllow),
			Delete:   only(o.Delete, ChoiceAllow),
		}, ActionOverride{
			Read:     only(o.Read, ChoiceDeny),
			Download: only(o.Download, ChoiceDeny),
			Create:   only(o.Create, ChoiceDeny),
			Modify:   only(o.Modify, ChoiceDeny),
			Delete:   only(o.Delete, ChoiceDeny),
		}
}

func only(got, want string) string {
	if strings.EqualFold(got, want) {
		return want
	}
	return ""
}

func mergeOverrideBits(dst, src ActionOverride) ActionOverride {
	return ActionOverride{
		Read:     firstNonEmpty(dst.Read, src.Read),
		Download: firstNonEmpty(dst.Download, src.Download),
		Create:   firstNonEmpty(dst.Create, src.Create),
		Modify:   firstNonEmpty(dst.Modify, src.Modify),
		Delete:   firstNonEmpty(dst.Delete, src.Delete),
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// mergeChoice: deny wins ties across user and group.
func mergeChoice(userAllow, userDeny, groupAllow, groupDeny string) string {
	if userDeny == ChoiceDeny || groupDeny == ChoiceDeny {
		return ChoiceDeny
	}
	if userAllow == ChoiceAllow || groupAllow == ChoiceAllow {
		return ChoiceAllow
	}
	return ChoiceInherit
}

func pathUnderRoot(p, root utils.IndexPath) bool {
	if len(p.Parts) < len(root.Parts) {
		return false
	}
	for i, part := range root.Parts {
		if !strings.EqualFold(p.Parts[i], part) {
			return false
		}
	}
	return true
}

// RestrictScope returns the path prefix used as the user's source scope.
// Group bindings grant the source; jsonScope (frozen home/path) may only
// tighten that grant, never expand past a binding root. A restriction that
// is not under any root is denied (empty string).
func RestrictScope(jsonScope string, roots []string) string {
	return ResolveEffectiveScope(roots, jsonScope, "", false)
}

// ResolveEffectiveScope combines binding roots, an optional frozen JSON
// restriction, and an optional createUserDir home. Restrictions that are
// not under a grant, or that conflict with each other, deny (empty string).
func ResolveEffectiveScope(roots []string, frozen, home string, applyHome bool) string {
	if len(roots) == 0 {
		return ""
	}
	widest := roots[0]
	for _, r := range roots[1:] {
		if len(utils.IndexPathFromNormalized(r, true).Parts) < len(utils.IndexPathFromNormalized(widest, true).Parts) {
			widest = r
		}
	}
	restriction := strings.TrimSpace(frozen)
	if restriction == "/" {
		restriction = ""
	}
	if applyHome {
		h := strings.TrimSpace(home)
		if h != "" {
			if restriction == "" {
				restriction = h
			} else {
				narrower, ok := narrowerScope(restriction, h)
				if !ok {
					return ""
				}
				restriction = narrower
			}
		}
	}
	if restriction == "" {
		return widest
	}
	rp := utils.IndexPathFromNormalized(restriction, true)
	for _, r := range roots {
		root := utils.IndexPathFromNormalized(r, true)
		if pathUnderRoot(rp, root) {
			return restriction
		}
	}
	return ""
}

func narrowerScope(a, b string) (string, bool) {
	pa := utils.IndexPathFromNormalized(a, true)
	pb := utils.IndexPathFromNormalized(b, true)
	if pathUnderRoot(pa, pb) {
		return a, true
	}
	if pathUnderRoot(pb, pa) {
		return b, true
	}
	return "", false
}

// BoundSources returns active source canonical paths the user can enter.
func (p *PolicySnapshot) BoundSources(userID string) []string {
	if p == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, gid := range p.groupsByUser[userID] {
		for _, b := range p.bindingsByGroup[gid] {
			src, ok := p.sourcesByID[b.SourceID]
			if !ok || !src.Active {
				continue
			}
			if _, ok := seen[src.CanonicalPath]; ok {
				continue
			}
			seen[src.CanonicalPath] = struct{}{}
			out = append(out, src.CanonicalPath)
		}
	}
	return out
}
