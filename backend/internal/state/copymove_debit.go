package state

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// CopyMoveNeedsSourceDebit reports whether a successful move/rename must debit accounted source quotas.
// fromSourceName/fromSourcePath identify the SOURCE source; toSourceName identifies the DESTINATION
// source, so the in-root exemption applies only within one source (M3 mirror): a cross-source move
// A:/box/a -> B:/box/b leaves A's /box quota even though /box/b textually sits under it.
func CopyMoveNeedsSourceDebit(principal *users.User, fromSourceName, fromSourcePath, toSourceName, fromIndexPath, toIndexPath, action string) bool {
	if principal == nil || (action != "move" && action != "rename") {
		return false
	}
	fromIndexPath = normalizeQuotaPath(fromIndexPath)
	toIndexPath = normalizeQuotaPath(toIndexPath)
	sameSource := fromSourceName == toSourceName
	for _, fq := range ListFolderQuotasForSource(fromSourcePath) {
		if fq.LimitBytes <= 0 || (fq.UserID != 0 && fq.UserID != principal.ID) {
			continue
		}
		if !indexPathCovers(fq.Path, fromIndexPath) {
			continue
		}
		if sameSource && indexPathCovers(fq.Path, toIndexPath) {
			continue
		}
		if quota.EffectiveMeter(configuredFolderMeter(fq), fromSourceName, fq.Path) == quota.MeterAccounted {
			return true
		}
	}
	scopePath := scopeIndexPath(principal, fromSourceName)
	if !indexPathCovers(scopePath, fromIndexPath) || (sameSource && indexPathCovers(scopePath, toIndexPath)) {
		return false
	}
	for _, bs := range principal.BackendScopes {
		if bs.Path != fromSourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		configured := bs.Quota.Meter
		if configured == "" {
			configured = quota.MeterIndexScope
		}
		if quota.EffectiveMeter(configured, fromSourceName, scopePath) == quota.MeterAccounted {
			return true
		}
	}
	return false
}

// ApplyCopyMoveSourceDebit frees accounted usage on quota roots the source leaves after a successful move/rename.
// toSourceName is the DESTINATION source identity; the in-root exemption applies only within one source.
func ApplyCopyMoveSourceDebit(principal *users.User, fromSourceName, fromSourcePath, toSourceName, fromIndexPath, toIndexPath, action, shareHash string, logicalSize int64) error {
	if principal == nil || logicalSize <= 0 {
		return nil
	}
	if action != "move" && action != "rename" {
		return nil
	}
	fromIndexPath = normalizeQuotaPath(fromIndexPath)
	toIndexPath = normalizeQuotaPath(toIndexPath)
	sameSource := fromSourceName == toSourceName

	var deltas map[string]int64
	for _, fq := range ListFolderQuotasForSource(fromSourcePath) {
		if fq.LimitBytes <= 0 || (fq.UserID != 0 && fq.UserID != principal.ID) {
			continue
		}
		if !indexPathCovers(fq.Path, fromIndexPath) {
			continue
		}
		if sameSource && indexPathCovers(fq.Path, toIndexPath) {
			continue
		}
		if quota.EffectiveMeter(configuredFolderMeter(fq), fromSourceName, fq.Path) != quota.MeterAccounted {
			continue
		}
		if deltas == nil {
			deltas = make(map[string]int64)
		}
		deltas[fq.ID] -= logicalSize
	}
	scopePath := scopeIndexPath(principal, fromSourceName)
	scopeDebit := indexPathCovers(scopePath, fromIndexPath) && (!sameSource || !indexPathCovers(scopePath, toIndexPath))
	if len(deltas) == 0 && !scopeDebit {
		return nil
	}
	var scopeIDs []string
	if scopeDebit {
		scopeIDs = accountedScopeQuotaIDs(principal, fromSourceName, fromSourcePath)
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()
	// Pre-initialize every counter before applying any debit: a failed init
	// leaves all counters untouched, so a Finalize retry debits exactly once.
	for id := range deltas {
		if err := ensureQuotaCounterMemLocked(id); err != nil {
			return err
		}
	}
	for _, id := range scopeIDs {
		if err := ensureQuotaCounterMemLocked(id); err != nil {
			return err
		}
	}
	for id, delta := range deltas {
		if err := applyCounterDeltaLocked(id, delta); err != nil {
			return err
		}
	}
	for _, id := range scopeIDs {
		if err := applyCounterDeltaLocked(id, -logicalSize); err != nil {
			return err
		}
	}
	signalQuotaFlush()
	return nil
}
