package state

import (
	"strconv"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/go-logger/logger"
)

// effectiveUserThemeRef returns the ref passed to NormalizeThemeRef for resolution.
func effectiveUserThemeRef(u *users.User) string {
	if u == nil {
		return ""
	}
	if strings.TrimSpace(u.CustomThemeID) != "" {
		return u.CustomThemeID
	}
	return u.CustomTheme
}

// EffectiveShareThemeRef returns the Theme Studio id used for share theming in v2.3.0+.
// Legacy shareTheme is stored for v2.2.x rollback only and is not read here.
func EffectiveShareThemeRef(sh *share.Share) string {
	if sh == nil {
		return ""
	}
	return strings.TrimSpace(sh.ShareThemeID)
}

func applyUserThemeSelection(user *users.User, ref string) error {
	legacy, themeID, err := resolveThemeStorage(ref, user, themeResolveProfile)
	if err != nil {
		return err
	}
	user.CustomTheme = legacy
	user.CustomThemeID = themeID
	return nil
}

func applyShareThemeSelection(link *share.Share, ref string, owner *users.User) error {
	_, themeID, err := resolveThemeStorage(ref, owner, themeResolveForShare(owner))
	if err != nil {
		return err
	}
	link.ShareThemeID = themeID
	return nil
}

type themeResolveMode int

const (
	themeResolveProfile themeResolveMode = iota
	themeResolveShareDefaults
	themeResolveForShareOwner
)

func themeResolveForShare(owner *users.User) themeResolveMode {
	if owner == nil {
		return themeResolveShareDefaults
	}
	return themeResolveForShareOwner
}

// resolveThemeStorage validates ref and returns downgrade-safe legacy name (profile only) plus studio id.
func resolveThemeStorage(ref string, target *users.User, mode themeResolveMode) (legacyName, themeID string, err error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", "", nil
	}
	id := NormalizeThemeRef(ref)
	if id == "" {
		return "", "", themes.ErrNotFound
	}
	row, err := sqlDb.GetTheme(id)
	if err != nil {
		if err != themes.ErrNotFound {
			logger.Errorf("theme selection lookup %s: %v", id, err)
		}
		return "", "", themes.ErrNotFound
	}
	switch mode {
	case themeResolveShareDefaults:
		if row.Scope != themes.ScopeSystem {
			return "", "", themes.ErrForbidden
		}
	case themeResolveForShareOwner:
		if err := allowThemeForShareOwner(row, target); err != nil {
			return "", "", err
		}
	case themeResolveProfile:
		if target != nil && EffectiveThemeLimit(target.ID) == 0 {
			if row.Scope != themes.ScopeSystem {
				return "", "", themes.ErrForbidden
			}
		} else if row.Scope == themes.ScopePrivate {
			if target == nil {
				return "", "", themes.ErrForbidden
			}
			if !row.OwnerID.Valid || row.OwnerID.String != strconv.FormatUint(target.ID, 10) {
				if !target.Permissions.Admin {
					return "", "", themes.ErrForbidden
				}
			}
		}
	}
	legacy := legacyConfigNameForThemeID(id, ref)
	return legacy, id, nil
}

func allowThemeForShareOwner(row *sqldb.ThemeRow, owner *users.User) error {
	if row == nil {
		return themes.ErrForbidden
	}
	if row.Scope == themes.ScopeSystem {
		return nil
	}
	if row.Scope != themes.ScopePrivate || owner == nil {
		return themes.ErrForbidden
	}
	if !row.OwnerID.Valid || row.OwnerID.String != strconv.FormatUint(owner.ID, 10) {
		return themes.ErrForbidden
	}
	return nil
}

func legacyConfigNameForThemeID(id, ref string) string {
	switch id {
	case themes.BundledDefaultID:
		return themes.LegacyNameDefault
	case themes.BundledReduceCornersID:
		return themes.LegacyNameAlternative
	}
	if !themes.IsThemeID(ref) {
		return ref
	}
	if name := legacyNameFromNameMap(id); name != "" {
		return name
	}
	if row, err := sqlDb.GetTheme(id); err == nil && row.LegacyConfigName.Valid {
		if n := strings.TrimSpace(row.LegacyConfigName.String); n != "" {
			return n
		}
	}
	return ""
}

func legacyNameFromNameMap(id string) string {
	themeSettingsState.mu.RLock()
	defer themeSettingsState.mu.RUnlock()
	m := themeSettingsState.nameMap
	var best string
	for name, mapped := range m {
		if mapped != id {
			continue
		}
		if name == themes.NameKey(name) {
			continue
		}
		if best == "" || len(name) < len(best) {
			best = name
		}
	}
	return best
}