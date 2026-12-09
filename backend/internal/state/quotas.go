package state

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

var (
	quotasMux             sync.RWMutex
	quotaFlusherMu        sync.Mutex
	folderQuotasByID      map[string]*quota.FolderQuota
	folderQuotasBySource  map[string][]string // source path -> quota ids
	quotaCounters         map[string]*quotaCounterMem
	reservationsBySession map[string][]quotaReservation
	pendingIndexDelta     map[string]*pendingIndexEntry // quota_id -> bytes not yet in index rollup
	quotaFlusher          *quotaCounterFlusher
)

type quotaCounterMem struct {
	UsedBytes     int64
	ReservedBytes int64
	Dirty         bool
}

// pendingIndexEntry is a signed byte delta applied to an index-meter quota
// before the index rollup reflects it. baseline is the rollup value observed
// when the entry was first resolved against a snapshot; when a later read
// sees a different rollup, the refresh has absorbed the delta and the entry
// is retired. Until baseline is stamped (first read after the write), the
// delta is always applied on top of the rollup.
type pendingIndexEntry struct {
	delta       int64
	baseline    int64
	hasBaseline bool
}

type quotaReservation struct {
	QuotaID string
	Bytes   int64
	Meter   string
	Kind    string
}

func initQuotaMaps() {
	folderQuotasByID = make(map[string]*quota.FolderQuota)
	folderQuotasBySource = make(map[string][]string)
	quotaCounters = make(map[string]*quotaCounterMem)
	reservationsBySession = make(map[string][]quotaReservation)
	pendingIndexDelta = make(map[string]*pendingIndexEntry)
}

// InitQuotas loads quota rows and starts the counter flusher.
func InitQuotas(cfg settings.Database) error {
	initQuotaMaps()
	if sqlDb == nil {
		return nil
	}

	rows, err := sqlDb.GetAllFolderQuotas()
	if err != nil {
		return fmt.Errorf("load folder quotas: %w", err)
	}
	for _, q := range rows {
		storeFolderQuota(q)
	}

	counters, err := sqlDb.GetAllQuotaCounters()
	if err != nil {
		return fmt.Errorf("load quota counters: %w", err)
	}
	var staleReservedIDs []string
	quotasMux.Lock()
	for _, c := range counters {
		quotaCounters[c.QuotaID] = &quotaCounterMem{
			UsedBytes:     c.UsedBytes,
			ReservedBytes: 0,
		}
		if c.ReservedBytes > 0 {
			quotaCounters[c.QuotaID].Dirty = true
			staleReservedIDs = append(staleReservedIDs, c.QuotaID)
		}
	}
	quotasMux.Unlock()

	startQuotaFlusher(cfg.Quotas)

	for _, id := range staleReservedIDs {
		markQuotaCounterDirty(id)
	}

	return nil
}

func storeFolderQuota(q quota.FolderQuota) {
	copyQ := q
	folderQuotasByID[q.ID] = &copyQ
	ids := folderQuotasBySource[q.Source]
	if !containsString(ids, q.ID) {
		folderQuotasBySource[q.Source] = append(ids, q.ID)
	}
}

func containsString(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

// StopQuotaFlusher flushes dirty counters and stops the background loop.
func StopQuotaFlusher() {
	flusher := detachQuotaFlusher()
	if flusher != nil {
		flusher.Stop()
	}
}

func detachQuotaFlusher() *quotaCounterFlusher {
	quotaFlusherMu.Lock()
	flusher := quotaFlusher
	quotaFlusher = nil
	quotaFlusherMu.Unlock()
	return flusher
}

func quotaFlusherSnapshot() *quotaCounterFlusher {
	quotaFlusherMu.Lock()
	f := quotaFlusher
	quotaFlusherMu.Unlock()
	return f
}

func markQuotaCounterDirty(quotaID string) {
	f := quotaFlusherSnapshot()
	if f != nil {
		f.markDirty(quotaID)
	}
}

// GetFolderQuotaByPath returns a folder quota for exact source+path (first match).
// GetFolderQuotaByID returns a copy of a folder quota by id.
func GetFolderQuotaByID(id string) (*quota.FolderQuota, error) {
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	q, ok := folderQuotasByID[id]
	if !ok {
		return nil, fmt.Errorf("quota not found")
	}
	copyQ := *q
	return &copyQ, nil
}

func GetFolderQuotaByPath(source, path string) (*quota.FolderQuota, error) {
	return GetFolderQuotaByPathAndUser(source, path, 0)
}

// GetFolderQuotaByPathAndUser returns a folder quota for exact source, path, and user binding (0 = all users).
func GetFolderQuotaByPathAndUser(source, path string, userID uint64) (*quota.FolderQuota, error) {
	path = normalizeQuotaPath(path)
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	for _, id := range folderQuotasBySource[source] {
		q := folderQuotasByID[id]
		if q != nil && normalizeQuotaPath(q.Path) == path && q.UserID == userID {
			copyQ := *q
			return &copyQ, nil
		}
	}
	return nil, fmt.Errorf("quota not found")
}

// ListFolderQuotasForSource returns folder quotas for a source.
func ListFolderQuotasForSource(source string) []quota.FolderQuota {
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	ids := folderQuotasBySource[source]
	out := make([]quota.FolderQuota, 0, len(ids))
	for _, id := range ids {
		if q := folderQuotasByID[id]; q != nil {
			out = append(out, *q)
		}
	}
	return out
}

// CreateFolderQuota persists and caches a folder quota.
func CreateFolderQuota(source, path string, userID uint64, limitBytes int64, meter string) (*quota.FolderQuota, error) {
	path = normalizeQuotaPath(path)
	if limitBytes <= 0 {
		return nil, fmt.Errorf("limit must be positive")
	}
	meter = strings.TrimSpace(meter)
	if meter == "" {
		meter = quota.MeterIndexSize
	}
	sourceName := sourceNameForPath(source)
	if sourceName != "" {
		if err := quota.ValidateConfiguredMeter(sourceName, meter); err != nil {
			return nil, err
		}
	}
	q := quota.FolderQuota{
		ID:         uuid.New().String(),
		Source:     source,
		Path:       path,
		UserID:     userID,
		LimitBytes: limitBytes,
		Meter:      meter,
	}

	quotasMux.Lock()
	defer quotasMux.Unlock()

	if err := sqlDb.SaveFolderQuota(&q); err != nil {
		return nil, err
	}
	storeFolderQuota(q)
	if err := ensureQuotaCounterMem(q.ID); err != nil {
		return nil, err
	}
	copyQ := q
	return &copyQ, nil
}

// UpdateFolderQuota updates limit and optional meter; userID is applied only when userIDPatch is non-nil.
func UpdateFolderQuota(id string, limitBytes int64, meter string, userIDPatch *uint64) (*quota.FolderQuota, error) {
	quotasMux.Lock()
	defer quotasMux.Unlock()

	q, ok := folderQuotasByID[id]
	if !ok {
		return nil, fmt.Errorf("quota not found")
	}
	if limitBytes > 0 {
		q.LimitBytes = limitBytes
	}
	if userIDPatch != nil {
		q.UserID = *userIDPatch
	}
	meter = strings.TrimSpace(meter)
	if meter != "" {
		sourceName := sourceNameForPath(q.Source)
		if sourceName != "" {
			if err := quota.ValidateConfiguredMeter(sourceName, meter); err != nil {
				return nil, err
			}
		}
		q.Meter = meter
	}
	if err := sqlDb.SaveFolderQuota(q); err != nil {
		return nil, err
	}
	copyQ := *q
	return &copyQ, nil
}

func sourceNameForPath(sourcePath string) string {
	if src, ok := settings.Config.Server.SourceMap[sourcePath]; ok {
		return src.Name
	}
	return ""
}

// DeleteFolderQuota removes a folder quota and its counter.
func DeleteFolderQuota(id string) error {
	quotasMux.Lock()
	defer quotasMux.Unlock()

	q, ok := folderQuotasByID[id]
	if !ok {
		return fmt.Errorf("quota not found")
	}
	if err := sqlDb.DeleteFolderQuota(id); err != nil {
		return err
	}
	delete(folderQuotasByID, id)
	ids := folderQuotasBySource[q.Source]
	for i, v := range ids {
		if v == id {
			folderQuotasBySource[q.Source] = append(ids[:i], ids[i+1:]...)
			break
		}
	}
	delete(quotaCounters, id)
	delete(pendingIndexDelta, id)
	return nil
}

func ensureQuotaCounterMem(quotaID string) error {
	if _, ok := quotaCounters[quotaID]; ok {
		return nil
	}
	if err := sqlDb.EnsureQuotaCounter(quotaID); err != nil {
		return err
	}
	quotaCounters[quotaID] = &quotaCounterMem{}
	return nil
}

// EnsureShareQuotaCounter creates counter for share quota.
func EnsureShareQuotaCounter(hash string) error {
	quotasMux.Lock()
	defer quotasMux.Unlock()
	return ensureQuotaCounterMem(quota.ShareQuotaID(hash))
}

// DeleteShareQuotaCounter removes share quota counter from SQL and memory.
func DeleteShareQuotaCounter(hash string) error {
	quotasMux.Lock()
	defer quotasMux.Unlock()
	id := quota.ShareQuotaID(hash)
	if err := sqlDb.DeleteQuotaCounter(id); err != nil {
		return err
	}
	delete(quotaCounters, id)
	delete(pendingIndexDelta, id)
	return nil
}

// RebuildShareQuotaUsage sets share counter used bytes from indexed size at indexPath.
func RebuildShareQuotaUsage(hash, sourceName, indexPath string) error {
	size, ok := IndexedPathBytes(sourceName, indexPath, true)
	if !ok {
		size = 0
	}
	id := quota.ShareQuotaID(hash)
	quotasMux.Lock()
	defer quotasMux.Unlock()
	if err := ensureQuotaCounterMemLocked(id); err != nil {
		return err
	}
	c := quotaCounters[id]
	c.UsedBytes = size
	c.ReservedBytes = 0
	c.Dirty = true
	markQuotaCounterDirty(id)
	signalQuotaFlush()
	return nil
}

// GetQuotaCounterSnapshot returns used/reserved for a quota_id.
func GetQuotaCounterSnapshot(quotaID string) (used, reserved int64) {
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	if c := quotaCounters[quotaID]; c != nil {
		return c.UsedBytes, c.ReservedBytes
	}
	return 0, 0
}

// GetShareQuotaUsage returns used and reserved bytes for a share.
func GetShareQuotaUsage(hash string) (used, reserved int64) {
	return GetQuotaCounterSnapshot(quota.ShareQuotaID(hash))
}

// FolderQuotaSnapshot builds a snapshot for a folder quota.
func FolderQuotaSnapshot(q quota.FolderQuota, sourceName string) quota.Snapshot {
	configured := configuredFolderMeter(q)
	effective := quota.EffectiveMeter(configured, sourceName, q.Path)
	used, reserved := folderUsageForMeter(effective, sourceName, q.Path, q.ID)
	status := quota.MeasurementStatus(configured, effective)
	logger.Debugf("quota snapshot: id=%s source=%s indexPath=%q configured=%s effective=%s used=%d reserved=%d status=%s",
		q.ID, sourceName, q.Path, configured, effective, used, reserved, status)
	return quota.Snapshot{
		QuotaID:           q.ID,
		Kind:              "folder",
		LimitBytes:        q.LimitBytes,
		UsedBytes:         used,
		ReservedBytes:     reserved,
		Meter:             effective,
		ConfiguredMeter:   configured,
		EffectiveMeter:    effective,
		MeasurementStatus: status,
	}
}

// FolderQuotaUsagePreview returns usage for a path without a persisted quota row.
func FolderQuotaUsagePreview(sourceName, indexPath string) quota.Snapshot {
	configured := quota.MeterIndexSize
	effective := quota.EffectiveMeter(configured, sourceName, indexPath)
	used, reserved := folderUsageForMeter(effective, sourceName, indexPath, "")
	status := quota.MeasurementStatus(configured, effective)
	logger.Debugf("quota usage preview: source=%s indexPath=%q effective=%s used=%d status=%s",
		sourceName, indexPath, effective, used, status)
	return quota.Snapshot{
		UsedBytes:         used,
		ReservedBytes:     reserved,
		Meter:             effective,
		ConfiguredMeter:   configured,
		EffectiveMeter:    effective,
		MeasurementStatus: status,
	}
}

func configuredFolderMeter(q quota.FolderQuota) string {
	if q.Meter == "" {
		return quota.MeterIndexSize
	}
	return q.Meter
}

func folderUsageForMeter(meter, sourceName, indexPath, quotaID string) (used, reserved int64) {
	if meter == quota.MeterAccounted {
		return GetQuotaCounterSnapshot(quotaID)
	}
	used, _ = indexFolderUsage(sourceName, indexPath)
	used += resolvePendingIndexDelta(quotaID, used)
	if used < 0 {
		used = 0
	}
	return used, getCounterReserved(quotaID)
}

// ScopeQuotaSnapshot builds a snapshot for a user scope quota.
func ScopeQuotaSnapshot(user *users.User, sourceName string, sq *users.ScopeQuota) quota.Snapshot {
	if sq == nil || sq.LimitBytes <= 0 {
		return quota.Snapshot{}
	}
	configured := sq.Meter
	if configured == "" {
		configured = quota.MeterIndexScope
	}
	scopePath := scopeIndexPath(user, sourceName)
	effective := quota.EffectiveMeter(configured, sourceName, scopePath)
	used, reserved := scopeUsageForMeter(effective, user, sourceName, scopePath, sq.ID)
	return quota.Snapshot{
		QuotaID:           sq.ID,
		Kind:              "scope",
		LimitBytes:        sq.LimitBytes,
		UsedBytes:         used,
		ReservedBytes:     reserved,
		Meter:             effective,
		ConfiguredMeter:   configured,
		EffectiveMeter:    effective,
		MeasurementStatus: quota.MeasurementStatus(configured, effective),
	}
}

func scopeUsageForMeter(meter string, user *users.User, sourceName, scopePath, quotaID string) (used, reserved int64) {
	if meter == quota.MeterAccounted {
		return GetQuotaCounterSnapshot(quotaID)
	}
	used, _ = indexFolderUsage(sourceName, scopePath)
	used += resolvePendingIndexDelta(quotaID, used)
	if used < 0 {
		used = 0
	}
	return used, getCounterReserved(quotaID)
}

func scopeIndexPath(user *users.User, sourceName string) string {
	sourceInfo, ok := settings.Config.Server.NameToSource[sourceName]
	if !ok {
		return "/"
	}
	scopePath, err := user.GetScopeForSourcePath(sourceInfo.Path)
	if err != nil {
		return "/"
	}
	return scopePath
}

func getCounterReserved(quotaID string) int64 {
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	if c := quotaCounters[quotaID]; c != nil {
		return c.ReservedBytes
	}
	return 0
}

// resolvePendingIndexDelta returns the overlay delta to add to rollup for
// quotaID, retiring the entry when the rollup has moved since the entry was
// baselined (the index refresh absorbed the delta). Single pass under lock:
// stamp-or-retire on one compare, never re-reads the rollup. A concurrent
// refresh landing between the caller's rollup read and this lock can make
// one snapshot double-count; the next ordinary snapshot is correct and usage
// clamps at zero — bounded staleness, never a recomputation loop.
func resolvePendingIndexDelta(quotaID string, rollup int64) int64 {
	if quotaID == "" {
		return 0
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()
	entry, ok := pendingIndexDelta[quotaID]
	if !ok || entry == nil {
		return 0
	}
	if entry.hasBaseline && rollup != entry.baseline {
		delete(pendingIndexDelta, quotaID)
		return 0
	}
	if !entry.hasBaseline {
		entry.baseline = rollup
		entry.hasBaseline = true
	}
	return entry.delta
}

// addPendingIndexDeltaLocked accumulates delta into quotaID's overlay entry.
// Caller must hold quotasMux. An existing baseline is preserved: new bytes
// written before the refresh still retire together with the old delta when
// the rollup next moves.
func addPendingIndexDeltaLocked(quotaID string, delta int64) {
	if quotaID == "" || delta == 0 {
		return
	}
	entry := pendingIndexDelta[quotaID]
	if entry == nil {
		entry = &pendingIndexEntry{}
		pendingIndexDelta[quotaID] = entry
	}
	entry.delta += delta
	if entry.delta == 0 && !entry.hasBaseline {
		delete(pendingIndexDelta, quotaID)
	}
}

func indexFolderUsage(sourceName, indexPath string) (int64, int64) {
	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		logger.Debugf("quota usage: index missing for source=%s indexPath=%q", sourceName, indexPath)
		return 0, 0
	}
	key := folderSizeLookupKeyForQuota(indexPath)
	size, ok := idx.GetFolderSizeForIndexPath(indexPath)
	if !ok {
		logger.Debugf("quota usage: folder size unavailable source=%s indexPath=%q lookupKey=%q", sourceName, indexPath, key)
		return 0, 0
	}
	logger.Debugf("quota usage: source=%s indexPath=%q lookupKey=%q usedBytes=%d", sourceName, indexPath, key, size)
	return int64(size), 0
}

func folderSizeLookupKeyForQuota(path string) string {
	path = normalizeQuotaPath(path)
	if path == "/" {
		return "/"
	}
	return path + "/"
}

func normalizeQuotaPath(path string) string {
	path = strings.TrimSpace(path)
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

func indexPathCovers(root, target string) bool {
	root = normalizeQuotaPath(root)
	target = normalizeQuotaPath(target)
	if root == "/" {
		return true
	}
	return target == root || strings.HasPrefix(target, root+"/")
}

// NestedDestinationQuotas returns the accounted folder quotas rooted STRICTLY
// below destIndexPath for principal — quotas the covering builders in
// BuildCopyMoveReserveChecks cannot see, because they only span quotas
// covering destIndexPath (including quotas rooted at destIndexPath itself).
// Keeping the two sets disjoint prevents a quota at destIndexPath with a
// zero reserve delta from being settled twice (once as nested, once in the
// covering signed rebuild). Reduces the bypass CodeRabbit flagged (Round 4
// C4): without this, a copy into a folder whose subfolder carries a tight
// accounted limit reserved nothing against that limit. Index meters are
// excluded (their usage derives from the index rollup and reconciles on
// its own); the copymove engine settles these per quota with measured
// subtree actuals. Effective-meter filtering matches
// ApplyCopyMoveSourceDebit: only quotas whose effective meter is accounted
// for this principal and destination source qualify.
func NestedDestinationQuotas(principal *users.User, sourceName, sourcePath, destIndexPath string) []quota.FolderQuota {
	if principal == nil {
		return nil
	}
	destIndexPath = normalizeQuotaPath(destIndexPath)
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	var out []quota.FolderQuota
	for _, id := range folderQuotasBySource[sourcePath] {
		q := folderQuotasByID[id]
		if q == nil || q.LimitBytes <= 0 {
			continue
		}
		if q.UserID != 0 && q.UserID != principal.ID {
			continue
		}
		qPath := normalizeQuotaPath(q.Path)
		if qPath == destIndexPath || !indexPathCovers(destIndexPath, qPath) {
			continue
		}
		if quota.EffectiveMeter(configuredFolderMeter(*q), sourceName, q.Path) != quota.MeterAccounted {
			continue
		}
		out = append(out, *q)
	}
	return out
}

// ApplicableFolderQuotas returns folder quotas covering destIndexPath for principal.
func ApplicableFolderQuotas(sourcePath, destIndexPath string, principalUserID uint64) []quota.FolderQuota {
	destIndexPath = normalizeQuotaPath(destIndexPath)
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	var out []quota.FolderQuota
	for _, id := range folderQuotasBySource[sourcePath] {
		q := folderQuotasByID[id]
		if q == nil || q.LimitBytes <= 0 {
			continue
		}
		if q.UserID != 0 && q.UserID != principalUserID {
			continue
		}
		if !indexPathCovers(q.Path, destIndexPath) {
			continue
		}
		out = append(out, *q)
	}
	return out
}

type reserveApplyPlan struct {
	chk          QuotaReserveCheck
	existingIdx  int
	counterDelta int64
}

// ReserveQuota increases reserved bytes for applicable quotas.
func ReserveQuota(sessionID string, checks []QuotaReserveCheck) error {
	if sessionID == "" || len(checks) == 0 {
		return nil
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()

	plans := make([]reserveApplyPlan, 0, len(checks))
	for _, chk := range checks {
		if chk.LimitBytes <= 0 || chk.DeltaBytes <= 0 {
			continue
		}
		existingIdx := -1
		var existingBytes int64
		for i, r := range reservationsBySession[sessionID] {
			if r.QuotaID == chk.QuotaID {
				existingIdx = i
				existingBytes = r.Bytes
				break
			}
		}
		if existingIdx >= 0 && existingBytes == chk.DeltaBytes {
			continue
		}
		reservedOther := sumSessionReservedLocked(chk.QuotaID)
		if existingIdx >= 0 {
			reservedOther -= existingBytes
		}
		if chk.UsedBytes+reservedOther+chk.DeltaBytes > chk.LimitBytes {
			return fmt.Errorf("quota exceeded for %s", chk.QuotaID)
		}
		counterDelta := chk.DeltaBytes
		if existingIdx >= 0 {
			counterDelta = chk.DeltaBytes - existingBytes
		}
		plans = append(plans, reserveApplyPlan{
			chk:          chk,
			existingIdx:  existingIdx,
			counterDelta: counterDelta,
		})
	}

	for _, plan := range plans {
		chk := plan.chk
		if chk.Meter == quota.MeterAccounted || chk.Kind == "share" {
			if err := ensureQuotaCounterMemLocked(chk.QuotaID); err != nil {
				return err
			}
		}
	}
	for _, plan := range plans {
		chk := plan.chk
		if chk.Meter == quota.MeterAccounted || chk.Kind == "share" {
			quotaCounters[chk.QuotaID].ReservedBytes += plan.counterDelta
		}
		if plan.existingIdx >= 0 {
			reservationsBySession[sessionID][plan.existingIdx].Bytes = chk.DeltaBytes
			continue
		}
		reservationsBySession[sessionID] = append(reservationsBySession[sessionID], quotaReservation{
			QuotaID: chk.QuotaID,
			Bytes:   chk.DeltaBytes,
			Meter:   chk.Meter,
			Kind:    chk.Kind,
		})
	}
	return nil
}

func sumSessionReservedLocked(quotaID string) int64 {
	var total int64
	for _, rs := range reservationsBySession {
		for _, r := range rs {
			if r.QuotaID == quotaID {
				total += r.Bytes
			}
		}
	}
	return total
}

// SessionReservedForQuota returns bytes reserved across active sessions for a quota id.
func SessionReservedForQuota(quotaID string) int64 {
	quotasMux.RLock()
	defer quotasMux.RUnlock()
	return sumSessionReservedLocked(quotaID)
}

func ensureQuotaCounterMemLocked(quotaID string) error {
	if _, ok := quotaCounters[quotaID]; ok {
		return nil
	}
	if sqlDb == nil {
		return fmt.Errorf("quota counter store unavailable")
	}
	if err := sqlDb.EnsureQuotaCounter(quotaID); err != nil {
		return err
	}
	quotaCounters[quotaID] = &quotaCounterMem{}
	return nil
}

// CommitQuota applies committed byte delta and releases reservation for session.
// All accounted counters are initialized before any usage/reservation value is
// mutated: a failure to recreate a deleted counter leaves the session intact
// and earlier reservations uncharged, so callers can safely retry (the
// copymove engine's Finalize does exactly one retry).
func CommitQuota(sessionID string, deltaBytes int64) error {
	quotasMux.Lock()
	defer quotasMux.Unlock()

	rs := reservationsBySession[sessionID]
	if len(rs) == 0 {
		return nil
	}

	for _, r := range rs {
		if r.Meter == quota.MeterAccounted || r.Kind == "share" {
			if err := ensureQuotaCounterMemLocked(r.QuotaID); err != nil {
				return err
			}
		}
	}

	for _, r := range rs {
		isAccounted := r.Meter == quota.MeterAccounted || r.Kind == "share"
		commitBytes := r.Bytes
		if commitBytes <= 0 && deltaBytes > 0 {
			commitBytes = deltaBytes
		}
		if isAccounted {
			c := quotaCounters[r.QuotaID]
			if c.ReservedBytes >= r.Bytes {
				c.ReservedBytes -= r.Bytes
			} else {
				c.ReservedBytes = 0
			}
			c.UsedBytes += commitBytes
			if c.UsedBytes < 0 {
				c.UsedBytes = 0
			}
			c.Dirty = true
			markQuotaCounterDirty(r.QuotaID)
		} else {
			addPendingIndexDeltaLocked(r.QuotaID, commitBytes)
		}
	}

	delete(reservationsBySession, sessionID)
	signalQuotaFlush()
	return nil
}

// ReleaseQuota releases reservations without committing usage.
func ReleaseQuota(sessionID string) {
	quotasMux.Lock()
	defer quotasMux.Unlock()
	releaseSessionReservationsLocked(sessionID)
}

func releaseSessionReservationsLocked(sessionID string) {
	rs, ok := reservationsBySession[sessionID]
	if !ok {
		return
	}
	delete(reservationsBySession, sessionID)
	for _, r := range rs {
		if c := quotaCounters[r.QuotaID]; c != nil {
			if c.ReservedBytes >= r.Bytes {
				c.ReservedBytes -= r.Bytes
			} else {
				c.ReservedBytes = 0
			}
		}
	}
}

// CommitQuotaActual commits the ACTUAL bytes measured after execution instead of the
// reserved bytes, and releases the reservation. Accounted/share reservations take
// logicalActual; index-meter reservations add indexedActual to the pending overlay.
// Used by the copymove engine's Finalize re-measure (M9): bytes that grew or shrank
// between admission measurement and execution are charged/credited to reality.
// Actuals are SIGNED nets (actual minus overwrite credit): an item that shrank
// below the replaced destination's credit must decrease the counter, so negative
// values apply as adjustments (per-counter UsedBytes still floors at zero).
// All accounted counters are initialized before any value is mutated, so an
// ensure failure leaves the session intact for a safe retry.
func CommitQuotaActual(sessionID string, logicalActual, indexedActual int64) error {
	return CommitQuotaActualPerQuota(sessionID, logicalActual, indexedActual, nil)
}

// CommitQuotaActualPerQuota is CommitQuotaActual with per-quota logical
// overrides: an accounted reservation whose quota ID appears in perQuota
// commits that value instead of logicalActual. The copymove engine uses
// this for folder quotas rooted at-or-below the destination (Round 4 C4),
// whose reserved upper bound is the whole item but whose landed bytes are
// only the subtree under the quota root; committing the whole-item net
// there would overcharge the subfolder counter. Share and index-meter
// reservations ignore perQuota and keep the scalar actuals.
func CommitQuotaActualPerQuota(sessionID string, logicalActual, indexedActual int64, perQuota map[string]int64) error {
	quotasMux.Lock()
	defer quotasMux.Unlock()

	rs := reservationsBySession[sessionID]
	if len(rs) == 0 {
		return nil
	}

	for _, r := range rs {
		if r.Meter == quota.MeterAccounted || r.Kind == "share" {
			if err := ensureQuotaCounterMemLocked(r.QuotaID); err != nil {
				return err
			}
		}
	}

	for _, r := range rs {
		isAccounted := r.Meter == quota.MeterAccounted || r.Kind == "share"
		if isAccounted {
			actual := logicalActual
			if override, ok := perQuota[r.QuotaID]; ok {
				actual = override
			}
			c := quotaCounters[r.QuotaID]
			if c.ReservedBytes >= r.Bytes {
				c.ReservedBytes -= r.Bytes
			} else {
				c.ReservedBytes = 0
			}
			c.UsedBytes += actual
			if c.UsedBytes < 0 {
				c.UsedBytes = 0
			}
			c.Dirty = true
			markQuotaCounterDirty(r.QuotaID)
		} else {
			addPendingIndexDeltaLocked(r.QuotaID, indexedActual)
		}
	}

	delete(reservationsBySession, sessionID)
	signalQuotaFlush()
	return nil
}

// ApplyQuotaCounterDeltas applies signed byte deltas to accounted quota counters by ID.
// Used by the copymove engine at Finalize for meters that had no admission reservation
// (e.g. an overwrite-credit-netted admit whose item grew during execution, M9).
// All counters are initialized before any delta is applied: a failed init leaves
// every counter untouched, so the engine's retry can re-send the full batch safely.
func ApplyQuotaCounterDeltas(deltas map[string]int64) error {
	if len(deltas) == 0 {
		return nil
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()
	for id, delta := range deltas {
		if delta == 0 {
			continue
		}
		if err := ensureQuotaCounterMemLocked(id); err != nil {
			return err
		}
	}
	for id, delta := range deltas {
		if delta == 0 {
			continue
		}
		if err := applyCounterDeltaLocked(id, delta); err != nil {
			return err
		}
	}
	signalQuotaFlush()
	return nil
}

// AddPendingIndexDeltas adds signed byte deltas to the index-meter overlay by quota ID
// (see ApplyQuotaCounterDeltas). Each entry retires at the first snapshot taken
// after the index rollup moves past the entry's baseline.
func AddPendingIndexDeltas(deltas map[string]int64) {
	if len(deltas) == 0 {
		return
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()
	for id, delta := range deltas {
		addPendingIndexDeltaLocked(id, delta)
	}
}

// ForceCommitSessionQuota commits reserved usage for a session; retries once on failure.
func ForceCommitSessionQuota(sessionID string, deltaBytes int64) error {
	if err := CommitQuota(sessionID, deltaBytes); err == nil {
		return nil
	}
	if retryErr := CommitQuota(sessionID, deltaBytes); retryErr != nil {
		return fmt.Errorf("quota commit failed after retry: %w", retryErr)
	}
	return nil
}

// DeleteAdjustments holds accounted quota updates to apply after a successful delete.
type DeleteAdjustments struct {
	Deltas map[string]int64
	Resets []string
}

// PrepareAccountedDelete captures quota adjustments while deleted paths are still indexed.
// Folder quotas rooted inside a deleted directory are reset; covering quotas use itemBytes.
func PrepareAccountedDelete(principal *users.User, sourceName, sourcePath, indexPath, shareHash string, isDir bool, itemBytes int64) DeleteAdjustments {
	adj := DeleteAdjustments{Deltas: make(map[string]int64)}
	if principal == nil {
		return adj
	}
	indexPath = normalizeQuotaPath(indexPath)
	for _, fq := range ListFolderQuotasForSource(sourcePath) {
		if fq.LimitBytes <= 0 || (fq.UserID != 0 && fq.UserID != principal.ID) {
			continue
		}
		if isDir && indexPathCovers(indexPath, fq.Path) {
			if quota.EffectiveMeter(configuredFolderMeter(fq), sourceName, fq.Path) != quota.MeterAccounted {
				continue
			}
			adj.Resets = append(adj.Resets, fq.ID)
			continue
		}
		if !indexPathCovers(fq.Path, indexPath) {
			continue
		}
		if quota.EffectiveMeter(configuredFolderMeter(fq), sourceName, fq.Path) != quota.MeterAccounted {
			continue
		}
		if itemBytes > 0 {
			adj.Deltas[fq.ID] = -itemBytes
		}
	}
	if itemBytes > 0 {
		for _, id := range accountedScopeQuotaIDs(principal, sourceName, sourcePath) {
			adj.Deltas[id] = -itemBytes
		}
		if shareHash != "" {
			adj.Deltas[quota.ShareQuotaID(shareHash)] = -itemBytes
		}
	}
	return adj
}

// ApplyAccountedDelete applies prepared adjustments only after a successful deletion.
func ApplyAccountedDelete(adj DeleteAdjustments) error {
	quotasMux.Lock()
	defer quotasMux.Unlock()
	defer signalQuotaFlush()
	for id, delta := range adj.Deltas {
		if err := applyCounterDeltaLocked(id, delta); err != nil {
			return err
		}
	}
	for _, id := range adj.Resets {
		if err := resetAccountedUsageLocked(id); err != nil {
			return err
		}
	}
	return nil
}

func resetAccountedUsageLocked(quotaID string) error {
	if err := ensureQuotaCounterMemLocked(quotaID); err != nil {
		return err
	}
	c := quotaCounters[quotaID]
	c.UsedBytes = 0
	c.Dirty = true
	markQuotaCounterDirty(quotaID)
	return nil
}

func accountedScopeQuotaIDs(principal *users.User, sourceName, sourcePath string) []string {
	var ids []string
	for _, bs := range principal.BackendScopes {
		if bs.Path != sourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		configured := bs.Quota.Meter
		if configured == "" {
			configured = quota.MeterIndexScope
		}
		if quota.EffectiveMeter(configured, sourceName, scopeIndexPath(principal, sourceName)) == quota.MeterAccounted {
			ids = append(ids, bs.Quota.ID)
		}
	}
	return ids
}

// ApplyAccountedUsageDelta adjusts accounted and share quota counters for a path (negative delta frees space).
func ApplyAccountedUsageDelta(principal *users.User, sourceName, sourcePath, indexPath, shareHash string, delta int64) error {
	if delta == 0 || principal == nil {
		return nil
	}
	principalID := principal.ID
	quotasMux.Lock()
	defer quotasMux.Unlock()

	for _, fq := range applicableFolderQuotasLocked(sourcePath, indexPath, principalID) {
		configured := configuredFolderMeter(fq)
		effective := quota.EffectiveMeter(configured, sourceName, fq.Path)
		if effective != quota.MeterAccounted {
			continue
		}
		if err := applyCounterDeltaLocked(fq.ID, delta); err != nil {
			return err
		}
	}

	for _, id := range accountedScopeQuotaIDs(principal, sourceName, sourcePath) {
		if err := applyCounterDeltaLocked(id, delta); err != nil {
			return err
		}
	}

	if shareHash != "" {
		id := quota.ShareQuotaID(shareHash)
		if err := applyCounterDeltaLocked(id, delta); err != nil {
			return err
		}
	}

	signalQuotaFlush()
	return nil
}

func applicableFolderQuotasLocked(sourcePath, destIndexPath string, principalUserID uint64) []quota.FolderQuota {
	destIndexPath = normalizeQuotaPath(destIndexPath)
	var out []quota.FolderQuota
	for _, id := range folderQuotasBySource[sourcePath] {
		q := folderQuotasByID[id]
		if q == nil || q.LimitBytes <= 0 {
			continue
		}
		if q.UserID != 0 && q.UserID != principalUserID {
			continue
		}
		if !indexPathCovers(q.Path, destIndexPath) {
			continue
		}
		out = append(out, *q)
	}
	return out
}

func applyCounterDeltaLocked(quotaID string, delta int64) error {
	if err := ensureQuotaCounterMemLocked(quotaID); err != nil {
		return err
	}
	c := quotaCounters[quotaID]
	c.UsedBytes += delta
	if c.UsedBytes < 0 {
		c.UsedBytes = 0
	}
	c.Dirty = true
	markQuotaCounterDirty(quotaID)
	return nil
}

type QuotaReserveCheck struct {
	QuotaID    string
	Kind       string
	Meter      string
	LimitBytes int64
	UsedBytes  int64
	DeltaBytes int64
}

// BuildReserveChecks builds reserve checks for an upload destination.
func BuildReserveChecks(principal *users.User, sourceName, sourcePath, destIndexPath string, shareHash string, shareLimit int64, delta int64) []QuotaReserveCheck {
	principalID := principal.ID
	checks := []QuotaReserveCheck{}

	for _, fq := range ApplicableFolderQuotas(sourcePath, destIndexPath, principalID) {
		configured := configuredFolderMeter(fq)
		effective := quota.EffectiveMeter(configured, sourceName, fq.Path)
		used, _ := folderUsageForMeter(effective, sourceName, fq.Path, fq.ID)
		checks = append(checks, QuotaReserveCheck{
			QuotaID:    fq.ID,
			Kind:       "folder",
			Meter:      effective,
			LimitBytes: fq.LimitBytes,
			UsedBytes:  used,
			DeltaBytes: delta,
		})
	}

	for _, bs := range principal.BackendScopes {
		if bs.Path != sourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		sq := bs.Quota
		configured := sq.Meter
		if configured == "" {
			configured = quota.MeterIndexScope
		}
		scopePath := scopeIndexPath(principal, sourceName)
		effective := quota.EffectiveMeter(configured, sourceName, scopePath)
		used, _ := scopeUsageForMeter(effective, principal, sourceName, scopePath, sq.ID)
		checks = append(checks, QuotaReserveCheck{
			QuotaID:    sq.ID,
			Kind:       "scope",
			Meter:      effective,
			LimitBytes: sq.LimitBytes,
			UsedBytes:  used,
			DeltaBytes: delta,
		})
	}

	if shareHash != "" && shareLimit > 0 {
		id := quota.ShareQuotaID(shareHash)
		used, _ := GetQuotaCounterSnapshot(id)
		checks = append(checks, QuotaReserveCheck{
			QuotaID:    id,
			Kind:       "share",
			Meter:      quota.MeterAccounted,
			LimitBytes: shareLimit,
			UsedBytes:  used,
			DeltaBytes: delta,
		})
	}
	return checks
}

// IndexedPathBytes returns indexed byte size for a file or directory path.
func IndexedPathBytes(sourceName, indexPath string, isDir bool) (int64, bool) {
	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		return 0, false
	}
	normalized := normalizeQuotaPath(indexPath)
	if isDir {
		size, ok := idx.GetFolderSizeForIndexPath(normalized)
		return int64(size), ok
	}
	fi, err := idx.GetFileInfo(indexing.FileInfoRequest{
		IndexPath:      normalized,
		FollowSymlinks: true,
		Expand:         false,
	})
	if err != nil {
		return 0, false
	}
	return fi.Size, true
}

// copyMoveItemDelta computes how many bytes a meter at quotaRoot gains from a copy/move.
// sameSource is false when the item moves between different sources (source names differ):
// the in-root exemption must not apply then, because quotaRoot and fromIndexPath are index
// paths in different sources and textual containment across sources is meaningless — the
// destination meter genuinely gains the bytes (M3).
func copyMoveItemDelta(action string, sameSource bool, fromIndexPath string, quotaRoot string, itemSize, overwrite int64) int64 {
	if sameSource && (action == "move" || action == "rename") {
		if indexPathCovers(quotaRoot, fromIndexPath) {
			return 0
		}
	}
	delta := itemSize
	if overwrite > 0 {
		delta = itemSize - overwrite
	}
	if delta < 0 {
		return 0
	}
	return delta
}

// BuildCopyMoveReserveChecks builds reserve checks for copy/move into toIndexPath.
// copyMoveChargeBytes picks the size a meter charges: logical bytes for accounted quotas, indexed bytes for index meters.
func copyMoveChargeBytes(meter string, logicalSize, indexedSize int64) int64 {
	if meter == quota.MeterAccounted || !quota.IsIndexMeter(meter) {
		return logicalSize
	}
	return indexedSize
}

// copyMoveCreditBytes picks the overwrite credit a meter receives: logical bytes for
// accounted quotas, indexed bytes for index meters (same rule as copyMoveChargeBytes).
// A single scalar credit is meter-blind and mischarges when the two meters differ (M8).
func copyMoveCreditBytes(meter string, logicalCredit, indexedCredit int64) int64 {
	if meter == quota.MeterAccounted || !quota.IsIndexMeter(meter) {
		return logicalCredit
	}
	return indexedCredit
}

// BuildCopyMoveReserveChecks builds reserve checks for copy/move into toIndexPath. itemLogical and
// itemIndexed are the two size estimates; each quota charges the one its effective meter uses.
// overwriteLogical/overwriteIndexed are the per-meter replacement credits at the destination,
// picked the same way. sourceName/sourcePath identify the DESTINATION source; fromSourceName
// identifies the SOURCE source, so the in-root move exemption applies only within one source (M3).
func BuildCopyMoveReserveChecks(principal *users.User, fromSourceName, sourceName, sourcePath, fromIndexPath, toIndexPath, action string, itemLogical, itemIndexed, overwriteLogical, overwriteIndexed int64, shareHash string, shareLimit int64) []QuotaReserveCheck {
	principalID := principal.ID
	checks := []QuotaReserveCheck{}
	sameSource := fromSourceName == sourceName

	for _, fq := range ApplicableFolderQuotas(sourcePath, toIndexPath, principalID) {
		effective := quota.EffectiveMeter(configuredFolderMeter(fq), sourceName, fq.Path)
		itemSize := copyMoveChargeBytes(effective, itemLogical, itemIndexed)
		delta := copyMoveItemDelta(action, sameSource, fromIndexPath, fq.Path, itemSize, copyMoveCreditBytes(effective, overwriteLogical, overwriteIndexed))
		if delta <= 0 {
			continue
		}
		used, _ := folderUsageForMeter(effective, sourceName, fq.Path, fq.ID)
		checks = append(checks, QuotaReserveCheck{
			QuotaID:    fq.ID,
			Kind:       "folder",
			Meter:      effective,
			LimitBytes: fq.LimitBytes,
			UsedBytes:  used,
			DeltaBytes: delta,
		})
	}

	for _, bs := range principal.BackendScopes {
		if bs.Path != sourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		sq := bs.Quota
		scopePath := scopeIndexPath(principal, sourceName)
		configured := sq.Meter
		if configured == "" {
			configured = quota.MeterIndexScope
		}
		effective := quota.EffectiveMeter(configured, sourceName, scopePath)
		itemSize := copyMoveChargeBytes(effective, itemLogical, itemIndexed)
		delta := copyMoveItemDelta(action, sameSource, fromIndexPath, scopePath, itemSize, copyMoveCreditBytes(effective, overwriteLogical, overwriteIndexed))
		if delta <= 0 {
			continue
		}
		used, _ := scopeUsageForMeter(effective, principal, sourceName, scopePath, sq.ID)
		checks = append(checks, QuotaReserveCheck{
			QuotaID:    sq.ID,
			Kind:       "scope",
			Meter:      effective,
			LimitBytes: sq.LimitBytes,
			UsedBytes:  used,
			DeltaBytes: delta,
		})
	}

	if shareHash != "" && shareLimit > 0 {
		// Shares are always accounted, so they charge logical bytes and take the logical credit.
		delta := itemLogical
		if overwriteLogical > 0 {
			delta = itemLogical - overwriteLogical
		}
		if delta > 0 {
			id := quota.ShareQuotaID(shareHash)
			used, _ := GetQuotaCounterSnapshot(id)
			checks = append(checks, QuotaReserveCheck{
				QuotaID:    id,
				Kind:       "share",
				Meter:      quota.MeterAccounted,
				LimitBytes: shareLimit,
				UsedBytes:  used,
				DeltaBytes: delta,
			})
		}
	}
	return checks
}

// BuildCopyMoveSignedChecks mirrors BuildCopyMoveReserveChecks but emits
// SIGNED deltas (item minus per-meter overwrite credit, no zero clamp), for
// engine Finalize's no-reservation reconciliation: when an item shrank below
// its replacement credit after a credit-netted admission, the destination
// counter must decrease by the shortfall, not stay at the credited amount.
// In-root moves/renames net to zero for a fresh destination, but overwriting
// a counted destination inside the same root still releases the replaced
// bytes: the item's bytes were already counted under the root, so the delta
// is exactly -credit. Quotas with an exact zero delta are omitted.
func BuildCopyMoveSignedChecks(principal *users.User, fromSourceName, sourceName, sourcePath, fromIndexPath, toIndexPath, action string, itemLogical, itemIndexed, overwriteLogical, overwriteIndexed int64, shareHash string, shareLimit int64) []QuotaReserveCheck {
	return buildCopyMoveSignedChecks(principal, fromSourceName, sourceName, sourcePath, fromIndexPath, toIndexPath, action, itemLogical, itemIndexed, overwriteLogical, overwriteIndexed, shareHash, shareLimit, false)
}

// BuildCopyMoveFailureSignedChecks mirrors BuildCopyMoveSignedChecks for a
// FAILED execution (ReconcileFailed): the source never moved, so the
// in-root exemption — which assumes the item's bytes were already counted
// under the root and net to -credit — must not apply. Uniformly,
// delta = actual_now - credit_at_admission per meter: failed-before-
// mutation nets to zero, a partial copy charges its retained bytes, and a
// failed overwrite that already deleted the destination releases the
// credit. (Round 4 C1.)
func BuildCopyMoveFailureSignedChecks(principal *users.User, fromSourceName, sourceName, sourcePath, fromIndexPath, toIndexPath, action string, itemLogical, itemIndexed, overwriteLogical, overwriteIndexed int64, shareHash string, shareLimit int64) []QuotaReserveCheck {
	return buildCopyMoveSignedChecks(principal, fromSourceName, sourceName, sourcePath, fromIndexPath, toIndexPath, action, itemLogical, itemIndexed, overwriteLogical, overwriteIndexed, shareHash, shareLimit, true)
}

func buildCopyMoveSignedChecks(principal *users.User, fromSourceName, sourceName, sourcePath, fromIndexPath, toIndexPath, action string, itemLogical, itemIndexed, overwriteLogical, overwriteIndexed int64, shareHash string, shareLimit int64, failure bool) []QuotaReserveCheck {
	principalID := principal.ID
	checks := []QuotaReserveCheck{}
	sameSource := fromSourceName == sourceName

	signedDelta := func(quotaRoot string, itemLogical, itemIndexed int64, effective string, overwriteLogical, overwriteIndexed int64) int64 {
		credit := copyMoveCreditBytes(effective, overwriteLogical, overwriteIndexed)
		if !failure && sameSource && (action == "move" || action == "rename") && indexPathCovers(quotaRoot, fromIndexPath) {
			// In-root: the item's bytes are already counted under this root.
			// A fresh destination (credit 0) nets to zero; an overwrite of a
			// counted destination releases exactly the replaced bytes.
			return -credit
		}
		itemSize := copyMoveChargeBytes(effective, itemLogical, itemIndexed)
		return itemSize - credit
	}

	for _, fq := range ApplicableFolderQuotas(sourcePath, toIndexPath, principalID) {
		effective := quota.EffectiveMeter(configuredFolderMeter(fq), sourceName, fq.Path)
		delta := signedDelta(fq.Path, itemLogical, itemIndexed, effective, overwriteLogical, overwriteIndexed)
		if delta == 0 {
			continue
		}
		used, _ := folderUsageForMeter(effective, sourceName, fq.Path, fq.ID)
		checks = append(checks, QuotaReserveCheck{
			QuotaID: fq.ID, Kind: "folder", Meter: effective,
			LimitBytes: fq.LimitBytes, UsedBytes: used, DeltaBytes: delta,
		})
	}

	for _, bs := range principal.BackendScopes {
		if bs.Path != sourcePath || bs.Quota == nil || bs.Quota.LimitBytes <= 0 {
			continue
		}
		sq := bs.Quota
		scopePath := scopeIndexPath(principal, sourceName)
		configured := sq.Meter
		if configured == "" {
			configured = quota.MeterIndexScope
		}
		effective := quota.EffectiveMeter(configured, sourceName, scopePath)
		delta := signedDelta(scopePath, itemLogical, itemIndexed, effective, overwriteLogical, overwriteIndexed)
		if delta == 0 {
			continue
		}
		used, _ := scopeUsageForMeter(effective, principal, sourceName, scopePath, sq.ID)
		checks = append(checks, QuotaReserveCheck{
			QuotaID: sq.ID, Kind: "scope", Meter: effective,
			LimitBytes: sq.LimitBytes, UsedBytes: used, DeltaBytes: delta,
		})
	}

	if shareHash != "" && shareLimit > 0 {
		delta := itemLogical - overwriteLogical
		if delta != 0 {
			id := quota.ShareQuotaID(shareHash)
			used, _ := GetQuotaCounterSnapshot(id)
			checks = append(checks, QuotaReserveCheck{
				QuotaID: id, Kind: "share", Meter: quota.MeterAccounted,
				LimitBytes: shareLimit, UsedBytes: used, DeltaBytes: delta,
			})
		}
	}
	return checks
}

// HasApplicableQuotas reports whether any quota applies to this upload.
func HasApplicableQuotas(principal *users.User, sourcePath, destIndexPath, shareHash string, shareLimit int64) bool {
	if shareLimit > 0 {
		return true
	}
	if len(ApplicableFolderQuotas(sourcePath, destIndexPath, principal.ID)) > 0 {
		return true
	}
	for _, bs := range principal.BackendScopes {
		if bs.Path == sourcePath && bs.Quota != nil && bs.Quota.LimitBytes > 0 {
			return true
		}
	}
	return false
}

// --- flusher (mirrors activity recorder) ---

type quotaCounterFlusher struct {
	mu            sync.Mutex
	dirtyIDs      map[string]struct{}
	flushCh       chan struct{}
	stopCh        chan struct{}
	doneCh        chan struct{}
	flushInterval time.Duration
	maxBuffers    int
	stopped       bool
}

func startQuotaFlusher(cfg settings.QuotasConfig) {
	interval := cfg.FlushIntervalSeconds
	if interval <= 0 {
		interval = 10
	}
	maxBuf := cfg.FlushMaxBuffers
	if maxBuf <= 0 {
		maxBuf = 500
	}

	quotaFlusherMu.Lock()
	oldFlusher := quotaFlusher
	quotaFlusher = &quotaCounterFlusher{
		dirtyIDs:      make(map[string]struct{}),
		flushCh:       make(chan struct{}, 1),
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
		flushInterval: time.Duration(interval) * time.Second,
		maxBuffers:    maxBuf,
	}
	flusher := quotaFlusher
	quotaFlusherMu.Unlock()

	if oldFlusher != nil {
		oldFlusher.Stop()
	}
	go flusher.loop()
}

func signalQuotaFlush() {
	flusher := quotaFlusherSnapshot()
	if flusher == nil {
		return
	}
	flusher.mu.Lock()
	count := len(flusher.dirtyIDs)
	flusher.mu.Unlock()
	if count >= flusher.maxBuffers {
		select {
		case flusher.flushCh <- struct{}{}:
		default:
		}
	}
}

func (f *quotaCounterFlusher) markDirty(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped {
		return
	}
	f.dirtyIDs[id] = struct{}{}
}

func (f *quotaCounterFlusher) loop() {
	defer close(f.doneCh)
	ticker := time.NewTicker(f.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-f.stopCh:
			f.flush()
			return
		case <-f.flushCh:
			f.flush()
		case <-ticker.C:
			f.flush()
		}
	}
}

func (f *quotaCounterFlusher) flush() {
	f.mu.Lock()
	if len(f.dirtyIDs) == 0 {
		f.mu.Unlock()
		return
	}
	ids := make([]string, 0, len(f.dirtyIDs))
	for id := range f.dirtyIDs {
		ids = append(ids, id)
	}
	f.dirtyIDs = make(map[string]struct{})
	f.mu.Unlock()

	quotasMux.RLock()
	batch := make([]quota.Counter, 0, len(ids))
	for _, id := range ids {
		if c := quotaCounters[id]; c != nil && c.Dirty {
			batch = append(batch, quota.Counter{
				QuotaID:       id,
				UsedBytes:     c.UsedBytes,
				ReservedBytes: c.ReservedBytes,
			})
		}
	}
	quotasMux.RUnlock()

	if len(batch) == 0 || sqlDb == nil {
		return
	}
	if err := sqlDb.BulkUpsertQuotaCounters(batch); err != nil {
		logger.Warningf("quota counter flush failed: %v", err)
		quotasMux.Lock()
		for _, c := range batch {
			if mem := quotaCounters[c.QuotaID]; mem != nil {
				mem.Dirty = true
			}
			f.markDirty(c.QuotaID)
		}
		quotasMux.Unlock()
		return
	}

	quotasMux.Lock()
	for _, c := range batch {
		if mem := quotaCounters[c.QuotaID]; mem != nil {
			if mem.UsedBytes == c.UsedBytes && mem.ReservedBytes == c.ReservedBytes {
				mem.Dirty = false
			} else {
				markQuotaCounterDirty(c.QuotaID)
			}
		}
	}
	quotasMux.Unlock()
}

func (f *quotaCounterFlusher) Stop() {
	f.mu.Lock()
	if f.stopped {
		f.mu.Unlock()
		return
	}
	f.stopped = true
	f.mu.Unlock()
	close(f.stopCh)
	<-f.doneCh
}

// OnUserScopeQuotaChanged ensures counter exists when scope quota is enabled.
func OnUserScopeQuotaChanged(sq *users.ScopeQuota) error {
	if sq == nil || sq.LimitBytes <= 0 {
		return nil
	}
	if sq.ID == "" {
		sq.ID = uuid.New().String()
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()
	return ensureQuotaCounterMemLocked(sq.ID)
}

// OnUserScopeQuotaRemoved deletes counter for a removed or disabled scope quota.
func OnUserScopeQuotaRemoved(quotaID string) error {
	if quotaID == "" {
		return nil
	}
	quotasMux.Lock()
	defer quotasMux.Unlock()
	delete(quotaCounters, quotaID)
	delete(pendingIndexDelta, quotaID)
	return sqlDb.DeleteQuotaCounter(quotaID)
}
