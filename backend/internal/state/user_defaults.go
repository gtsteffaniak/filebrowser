package state

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/toolaccess"
	"github.com/gtsteffaniak/filebrowser/backend/internal/usersidebar"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

const (
	userDefaultsDefaultSettingKey  = "userDefaults.default"
	userDefaultsEnforcedDefaultKey = "userDefaults.enforced.default"

	userDefaultsLoginKeyPrefix      = "userDefaults.login."
	userDefaultsEnforcedLoginPrefix = "userDefaults.enforced.login."
)

var (
	userDefaultsMu              sync.RWMutex
	userDefaultsDefault         settings.UserDefaults
	userDefaultsEnforcedDefault settings.UserDefaultsEnforcement
)

// InitUserDefaultsSettings loads persisted user defaults from SQLite and seeds from config when missing.
func InitUserDefaultsSettings() error {
	seed := settings.Config.UserDefaults
	_, existingDefaultsErr := sqlDb.GetSetting(userDefaultsDefaultSettingKey)

	if existingDefaultsErr != nil {
		if err := sqlDb.SaveSetting(userDefaultsDefaultSettingKey, seed); err != nil {
			return fmt.Errorf("seed user defaults: %w", err)
		}
	}

	if _, err := sqlDb.GetSetting(userDefaultsEnforcedDefaultKey); err != nil {
		// Config-specified paths lock admin UI edits only; enforcement is opt-in via Settings.
		if saveErr := sqlDb.SaveSetting(userDefaultsEnforcedDefaultKey, settings.UserDefaultsEnforcement{}); saveErr != nil {
			return fmt.Errorf("seed enforced user defaults: %w", saveErr)
		}
	}

	if err := migrateLoginScopedUserDefaultsToUniversal(); err != nil {
		return fmt.Errorf("migrate scoped user defaults: %w", err)
	}

	defaults, err := loadUserDefaultsSetting(userDefaultsDefaultSettingKey)
	if err != nil {
		return fmt.Errorf("load user defaults: %w", err)
	}

	if settings.Env.ConfigUserDefaultsSpecified {
		overlaid, overlayErr := settings.ApplyConfigSpecifiedPathsToUserDefaults(defaults, settings.Config.UserDefaults)
		if overlayErr != nil {
			return fmt.Errorf("overlay config user defaults: %w", overlayErr)
		}
		if !reflect.DeepEqual(defaults, overlaid) {
			if saveErr := sqlDb.SaveSetting(userDefaultsDefaultSettingKey, overlaid); saveErr != nil {
				return fmt.Errorf("save config-synced user defaults: %w", saveErr)
			}
			defaults = overlaid
		}
	}

	enforcedDefault, err := loadUserDefaultsEnforcedSetting(userDefaultsEnforcedDefaultKey)
	if err != nil {
		return fmt.Errorf("load enforced user defaults: %w", err)
	}

	defaults = settings.SanitizeUserDefaultsThemeV23(defaults)
	enforcedDefault = settings.SanitizeUserDefaultsEnforcementV23(enforcedDefault)

	userDefaultsMu.Lock()
	userDefaultsDefault = defaults
	userDefaultsEnforcedDefault = enforcedDefault
	settings.Config.UserDefaults = defaults
	userDefaultsMu.Unlock()

	return nil
}

func migrateLoginScopedUserDefaultsToUniversal() error {
	all, err := sqlDb.GetAllSettings()
	if err != nil {
		return err
	}

	if err := mergeAndDeleteLoginScopedSettings(
		all,
		userDefaultsLoginKeyPrefix,
		userDefaultsDefaultSettingKey,
		func(base settings.UserDefaults, patch []byte) (settings.UserDefaults, error) {
			return settings.MergeUserDefaultsPatchJSON(base, patch)
		},
	); err != nil {
		return err
	}

	return mergeAndDeleteLoginScopedEnforced(all)
}

func mergeAndDeleteLoginScopedEnforced(all map[string][]byte) error {
	base, err := loadUserDefaultsEnforcedSetting(userDefaultsEnforcedDefaultKey)
	if err != nil {
		return err
	}
	merged := base
	var deleted int
	for key, raw := range all {
		if !strings.HasPrefix(key, userDefaultsEnforcedLoginPrefix) {
			continue
		}
		scope := strings.TrimPrefix(key, userDefaultsEnforcedLoginPrefix)
		if scope == "" {
			continue
		}
		next, mergeErr := settings.MergeEnforcedPatchJSON(merged, raw)
		if mergeErr != nil {
			return fmt.Errorf("merge enforced login scope %s: %w", scope, mergeErr)
		}
		merged = next
		if err := sqlDb.DeleteSetting(key); err != nil {
			return fmt.Errorf("delete legacy enforced scope %s: %w", key, err)
		}
		deleted++
	}
	if deleted == 0 {
		return nil
	}
	if err := sqlDb.SaveSetting(userDefaultsEnforcedDefaultKey, merged); err != nil {
		return fmt.Errorf("save merged enforced user defaults: %w", err)
	}
	logger.Infof("migrated %d login-scoped enforced user default(s) into universal config", deleted)
	return nil
}

func mergeAndDeleteLoginScopedSettings[T any](
	all map[string][]byte,
	prefix string,
	targetKey string,
	merge func(base T, patch []byte) (T, error),
) error {
	rawBase, err := sqlDb.GetSetting(targetKey)
	if err != nil {
		return err
	}
	var merged T
	if err := json.Unmarshal(rawBase, &merged); err != nil {
		return fmt.Errorf("parse %s: %w", targetKey, err)
	}
	var deleted int
	for key, raw := range all {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		scope := strings.TrimPrefix(key, prefix)
		if scope == "" {
			continue
		}
		next, mergeErr := merge(merged, raw)
		if mergeErr != nil {
			return fmt.Errorf("merge login scope %s: %w", scope, mergeErr)
		}
		merged = next
		if err := sqlDb.DeleteSetting(key); err != nil {
			return fmt.Errorf("delete legacy scope %s: %w", key, err)
		}
		deleted++
	}
	if deleted == 0 {
		return nil
	}
	if err := sqlDb.SaveSetting(targetKey, merged); err != nil {
		return fmt.Errorf("save merged user defaults: %w", err)
	}
	logger.Infof("migrated %d login-scoped user default(s) into universal config", deleted)
	return nil
}

func loadUserDefaultsSetting(key string) (settings.UserDefaults, error) {
	raw, err := sqlDb.GetSetting(key)
	if err != nil {
		return settings.UserDefaults{}, err
	}
	var ud settings.UserDefaults
	if err := json.Unmarshal(raw, &ud); err != nil {
		return settings.UserDefaults{}, fmt.Errorf("parse %s: %w", key, err)
	}
	return ud, nil
}

func loadUserDefaultsEnforcedSetting(key string) (settings.UserDefaultsEnforcement, error) {
	raw, err := sqlDb.GetSetting(key)
	if err != nil {
		return settings.UserDefaultsEnforcement{}, err
	}
	var enforced settings.UserDefaultsEnforcement
	if err := json.Unmarshal(raw, &enforced); err != nil {
		return settings.UserDefaultsEnforcement{}, fmt.Errorf("parse %s: %w", key, err)
	}
	return enforced, nil
}

// GetDefaultUserDefaults returns the universal user defaults template.
func GetDefaultUserDefaults() settings.UserDefaults {
	return EffectiveUserDefaults()
}

// GetUserDefaults returns the universal user defaults template.
func GetUserDefaults() settings.UserDefaults {
	return EffectiveUserDefaults()
}

// GetEnforcedUserDefaults returns universal enforcement flags.
func GetEnforcedUserDefaults() settings.UserDefaultsEnforcement {
	return EffectiveEnforced()
}

// PatchUserDefaults merges patch JSON into the universal defaults and persists.
func PatchUserDefaults(patchJSON []byte) error {
	if err := settings.ValidateUserDefaultsPatchNotConfigLocked(patchJSON); err != nil {
		return err
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	userDefaultsMu.Lock()
	defer userDefaultsMu.Unlock()
	merged, mergeErr := settings.MergeUserDefaultsPatchJSON(userDefaultsDefault, patchJSON)
	if mergeErr != nil {
		return mergeErr
	}
	merged = settings.SanitizeUserDefaultsThemeV23(merged)
	if patchTouchesCustomThemeID(patchJSON) {
		if strings.TrimSpace(merged.UI.CustomThemeID) != "" {
			normalized, themeErr := validateThemeSelectionLocked(nil, merged.UI.CustomThemeID, true)
			if themeErr != nil {
				return themeErr
			}
			merged.UI.CustomThemeID = normalized
		}
	}
	if saveErr := sqlDb.SaveSetting(userDefaultsDefaultSettingKey, merged); saveErr != nil {
		return fmt.Errorf("save user defaults: %w", saveErr)
	}
	userDefaultsDefault = merged
	settings.Config.UserDefaults = merged
	return nil
}

// PatchUserDefaultsEnforced merges enforcement patch JSON into the universal config.
func PatchUserDefaultsEnforced(patchJSON []byte) error {
	userDefaultsMu.Lock()
	merged, mergeErr := settings.MergeEnforcedPatchJSON(userDefaultsEnforcedDefault, patchJSON)
	if mergeErr != nil {
		userDefaultsMu.Unlock()
		return mergeErr
	}
	merged = settings.SanitizeUserDefaultsEnforcementV23(merged)
	if saveErr := sqlDb.SaveSetting(userDefaultsEnforcedDefaultKey, merged); saveErr != nil {
		userDefaultsMu.Unlock()
		return fmt.Errorf("save enforced user defaults: %w", saveErr)
	}
	userDefaultsEnforcedDefault = merged
	userDefaultsMu.Unlock()

	return ResyncEnforcedDefaultsForAllUsers()
}

// EffectiveEnforced returns universal enforcement flags.
func EffectiveEnforced() settings.UserDefaultsEnforcement {
	userDefaultsMu.RLock()
	defer userDefaultsMu.RUnlock()
	return userDefaultsEnforcedDefault
}

// EffectiveUserDefaults returns the universal defaults template for all users.
func EffectiveUserDefaults() settings.UserDefaults {
	userDefaultsMu.RLock()
	defer userDefaultsMu.RUnlock()
	return userDefaultsDefault
}

// SetEffectiveUserDefaultsForTest replaces in-memory universal defaults (tests only).
func SetEffectiveUserDefaultsForTest(t interface {
	Helper()
	Cleanup(func())
}, d settings.UserDefaults) {
	t.Helper()
	userDefaultsMu.Lock()
	previous := userDefaultsDefault
	userDefaultsDefault = d
	userDefaultsMu.Unlock()
	t.Cleanup(func() {
		userDefaultsMu.Lock()
		userDefaultsDefault = previous
		userDefaultsMu.Unlock()
	})
}

// ApplyUserDefaults applies persisted defaults to a user, including sidebar link and tool access defaults.
func ApplyUserDefaults(u *users.User) {
	applyUserSettingsDefaults(u)
	applySidebarLinkDefaults(u)
	applyToolAccessDefaults(u)
}

// PrefillUserProfileDefaults seeds u with the effective profile defaults so a JSON decode
// overlays only the keys the request sent (encoding/json leaves absent keys untouched).
// Permissions are left zero so omitted permissions stay distinguishable; CreateUser merges them.
func PrefillUserProfileDefaults(u *users.User) {
	settings.ApplyFullProfileFromDefaults(u, EffectiveUserDefaults())
	// json.Unmarshal reuses an existing slice's backing array, so clone it or a request
	// would overwrite the shared in-memory defaults.
	u.NewFileTemplate = slices.Clone(u.NewFileTemplate)
	u.Permissions = users.Permissions{}
}

func applyUserSettingsDefaults(u *users.User) {
	settings.ApplyUserDefaultsFrom(u, EffectiveUserDefaults())
}

func applySidebarLinkDefaults(u *users.User) {
	if u == nil || u.Username == "anonymous" {
		return
	}
	doc := EffectiveSidebarLinkDefaults()
	changed := false
	if links, c := usersidebar.MergeDefaultLinks(u.SidebarLinks, u.BackendScopes, doc); c {
		u.SidebarLinks = links
		changed = true
	}
	if links, c := usersidebar.MergeEnforcedLinks(u.SidebarLinks, u.BackendScopes, doc, u.Permissions.Admin); c {
		u.SidebarLinks = links
		changed = true
	}
	if changed {
		if normalized, c := usersidebar.NormalizeSidebarLinks(u.SidebarLinks); c {
			u.SidebarLinks = normalized
		}
	}
}

func applyToolAccessDefaults(u *users.User) {
	if u == nil || u.Username == "anonymous" {
		return
	}
	doc := EffectiveToolAccessDefaults()
	toolaccess.MergeDefaultToolAccess(u, doc)
	toolaccess.MergeEnforcedToolAccess(u, doc)
}

func patchTouchesCustomThemeID(patchJSON []byte) bool {
	if len(patchJSON) == 0 {
		return false
	}
	paths, err := settings.CollectJSONPatchLeafPaths(patchJSON)
	if err != nil {
		return false
	}
	for _, p := range paths {
		if p == "ui.customThemeId" {
			return true
		}
	}
	return false
}
