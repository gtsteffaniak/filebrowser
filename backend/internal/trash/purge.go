package trash

import (
	"context"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

const purgeInterval = time.Hour

// StartPurger deletes trashed items past their source's retention period until ctx is
// done. It does nothing when no source has a retention period.
func StartPurger(ctx context.Context) {
	enabled := false
	for _, source := range settings.Config.Server.SourceMap {
		enabled = enabled || purgeable(source)
	}
	if !enabled {
		return
	}
	go func() {
		// The first pass waits for the sources to finish initializing.
		timer := time.NewTimer(time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-timer.C:
				PurgeExpired(now)
				timer.Reset(purgeInterval)
			}
		}
	}()
}

// PurgeExpired deletes trashed items past their source's retention period.
func PurgeExpired(now time.Time) {
	users, err := state.GetAllUsers()
	if err != nil {
		logger.Errorf("trash cleanup could not load users: %v", err)
		return
	}
	for _, source := range settings.Config.Server.SourceMap {
		if !purgeable(source) || indexing.GetIndex(source.Name) == nil {
			continue
		}
		scopes := map[string]bool{"/": true}
		// A trash stays behind when its last user is deleted or moved to another scope.
		known, err := state.TrashScopes(source.Path)
		if err != nil {
			logger.Errorf("trash cleanup could not load the known scopes of source %s: %v", source.Name, err)
		}
		for _, scope := range known {
			scopes[scope] = true
		}
		for i := range users {
			if scope, err := users[i].GetScopeForSourcePath(source.Path); err == nil && scope != "" {
				scopes[scope] = true
			}
		}
		cutoff := now.AddDate(0, 0, -source.Config.Trash.RetentionDays)
		for scope := range scopes {
			t, err := Open(source.Name, scope)
			if err != nil {
				logger.Debugf("trash cleanup skipped scope %s of source %s: %v", scope, source.Name, err)
				continue
			}
			removed, left, err := t.RemoveExpired(cutoff)
			if err != nil {
				logger.Errorf("trash cleanup failed for scope %s of source %s: %v", scope, source.Name, err)
			}
			if left > 0 {
				if err := state.AddTrashScope(source.Path, scope); err != nil {
					logger.Errorf("trash cleanup could not record scope %s of source %s: %v", scope, source.Name, err)
				}
			}
			if removed > 0 {
				logger.Infof("trash cleanup removed %d expired item(s) from scope %s of source %s", removed, scope, source.Name)
			}
		}
	}
}

func purgeable(source *settings.Source) bool {
	return source.Config.Trash.Enabled && source.Config.Trash.RetentionDays > 0 && !source.Config.ReadOnly
}
