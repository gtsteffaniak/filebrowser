package state

import (
	"strconv"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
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

// EffectiveShareThemeRef returns the theme ref used for resolution on a share.
func EffectiveShareThemeRef(sh *share.Share) string {
	if sh == nil {
		return ""
	}
	if strings.TrimSpace(sh.ShareThemeID) != "" {
		return sh.ShareThemeID
	}
	return sh.ShareTheme
}

func applyUserThemeSelection(user *users.User, ref string) error {
	legacy, themeID, err := resolveThemeStorage(ref, user, false)
	if err != nil {
		return err
	}
	user.CustomTheme = legacy
	user.CustomThemeID = themeID
	return nil
}

func applyShareThemeSelection(link *share.Share, ref string) error {
	legacy, themeID, err := resolveThemeStorage(ref, nil, true)
	if err != nil {
		return err
	}
	link.ShareTheme = legacy
	link.ShareThemeID = themeID
	return nil
}

// resolveThemeStorage validates ref and returns downgrade-safe legacy name plus studio id.
func resolveThemeStorage(ref string, target *users.User, shareContext bool) (legacyName, themeID string, err error) {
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
	if shareContext || (target != nil && EffectiveThemeLimit(target.ID) == 0) {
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
	legacy := legacyConfigNameForThemeID(id, ref)
	return legacy, id, nil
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