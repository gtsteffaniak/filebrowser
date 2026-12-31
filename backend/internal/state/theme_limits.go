package state

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"

	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/go-logger/logger"
)

// themeSettings holds resident theme configuration loaded after seeding.
// Per-user limits are sparse explicit rows only (including zero). Missing keys
// fall back to defaultPrivateLimit. Do not cache a fallback after a failed read.
type themeSettings struct {
	mu                  sync.RWMutex
	loaded              bool
	defaultPrivateLimit int
	aggregateBudget     int64
	nameMap             map[string]string
	userLimits          map[uint64]int
}

var themeSettingsState themeSettings

func clearThemeSettings() {
	themeSettingsState.mu.Lock()
	defer themeSettingsState.mu.Unlock()
	themeSettingsState.loaded = false
	themeSettingsState.defaultPrivateLimit = 0
	themeSettingsState.aggregateBudget = 0
	themeSettingsState.nameMap = nil
	themeSettingsState.userLimits = nil
}

func publishThemeSettings(defaultLimit int, budget int64, nameMap map[string]string, userLimits map[uint64]int) {
	if nameMap == nil {
		nameMap = map[string]string{}
	}
	if userLimits == nil {
		userLimits = map[uint64]int{}
	}
	themeSettingsState.mu.Lock()
	defer themeSettingsState.mu.Unlock()
	themeSettingsState.loaded = true
	themeSettingsState.defaultPrivateLimit = defaultLimit
	themeSettingsState.aggregateBudget = budget
	themeSettingsState.nameMap = nameMap
	themeSettingsState.userLimits = userLimits
}

func publishNameMap(nameMap map[string]string) {
	copied := copyStringMap(nameMap)
	themeSettingsState.mu.Lock()
	defer themeSettingsState.mu.Unlock()
	themeSettingsState.nameMap = copied
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copyNameMap() map[string]string {
	themeSettingsState.mu.RLock()
	defer themeSettingsState.mu.RUnlock()
	return copyStringMap(themeSettingsState.nameMap)
}

func residentAggregateBudget() int64 {
	themeSettingsState.mu.RLock()
	defer themeSettingsState.mu.RUnlock()
	if themeSettingsState.loaded {
		return themeSettingsState.aggregateBudget
	}
	return int64(themes.DefaultAggregateBudget)
}

func normalizeThemeLimit(v int64) int {
	if v < 0 {
		return 0
	}
	maxInt := int64(^uint(0) >> 1)
	if v > maxInt {
		return int(maxInt)
	}
	return int(v)
}

// EffectiveThemeLimit is a synchronized memory lookup. User ID zero returns the
// default. An explicit stored zero disables private themes. Missing keys use the
// current default. Negative stored values are treated as disabled.
func EffectiveThemeLimit(userID uint64) int {
	themeSettingsState.mu.RLock()
	defer themeSettingsState.mu.RUnlock()
	if !themeSettingsState.loaded {
		logger.Errorf("theme limit read before settings snapshot was published")
		return themes.DefaultPrivateLimit
	}
	if userID != 0 {
		if limit, ok := themeSettingsState.userLimits[userID]; ok {
			return limit
		}
	}
	return themeSettingsState.defaultPrivateLimit
}

func setResidentUserThemeLimit(userID uint64, max sql.NullInt64) {
	if userID == 0 {
		return
	}
	themeSettingsState.mu.Lock()
	defer themeSettingsState.mu.Unlock()
	if themeSettingsState.userLimits == nil {
		themeSettingsState.userLimits = map[uint64]int{}
	}
	if !max.Valid {
		delete(themeSettingsState.userLimits, userID)
		return
	}
	themeSettingsState.userLimits[userID] = normalizeThemeLimit(max.Int64)
}

func setResidentDefaultPrivateLimit(v int) {
	themeSettingsState.mu.Lock()
	defer themeSettingsState.mu.Unlock()
	themeSettingsState.defaultPrivateLimit = v
}

func removeResidentUserThemeLimit(userID uint64) {
	if userID == 0 {
		return
	}
	themeSettingsState.mu.Lock()
	defer themeSettingsState.mu.Unlock()
	delete(themeSettingsState.userLimits, userID)
}

func loadUserThemeLimitOverrides() (map[uint64]int, error) {
	rows, err := sqlDb.ListThemeLimits()
	if err != nil {
		return nil, err
	}
	out := make(map[uint64]int, len(rows))
	for userKey, max := range rows {
		uid, err := strconv.ParseUint(userKey, 10, 64)
		if err != nil || uid == 0 {
			continue
		}
		out[uid] = normalizeThemeLimit(max)
	}
	return out, nil
}

func defaultNameMap() map[string]string {
	return map[string]string{
		themes.LegacyNameDefault:     themes.BundledDefaultID,
		themes.LegacyNameAlternative: themes.BundledReduceCornersID,
	}
}

func unmarshalIntSetting(raw []byte, key string) (int, error) {
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("malformed %s: %w", key, err)
	}
	return v, nil
}

func unmarshalInt64Setting(raw []byte, key string) (int64, error) {
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("malformed %s: %w", key, err)
	}
	return v, nil
}

func unmarshalNameMapSetting(raw []byte) (map[string]string, error) {
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("malformed %s: %w", themes.SettingNameMap, err)
	}
	if m == nil {
		m = map[string]string{}
	}
	return m, nil
}

// SetThemeLimit persists a per-user private-theme quota override, then updates memory.
// Null removes the override. Serialized with quota-sensitive theme creation.
func SetThemeLimit(userID uint64, max sql.NullInt64) error {
	if sqlDb == nil {
		return fmt.Errorf("sqlDb not initialized")
	}
	if userID == 0 {
		return fmt.Errorf("theme limit user id required")
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	if err := sqlDb.SetThemeLimit(strconv.FormatUint(userID, 10), max); err != nil {
		return err
	}
	setResidentUserThemeLimit(userID, max)
	return nil
}

func setDefaultPrivateThemeLimit(v int) error {
	if sqlDb == nil {
		return fmt.Errorf("sqlDb not initialized")
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	if err := sqlDb.SaveSetting(themes.SettingPrivateLimitDefault, v); err != nil {
		return err
	}
	setResidentDefaultPrivateLimit(v)
	return nil
}

func clearThemeLimitForDeletedUser(userID uint64) {
	if sqlDb == nil || userID == 0 {
		return
	}
	if err := sqlDb.SetThemeLimit(strconv.FormatUint(userID, 10), sql.NullInt64{}); err != nil {
		logger.Warningf("clear theme limit for deleted user %d: %v", userID, err)
	}
	removeResidentUserThemeLimit(userID)
}
