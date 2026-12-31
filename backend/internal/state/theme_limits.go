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

type themeLimitCache struct {
	mu      sync.RWMutex
	defaultLimit int
	defaultSet   bool
	byUser       map[uint64]int
}

var themeLimitState themeLimitCache

func invalidateThemeLimitCache() {
	themeLimitState.mu.Lock()
	defer themeLimitState.mu.Unlock()
	themeLimitState.defaultSet = false
	themeLimitState.byUser = nil
}

func invalidateThemeLimitForUser(userID uint64) {
	if userID == 0 {
		invalidateThemeLimitCache()
		return
	}
	themeLimitState.mu.Lock()
	defer themeLimitState.mu.Unlock()
	if themeLimitState.byUser != nil {
		delete(themeLimitState.byUser, userID)
	}
}

func cachedDefaultThemeLimit() (int, bool) {
	themeLimitState.mu.RLock()
	defer themeLimitState.mu.RUnlock()
	if !themeLimitState.defaultSet {
		return 0, false
	}
	return themeLimitState.defaultLimit, true
}

func cachedUserThemeLimit(userID uint64) (limit int, ok bool) {
	themeLimitState.mu.RLock()
	defer themeLimitState.mu.RUnlock()
	if themeLimitState.byUser == nil {
		return 0, false
	}
	limit, ok = themeLimitState.byUser[userID]
	return limit, ok
}

func storeThemeLimits(defaultLimit int, userID uint64, effective int) {
	themeLimitState.mu.Lock()
	defer themeLimitState.mu.Unlock()
	themeLimitState.defaultLimit = defaultLimit
	themeLimitState.defaultSet = true
	if themeLimitState.byUser == nil {
		themeLimitState.byUser = make(map[uint64]int)
	}
	if userID != 0 {
		themeLimitState.byUser[userID] = effective
	}
}

func loadDefaultThemeLimitFromDB() int {
	raw, err := sqlDb.GetSetting(themes.SettingPrivateLimitDefault)
	if err != nil {
		if err != sql.ErrNoRows {
			logger.Errorf("theme limit default setting: %v", err)
		}
		return themes.DefaultPrivateLimit
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		logger.Errorf("theme limit default setting JSON: %v", err)
		return themes.DefaultPrivateLimit
	}
	return v
}

// SetThemeLimit persists a per-user private-theme quota override and invalidates the in-memory cache.
func SetThemeLimit(userID uint64, max sql.NullInt64) error {
	if sqlDb == nil {
		return fmt.Errorf("sqlDb not initialized")
	}
	userKey := strconv.FormatUint(userID, 10)
	if err := sqlDb.SetThemeLimit(userKey, max); err != nil {
		return err
	}
	invalidateThemeLimitForUser(userID)
	return nil
}