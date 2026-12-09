package state

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// CopyMoveNeedsSourceDebit reports whether a successful move/rename must debit accounted source quotas.
func CopyMoveNeedsSourceDebit(principal *users.User, sourceName, sourcePath, fromIndexPath, toIndexPath, action string) bool {
	if principal == nil || (action != "move" && action != "rename") {
		return false
	}
	fromIndexPath = normalizeQuotaPath(fromIndexPath)
	toIndexPath = normalizeQuotaPath(toIndexPath)
	for _, fq := range ListFolderQuotasForSource(sourcePath) {
		if fq.LimitBytes <= 0 || (fq.UserID != 0 && fq.UserID != principal.ID) {
			continue
		}
		if !indexPathCovers(fq.Path, fromIndexPath) {
			continue
		}
		if indexPathCovers(fq.Path, toIndexPath) {
			continue
		}
		if quota.EffectiveMeter(configuredFolderMeter(fq), sourceName, fq.Path) == quota.MeterAccounted {
			return true
		}
	}
	scopePath := scopeIndexPath(principal, sourceName)
	if !indexPathCovers(scopePath, fromIndexPath) || indexPathCovers(scopePath, toIndexPath) {
		return false
	}
	for _, bs := range principal.BackendScopes {
		if bs.Path != sourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		configured := bs.Quota.Meter
		if configured == "" {
			configured = quota.MeterIndexScope
		}
		if quota.EffectiveMeter(configured, sourceName, scopePath) == quota.MeterAccounted {
			return true
		}
	}
	return false
}

// ApplyCopyMoveSourceDebit frees accounted usage on quota roots the source leaves after a successful move/rename.
func ApplyCopyMoveSourceDebit(principal *users.User, sourceName, sourcePath, fromIndexPath, toIndexPath, action, shareHash string, logicalSize int64) error {
	if principal == nil || logicalSize <= 0 {
		return nil
	}
	if action != "move" && action != "rename" {
		return nil
	}
	fromIndexPath = normalizeQuotaPath(fromIndexPath)
	toIndexPath = normalizeQuotaPath(toIndexPath)

	var deltas map[string]int64
	for _, fq := range ListFolderQuotasForSource(sourcePath) {
		if fq.LimitBytes <= 0 || (fq.UserID != 0 && fq.UserID != principal.ID) {
			continue
		}
		if !indexPathCovers(fq.Path, fromIndexPath) {
			continue
		}
		if indexPathCovers(fq.Path, toIndexPath) {
			continue
		}
		if quota.EffectiveMeter(configuredFolderMeter(fq), sourceName, fq.Path) != quota.MeterAccounted {
			continue
		}
		if deltas == nil {
			deltas = make(map[string]int64)
		}
		deltas[fq.ID] -= logicalSize
	}
	scopePath := scopeIndexPath(principal, sourceName)
	scopeDebit := indexPathCovers(scopePath, fromIndexPath) && !indexPathCovers(scopePath, toIndexPath)
	if len(deltas) == 0 && !scopeDebit {
		return nil
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()
	for id, delta := range deltas {
		if err := applyCounterDeltaLocked(id, delta); err != nil {
			return err
		}
	}
	if scopeDebit {
		for _, id := range accountedScopeQuotaIDs(principal, sourceName, sourcePath) {
			if err := applyCounterDeltaLocked(id, -logicalSize); err != nil {
				return err
			}
		}
	}
	signalQuotaFlush()
	return nil
}
