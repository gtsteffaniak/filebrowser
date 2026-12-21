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

// TrashScopes returns the scopes of a source that are known to hold trashed items. They are
// tracked separately from users, whose trash outlives them on disk.
func TrashScopes(sourcePath string) ([]string, error) {
	trashScopesMu.Lock()
	defer trashScopesMu.Unlock()
	scopes, err := loadTrashScopes()
	return scopes[sourcePath], err
}

// SetTrashScope records whether a scope of a source holds trashed items.
func SetTrashScope(sourcePath, scope string, holdsItems bool) error {
	trashScopesMu.Lock()
	defer trashScopesMu.Unlock()
	scopes, err := loadTrashScopes()
	if err != nil {
		return err
	}
	known := scopes[sourcePath]
	i := slices.Index(known, scope)
	if holdsItems == (i >= 0) {
		return nil
	}
	if holdsItems {
		scopes[sourcePath] = append(known, scope)
	} else {
		scopes[sourcePath] = slices.Delete(known, i, i+1)
	}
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
