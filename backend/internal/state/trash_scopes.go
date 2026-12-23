package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb"
)

const trashScopesKey = "trash.scopes"

var trashScopesMu sync.Mutex

// TrashScopes returns the scopes of a source that have held trashed items. They are
// tracked separately from users, whose trash outlives them on disk.
func TrashScopes(sourcePath string) ([]string, error) {
	trashScopesMu.Lock()
	defer trashScopesMu.Unlock()
	scopes, err := loadTrashScopes()
	return scopes[sourcePath], err
}

// AddTrashScope records that a scope of a source holds trashed items. Scopes are never
// removed: an item could be trashed while its scope is found to be empty.
func AddTrashScope(sourcePath, scope string) error {
	trashScopesMu.Lock()
	defer trashScopesMu.Unlock()
	scopes, err := loadTrashScopes()
	if err != nil || slices.Contains(scopes[sourcePath], scope) {
		return err
	}
	scopes[sourcePath] = append(scopes[sourcePath], scope)
	return sqlDb.SaveSetting(trashScopesKey, scopes)
}

func loadTrashScopes() (map[string][]string, error) {
	scopes := map[string][]string{}
	raw, err := sqlDb.GetSetting(trashScopesKey)
	if errors.Is(err, sqldb.ErrSettingNotFound) {
		return scopes, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &scopes); err != nil {
		return nil, fmt.Errorf("parse %s: %w", trashScopesKey, err)
	}
	return scopes, nil
}
