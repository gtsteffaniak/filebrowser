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

// EffectiveUserThemeRef returns the Theme Studio id for the user's profile theme (v2.3.0+).
func EffectiveUserThemeRef(u *users.User) string {
	if u == nil {
		return ""
	}
	return strings.TrimSpace(u.CustomThemeID)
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
	themeID, err := resolveThemeID(ref, user, themeResolveProfile)
	if err != nil {
		return err
	}
	user.CustomThemeID = themeID
	return nil
}

func applyShareThemeSelection(link *share.Share, ref string, owner *users.User) error {
	themeID, err := resolveThemeID(ref, owner, themeResolveForShare(owner))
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

func resolveThemeID(ref string, target *users.User, mode themeResolveMode) (themeID string, err error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	id := NormalizeThemeRef(ref)
	if id == "" {
		return "", themes.ErrNotFound
	}
	row, err := sqlDb.GetTheme(id)
	if err != nil {
		if err != themes.ErrNotFound {
			logger.Errorf("theme selection lookup %s: %v", id, err)
		}
		return "", themes.ErrNotFound
	}
	switch mode {
	case themeResolveShareDefaults:
		if row.Scope != themes.ScopeSystem {
			return "", themes.ErrForbidden
		}
	case themeResolveForShareOwner:
		if err := allowThemeForShareOwner(row, target); err != nil {
			return "", err
		}
	case themeResolveProfile:
		if target != nil && EffectiveThemeLimit(target.ID) == 0 {
			if row.Scope != themes.ScopeSystem {
				return "", themes.ErrForbidden
			}
		} else if row.Scope == themes.ScopePrivate {
			if target == nil {
				return "", themes.ErrForbidden
			}
			if !row.OwnerID.Valid || row.OwnerID.String != strconv.FormatUint(target.ID, 10) {
				if !target.Permissions.Admin {
					return "", themes.ErrForbidden
				}
			}
		}
	}
	return id, nil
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