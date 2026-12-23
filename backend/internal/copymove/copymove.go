// Package copymove is the unified copy/move/rename admission and finalization
// engine. The REST resource handler is the current adapter; the WebDAV
// legacy quota path migrates onto this engine as a follow-up (PR-3b). It
// owns, in one place:
//
//   - the recursive-operation descendant matrix (source/destination ×
//     lexical/resolved access-rule checks),
//   - quota sizing, per-meter overwrite credit, and reservation,
//   - commit-time re-measurement so bytes that changed between admission and
//     execution are charged to reality (M9),
//   - source-leg debit for accounted quotas a move leaves behind,
//   - dual lexical+resolved access-rule relocation on rename (M10),
//   - share-row reconciliation after a move.
//
// Adapters (REST, WebDAV) resolve protocol-specific paths, build a Request,
// call Admit, execute with their own executor, then call Finalize (success)
// or Abort (failure). Adapters must not re-implement admission policy.
package copymove

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	quotadb "github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/go-logger/logger"
)

// ErrDescendantDenied is returned by Admit when an access rule denies the
// acting user a path inside the source or destination tree (or, for
// cross-source moves, when any rule exists under the source).
var ErrDescendantDenied = errors.New("access denied to a path inside the folder")

// Request describes one copy/move/rename operation for engine admission.
// Path fields come in pairs: lexical (scoped) index paths as the caller sees
// them, and resolved real filesystem paths. Both representations are checked
// because an alias symlink makes them differ and a deny stored under either
// representation must be honored.
type Request struct {
	// Principal is the quota principal (share owner for share operations).
	Principal *users.User
	// PermUsername is the user access rules are evaluated against.
	PermUsername string
	// Action is "copy", "move", or "rename".
	Action string

	FromSourceName string
	ToSourceName   string
	// FromSourcePath/ToSourcePath are the physical source roots (index.Path).
	FromSourcePath string
	ToSourcePath   string

	// FromIndexPath/ToIndexPath are the index paths quota accounting uses.
	FromIndexPath string
	ToIndexPath   string
	// FromLexicalIndexPath/ToLexicalIndexPath are the scoped index paths as
	// the caller named them. They default to the index paths above; WebDAV
	// resolves quota paths through the filesystem while access rules are
	// stored under the lexical paths the user asked for, so both axes must
	// be checked/relocated when they differ.
	FromLexicalIndexPath string
	ToLexicalIndexPath   string
	// FromRealPath/ToRealPath are the resolved real filesystem paths.
	FromRealPath string
	ToRealPath   string

	IsSrcDir bool
	// Overwrite is true when the destination exists and will be replaced,
	// earning replacement credit against destination quotas. False for
	// auto-rename (versioned destination) and fresh destinations.
	Overwrite bool

	// FollowSourceSymlinks tells the engine the executor copies through
	// symlinks (the WebDAV library opens children with os.Open semantics,
	// following links) rather than recreating links (REST's CopyFile does
	// the latter). When true, source sizing follows nested symlink entries
	// — scope-contained and cycle-safe — so admission reserves for the
	// referent bytes the executor will actually write. It never applies to
	// the overwrite-credit measure: the destination's own tree is removed
	// as entries, not followed.
	FollowSourceSymlinks bool
	// SourceBytes is the size to charge for an item that cannot be measured
	// where it is, such as a relative symlink in the trash, whose target only
	// resolves from its original folder. When set, neither admission nor
	// Finalize measures the item.
	SourceBytes *int64
	// FromScopeRealPath and ToScopeRealPath optionally narrow symlink
	// containment during follow-mode sizing to the acting user's real scope
	// root rather than the entire source root. When empty they default to
	// FromSourcePath / ToSourcePath.
	FromScopeRealPath string
	ToScopeRealPath   string

	ShareHash       string
	ShareLimitBytes int64
	SessionID       string
}

// Admission is the outcome of a successful Admit: a held quota reservation
// plus everything Finalize needs to reconcile reality against it.
type Admission struct {
	Req Request

	// Reserved is true when a quota reservation is held for Req.SessionID.
	Reserved bool
	// reservedDeltas maps quota ID to the bytes reserved at admission.
	reservedDeltas map[string]int64
	// reservedMeters maps quota ID to its effective meter.
	reservedMeters map[string]string

	// creditLogical/creditIndexed are the per-meter replacement credits
	// applied at admission; Finalize nets them out of the re-measure.
	creditLogical int64
	creditIndexed int64
	// admittedLogical/admittedIndexed are the item sizes measured at
	// admission. Finalize debits the source leg with admittedLogical (the
	// size this move transferred, measured before execution) so a concurrent
	// overwrite of the destination cannot corrupt the debit; destination
	// charging still uses the post-execution re-measure (M9).
	admittedLogical int64
	admittedIndexed int64

	// measuredLogical/measuredIndexed cache the destination re-measure from
	// the first Finalize attempt that succeeded in measuring. A retry after
	// a partial quota failure (commit succeeded, rebuild failed) must reuse
	// these actuals: rebuilding from the admitted sizes would silently drop
	// a growth adjustment and return success. hasMeasured is false until a
	// re-measure succeeds; measure failures are never cached.
	measuredLogical int64
	measuredIndexed int64
	hasMeasured     bool

	// DebitSource is true when a successful move must free accounted usage
	// on the source side (the item leaves an accounted quota root).
	DebitSource bool
	// debitApplied records that the source-leg debit has been applied, so a
	// retried Finalize (after a failed re-measure) never debits twice.
	debitApplied bool
	// quotaCommitted records that the destination reservation has been
	// committed at actuals, so a retried Finalize skips straight to the
	// remaining legs instead of re-committing (the session is gone).
	quotaCommitted bool
	// rebuildApplied records that the no-reservation signed deltas have
	// been applied, so a retried Finalize does not apply them twice.
	rebuildApplied bool

	// creditExact is false when the overwrite credit applied at admission
	// is a conservative estimate rather than an exact measure (the
	// destination exceeded the admission measure bound, so logical credit
	// fell back to zero; or a symlink leaf, where the block-rounded index
	// rollup stands in for logical bytes). ReconcileFailed must not net a
	// failure measure against an inexact credit — a no-mutation failure
	// would double-count the destination — so it falls back to plain
	// Abort. Fresh destinations (no credit) are exact by definition.
	creditExact bool

	// nestedDeltas caches the per-quota subtree deltas for accounted
	// folder quotas rooted at-or-below the destination, measured on the
	// first Finalize/ReconcileFailed attempt that succeeds, so a retry
	// after a partial quota failure never re-walks. nestedApplied records
	// that they have been applied exactly once.
	nestedBaselines map[string]int64
	nestedRoots     map[string]string // quota ID -> quota-root index path
	nestedDeltas    map[string]int64
	nestedApplied   bool

	// DestRequestPath and DestIndexPath identify the destination this
	// admission owns, for executors that delete an overwritten destination
	// before moving/copying (the WebDAV library's RemoveAll + Rename). The
	// adapter keys its delete-accounting skip on these paths only, so the
	// destination bytes credited at admission are not subtracted twice.
	DestRequestPath string
	DestIndexPath   string
}

// Admit runs the full admission policy for req: descendant matrix first (a
// refusal must not reserve quota or measure anything), then quota sizing and
// reservation with per-meter overwrite credit.
func Admit(req *Request) (*Admission, error) {
	if err := checkDescendants(req); err != nil {
		return nil, err
	}
	adm := &Admission{Req: *req, reservedDeltas: map[string]int64{}, reservedMeters: map[string]string{}, creditExact: true, nestedBaselines: map[string]int64{}, nestedRoots: map[string]string{}}
	if req.Principal == nil {
		return adm, nil
	}

	adm.DebitSource = req.Action != "copy" && state.CopyMoveNeedsSourceDebit(
		req.Principal, req.FromSourceName, req.FromSourcePath, req.ToSourceName, req.FromIndexPath, req.ToIndexPath, req.Action,
	)

	// Nested accounted quotas at-or-below the destination (C4) make the
	// operation applicable even when no covering quota exists:
	// HasApplicableQuotas only spans covering meters.
	nestedRoots := state.NestedDestinationQuotas(req.Principal, req.ToSourceName, req.ToSourcePath, req.ToIndexPath)
	applicable := state.HasApplicableQuotas(req.Principal, req.ToSourcePath, req.ToIndexPath, req.ShareHash, req.ShareLimitBytes)
	if !applicable && !adm.DebitSource && len(nestedRoots) == 0 {
		return adm, nil
	}

	// Per-meter overwrite credit from the destination as it exists now.
	if req.Overwrite {
		logical, indexed, exact := measureDestinationCredit(req)
		adm.creditLogical, adm.creditIndexed = logical, indexed
		adm.creditExact = exact
	}

	// Source sizing: when a destination meter would gain bytes, or when a
	// source debit is due, measure the filesystem for exact sizes — the index
	// rollup holds one block-rounded value and cannot stand in for logical
	// bytes on accounted meters (this is the WebDAV preflight's sizing rule,
	// now unified). The source measure also fails closed here: admission
	// refusing before any destination is deleted is what keeps an
	// unmeasurable source leg from losing an overwritten destination.
	// Cross-source moves always need sizing (M3). The debit leg needs the
	// admitted measure even when the destination charges nothing: Finalize
	// debits that size, never a post-execution destination re-measure a
	// concurrent overwrite could corrupt. When neither applies, the rollup
	// (or zero) suffices because every delta nets to zero. Measurement
	// failure fails closed.
	//
	// INDEXED sizing uses the DESTINATION index's policy: the reservation
	// will be charged against the destination index meters, whose
	// UseLogicalSize setting decides whether indexed bytes are logical or
	// block-rounded. Measuring with the source's policy under-reserves an
	// allocated-size destination index from a logical-size source.
	var itemLogical, itemIndexed int64
	if adm.DebitSource || state.CopyMoveNeedsDestinationCharge(req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath, req.FromIndexPath, req.ToIndexPath, req.Action, req.ShareHash, req.ShareLimitBytes) {
		// An executor that copies through symlinks (FollowSourceSymlinks)
		// writes referent bytes for nested links; size those so admission
		// reserves for what will land (C3). Moves keep entry sizing — they
		// relocate entries, and the debit leg must match the index rollup
		// that accounted the source entries. The follow measure is bounded
		// by the same entry limit, scope-contained, and cycle-safe.
		var logical, indexed int64
		var err error
		if req.SourceBytes != nil {
			if *req.SourceBytes < 0 {
				return nil, quota.UsageUnknownError("invalid item size for quota check")
			}
			logical, indexed = *req.SourceBytes, *req.SourceBytes
		} else if req.FollowSourceSymlinks && req.IsSrcDir {
			bound := req.FromScopeRealPath
			if bound == "" {
				bound = req.FromSourcePath
			}
			logical, indexed, err = measureItemFollow(req.FromRealPath, useLogicalSizeFor(req.ToSourceName), maxMeasureEntries, bound)
		} else {
			logical, indexed, err = measureItem(req.FromRealPath, req.IsSrcDir, useLogicalSizeFor(req.ToSourceName), maxMeasureEntries)
		}
		if err != nil {
			return nil, err
		}
		itemLogical, itemIndexed = logical, indexed
	} else if rollup, ok := state.IndexedPathBytes(req.FromSourceName, req.FromIndexPath, req.IsSrcDir); ok {
		itemLogical, itemIndexed = rollup, rollup
	}
	adm.admittedLogical, adm.admittedIndexed = itemLogical, itemIndexed

	checks := state.BuildCopyMoveReserveChecks(
		req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath,
		req.FromIndexPath, req.ToIndexPath, req.Action,
		itemLogical, itemIndexed, adm.creditLogical, adm.creditIndexed,
		req.ShareHash, req.ShareLimitBytes,
	)
	// Nested destination quotas (C4): accounted folder quotas rooted at or
	// below the destination are not covered by the checks above, which only
	// span quotas covering ToIndexPath. Reserve the whole item against
	// each (an upper bound: only the subtree under the quota root actually
	// lands in that quota, and Finalize/ReconcileFailed commit the measured
	// subtree actual), so a tight subfolder limit refuses admission instead
	// of being bypassed. Index meters are excluded: their usage derives
	// from the index rollup, which reconciles on its own. Skipped entirely
	// for in-root moves whose source already sits under the same quota
	// root — the bytes are already counted there, and the whole-item
	// reserve would double-count them.
	//
	// The reserve amount is the item's post-credit size measured the same
	// way the covering checks saw it: when the covering-charge gate left
	// itemLogical at the rollup (or zero), fall back to the rollup.
	// nestedRoots was computed above (it also widens the applicability gate).
	heldIDs := map[string]bool{}
	for _, chk := range checks {
		heldIDs[chk.QuotaID] = true
	}
	itemBytes := itemLogical
	if itemBytes <= 0 {
		if rollup, ok := state.IndexedPathBytes(req.FromSourceName, req.FromIndexPath, req.IsSrcDir); ok {
			itemBytes = rollup
		}
	}
	if len(nestedRoots) > 0 {
		// An overwrite replaces the destination subtree: the bytes that
		// will newly land under a nested root are the item minus the part
		// of the credit that sat under that root (baseline below).
		for _, root := range nestedRoots {
			if heldIDs[root.ID] {
				continue
			}
			// Record every nested root for settle BEFORE the exemption
			// below: with a full-subtree baseline, the settle net
			// (subtree_now − baseline) stays correct for exempt roots
			// too — it reduces to −(replaced destination bytes).
			baseline, bExact := nestedBaseline(req, root.Path)
			if !bExact {
				adm.creditExact = false
			}
			adm.nestedBaselines[root.ID] = baseline
			adm.nestedRoots[root.ID] = root.Path
			// In-root move whose source already sits under this quota
			// root: the bytes are already counted there, so reserving
			// again would double-count. A move from elsewhere in the
			// root lands new bytes under the subfolder quota and must
			// reserve. (Covering quotas get the same exemption via
			// copyMoveItemDelta.)
			if req.FromSourceName == req.ToSourceName && req.Action != "copy" {
				if _, covered := relUnderRoot(req.FromIndexPath, root.Path); covered {
					continue
				}
			}
			delta := itemBytes
			if req.Overwrite {
				delta = itemBytes - baseline
				if delta < 0 {
					delta = 0
				}
			}
			if delta <= 0 {
				continue
			}
			used, _ := state.GetQuotaCounterSnapshot(root.ID)
			checks = append(checks, state.QuotaReserveCheck{
				QuotaID:    root.ID,
				Kind:       "folder",
				Meter:      quotadb.MeterAccounted,
				LimitBytes: root.LimitBytes,
				UsedBytes:  used,
				DeltaBytes: delta,
			})
		}
	}
	if err := quota.ReserveChecks(req.SessionID, checks); err != nil {
		return nil, err
	}
	for _, chk := range checks {
		if chk.DeltaBytes > 0 {
			adm.reservedDeltas[chk.QuotaID] = chk.DeltaBytes
			adm.reservedMeters[chk.QuotaID] = chk.Meter
		}
	}
	adm.Reserved = len(adm.reservedDeltas) > 0
	return adm, nil
}

// nestedBaseline measures the FULL pre-operation subtree under a nested
// quota root (not just the destination's portion). The settle net
// (subtree_now − baseline) is then correct in every shape: for an
// overwrite the root sits inside the destination so the full subtree IS
// the replaced portion; for an in-root move whose source sits under the
// same root, the baseline includes the source bytes, so the net reduces
// to −(replaced destination bytes) — the item's bytes were already
// counted under the root and must not be charged again. exact is false
// when the subtree walk fails (exceeded bound or read error), so
// ReconcileFailed falls back to Abort rather than netting against zero.
func nestedBaseline(req *Request, quotaIndexPath string) (int64, bool) {
	rel, ok := relUnderRoot(quotaIndexPath, req.ToIndexPath)
	if !ok {
		return 0, true
	}
	target := req.ToRealPath
	if rel != "" {
		target = target + string(os.PathSeparator) + filepath.FromSlash(rel)
	}
	l, _, err := measureDestination(target, useLogicalSizeFor(req.ToSourceName))
	if err != nil {
		return 0, false
	}
	return l, true
}

func normalizeIndexPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

// relUnderRoot returns the slash-separated path of root below parent
// ("" when equal), or false when root is not at-or-below parent.
// Normalizes trailing slashes (MakeIndexPath emits "/dst/" for directories)
// and handles "/" root cleanly.
func relUnderRoot(root, parent string) (string, bool) {
	root = normalizeIndexPath(root)
	parent = normalizeIndexPath(parent)
	if root == parent {
		return "", true
	}
	if parent == "/" {
		return strings.TrimPrefix(root, "/"), true
	}
	prefix := parent + "/"
	if strings.HasPrefix(root, prefix) {
		return root[len(prefix):], true
	}
	return "", false
}

// checkDescendants evaluates the four-axis matrix: source and destination ×
// lexical and resolved.
//   - copy: denied-for-user on both source and destination (M5).
//   - move/rename: denied-for-user on source always (M7); any-rules-exist on
//     source cross-source only (rules cannot follow); denied-for-user on
//     destination when the destination exists (M6).
//
// The lexical path is the scoped index path as the caller named it; the
// index path is the resolved one. When the caller did not set lexical paths
// (REST), DescendantDeniedForUser derives the resolved path from the real
// path itself, so the lexical argument is the index path.
func checkDescendants(req *Request) error {
	srcIdx := indexing.GetIndex(req.FromSourceName)
	dstIdx := indexing.GetIndex(req.ToSourceName)
	if srcIdx == nil || dstIdx == nil {
		return ErrDescendantDenied
	}

	fromLexical := req.FromLexicalIndexPath
	if fromLexical == "" {
		fromLexical = req.FromIndexPath
	}
	toLexical := req.ToLexicalIndexPath
	if toLexical == "" {
		toLexical = req.ToIndexPath
	}

	if req.Action == "copy" {
		if state.DescendantDeniedForUser(req.FromSourcePath, srcIdx, fromLexical, req.FromRealPath, req.IsSrcDir, req.PermUsername) {
			return ErrDescendantDenied
		}
		if state.DescendantDeniedForUser(req.ToSourcePath, dstIdx, toLexical, req.ToRealPath, req.IsSrcDir, req.PermUsername) {
			return ErrDescendantDenied
		}
		return nil
	}

	// move / rename
	if state.DescendantDeniedForUser(req.FromSourcePath, srcIdx, fromLexical, req.FromRealPath, req.IsSrcDir, req.PermUsername) {
		return ErrDescendantDenied
	}
	if req.FromSourceName != req.ToSourceName {
		if state.DescendantRulesUnderFolder(req.FromSourcePath, srcIdx, fromLexical, req.FromRealPath, req.IsSrcDir) {
			return ErrDescendantDenied
		}
	}
	if destinationExists(req.ToRealPath) {
		if state.DescendantDeniedForUser(req.ToSourcePath, dstIdx, toLexical, req.ToRealPath, req.IsSrcDir, req.PermUsername) {
			return ErrDescendantDenied
		}
	}
	return nil
}

func destinationExists(realPath string) bool {
	_, err := os.Lstat(realPath)
	return err == nil
}

// TracksNestedQuota reports whether this admission recorded the given
// quota ID as a nested destination quota (C4): its counter is settled by
// the engine's per-quota subtree nets at Finalize/ReconcileFailed, so
// adapter delete accounting must not also reset it (Round 4 C5 — a reset
// plus the baseline net would double-relieve the replaced bytes).
func (adm *Admission) TracksNestedQuota(quotaID string) bool {
	if adm == nil {
		return false
	}
	_, ok := adm.nestedRoots[quotaID]
	return ok
}

// Abort releases the admission's quota reservation without committing. Call
// it when execution failed (or will not run). Safe on a nil Admission.
func Abort(adm *Admission) {
	if adm == nil || !adm.Reserved {
		return
	}
	quota.ReleaseCopyMove(adm.Req.SessionID)
	adm.Reserved = false
}

// ReconcileFailed is the terminal counterpart to Abort for operations that
// MAY have mutated destination disk state before failing (a partial COPY
// left bytes behind; a failed overwrite MOVE deleted the destination before
// its rename step failed). It measures the destination as it now stands and
// settles only the quota legs (CommitCopyMoveActual against the reservation
// plus the no-reservation signed rebuild) — source debit, rule relocation,
// and share reconciliation are skipped: execution failed, so source state
// and rules/shares must not move.
//
// Uniformly correct across failure points: failed-before-mutation measures
// the pre-existing tree (net zero against the credit); failed mid-copy
// charges the retained partial bytes; failed overwrite after the delete
// measures zero and the signed net releases the credited destination.
// Adapters discard the admission afterward. Like Finalize it is retryable
// (a failed measure retains the reservation; completed legs are tracked), so
// callers should retry once. Safe on a nil Admission.
func ReconcileFailed(adm *Admission) error {
	if adm == nil {
		return nil
	}
	req := &adm.Req

	// Inexact credit (Round 4 C2): the logical credit fell back to zero or
	// the block-rounded rollup when the destination exceeded the admission
	// measure bound or was a symlink leaf. Netting a failure measure
	// against it would charge the pre-existing destination on a
	// no-mutation failure. Fall back to plain Abort semantics — the
	// counters keep the destination's pre-existing bytes, and any partial
	// mutation is left uncharged (fail-closed for the counter, at the cost
	// of the partial bytes; a retry of the whole operation re-admits).
	// Fresh destinations are exact by definition and never reach here.
	if !adm.creditExact {
		Abort(adm)
		return nil
	}

	// Nothing held and no rebuild obligation: plain Abort semantics, and
	// crucially no destination walk. The needsMeasure gate mirrors
	// Finalize's: a held reservation, or a meter that can gain bytes.
	needsMeasure := adm.Reserved || len(adm.nestedRoots) > 0
	if !needsMeasure && req.Principal != nil {
		needsMeasure = state.CopyMoveNeedsDestinationCharge(req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath, req.FromIndexPath, req.ToIndexPath, req.Action, req.ShareHash, req.ShareLimitBytes)
	}
	if !needsMeasure {
		Abort(adm)
		return nil
	}

	actualLogical, actualIndexed := adm.admittedLogical, adm.admittedIndexed
	if adm.hasMeasured {
		actualLogical, actualIndexed = adm.measuredLogical, adm.measuredIndexed
	}
	if !adm.quotaCommitted && !adm.hasMeasured {
		logical, indexed, err := measureDestination(req.ToRealPath, useLogicalSizeFor(req.ToSourceName))
		if err != nil {
			// Retain the reservation: the caller can retry once the
			// transient failure clears, same contract as Finalize.
			logger.Warningf("copymove reconcile-failed: destination measure failed, retaining reservation for retry: %v", err)
			return err
		}
		actualLogical, actualIndexed = logical, indexed
		adm.measuredLogical, adm.measuredIndexed, adm.hasMeasured = logical, indexed, true
	}

	netLogical := actualLogical - adm.creditLogical
	netIndexed := actualIndexed - adm.creditIndexed

	if req.Principal != nil {
		perQuota, nErr := adm.nestedNets()
		if nErr != nil {
			return nErr
		}
		if err := finalizeQuota(adm, netLogical, netIndexed, perQuota, true); err != nil {
			if retryErr := finalizeQuota(adm, netLogical, netIndexed, perQuota, true); retryErr != nil {
				return retryErr
			}
		}
	} else {
		Abort(adm)
	}
	return nil
}

// nestedNets measures, per nested destination quota, the subtree now
// standing under the quota root minus the admission baseline, caching the
// result for retries. Nil when no nested quotas were recorded. A measure
// failure propagates so the caller retains the reservation (same retry
// contract as the destination re-measure).
func (adm *Admission) nestedNets() (map[string]int64, error) {
	if adm.nestedDeltas != nil {
		return adm.nestedDeltas, nil
	}
	if len(adm.nestedRoots) == 0 {
		return nil, nil
	}
	req := &adm.Req
	nets := make(map[string]int64, len(adm.nestedRoots))
	for id, rootPath := range adm.nestedRoots {
		rel, ok := relUnderRoot(rootPath, req.ToIndexPath)
		if !ok {
			nets[id] = 0
			continue
		}
		target := req.ToRealPath
		if rel != "" {
			target = target + string(os.PathSeparator) + filepath.FromSlash(rel)
		}
		logical, _, err := measureDestination(target, useLogicalSizeFor(req.ToSourceName))
		if err != nil {
			return nil, err
		}
		nets[id] = logical - adm.nestedBaselines[id]
	}
	adm.nestedDeltas = nets
	return nets, nil
}

// measureDestination sizes the destination as it stands after a failed
// execution. An absent destination is a valid actual of zero (the overwrite
// delete already ran). The item kind comes from Lstat so a partial tree of
// the other kind (a failed overwrite replaced a file with a directory, or
// vice versa) still measures what is actually there instead of failing on a
// kind mismatch; a symlink leaf is measured as the link's own size — the
// failure happened before the library's RemoveAll removed it. Genuine walk
// errors propagate so the caller retains the reservation.
func measureDestination(realPath string, useLogicalSize bool) (logical int64, indexed int64, err error) {
	st, lerr := os.Lstat(realPath)
	if lerr != nil {
		if os.IsNotExist(lerr) {
			return 0, 0, nil
		}
		return 0, 0, quota.UsageUnknownError("destination size unavailable for quota check")
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return st.Size(), indexing.FileDiskUsage(st, realPath, useLogicalSize), nil
	}
	// Measure by the kind actually on disk, not reqIsDir: a failed overwrite
	// can leave the other kind behind (a file where the item was a
	// directory, or a partial directory where it was a file).
	return measureItem(realPath, st.IsDir(), useLogicalSize, maxFinalizeMeasureEntries)
}

// Finalize reconciles a successful execution with quota and access state:
// re-measure the destination and commit actuals (M9), apply deltas for
// meters that held no reservation, free the source leg, relocate access
// rules under both path representations (M10), and reconcile share rows.
// The filesystem operation has already happened; failures here are never
// treated as operation failures.
//
// Finalize is RETRYABLE: if the destination re-measure or the actuals commit
// fails, the reservation stays held, the error is returned, and a second
// Finalize call performs only the outstanding legs (completed legs are
// tracked on the Admission). Callers should retry once before logging.
func Finalize(adm *Admission) error {
	if adm == nil {
		return nil
	}
	req := &adm.Req
	var firstErr error
	note := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	actualLogical, actualIndexed := adm.admittedLogical, adm.admittedIndexed
	if adm.hasMeasured {
		actualLogical, actualIndexed = adm.measuredLogical, adm.measuredIndexed
	}
	// Re-measure only when quota reconciliation can change: a held
	// reservation, or a meter that gains bytes (the credit-netted admit
	// whose item grew). In-root renames and quota-free operations never
	// walk the tree. The source debit leg does NOT re-measure — it debits
	// the admission measure (see below).
	needsMeasure := adm.Reserved || len(adm.nestedRoots) > 0
	if !needsMeasure && req.Principal != nil {
		needsMeasure = state.CopyMoveNeedsDestinationCharge(req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath, req.FromIndexPath, req.ToIndexPath, req.Action, req.ShareHash, req.ShareLimitBytes)
	}
	measureErr := error(nil)
	if needsMeasure && !adm.quotaCommitted && !adm.hasMeasured {
		var logical, indexed int64
		var err error
		if req.SourceBytes != nil {
			logical, indexed = *req.SourceBytes, *req.SourceBytes
		} else if req.FollowSourceSymlinks && req.IsSrcDir {
			// The executor materialized referents for nested links; size
			// the destination the same way admission sized the source.
			bound := req.ToScopeRealPath
			if bound == "" {
				bound = req.ToSourcePath
			}
			logical, indexed, err = measureItemFollow(req.ToRealPath, useLogicalSizeFor(req.ToSourceName), maxFinalizeMeasureEntries, bound)
		} else {
			logical, indexed, err = measureItem(req.ToRealPath, req.IsSrcDir, useLogicalSizeFor(req.ToSourceName), maxFinalizeMeasureEntries)
		}
		if err != nil {
			measureErr = err
			logger.Warningf("copymove finalize: destination re-measure failed, retaining reservation for retry: %v", err)
		} else {
			actualLogical, actualIndexed = logical, indexed
			// Cache before finalizeQuota runs: if the commit succeeds but a
			// later leg fails, the retry reuses these actuals instead of
			// rebuilding from admitted sizes (which would lose growth).
			adm.measuredLogical, adm.measuredIndexed, adm.hasMeasured = logical, indexed, true
		}
	}

	// Signed nets: an item that shrank below its replacement credit must
	// decrease the destination counter. Clamping here previously lost the
	// negative adjustment (the counter kept the full credit).
	//
	// Known limitation (accepted): two concurrent operations targeting the
	// same destination from separate requests can each commit their own
	// measured actuals, so the accounted counter may drift from the
	// destination's true size. It fails closed (overcounts). We deliberately
	// do not serialize operations or loop re-measuring to chase an exact
	// counter under concurrent mutation.
	netLogical := actualLogical - adm.creditLogical
	netIndexed := actualIndexed - adm.creditIndexed

	if req.Principal != nil && measureErr == nil {
		perQuota, nErr := adm.nestedNets()
		if nErr != nil {
			note(nErr)
		} else {
			note(finalizeQuota(adm, netLogical, netIndexed, perQuota, false))
		}
	}

	// Source-leg debit with the admission-measured size: that is the size this
	// move transferred, taken before execution, so a concurrent overwrite of
	// the destination landing between execution and Finalize cannot corrupt it
	// (the destination re-measure above is only for destination charging, M9).
	if adm.DebitSource && !adm.debitApplied {
		if err := state.ApplyCopyMoveSourceDebit(req.Principal, req.FromSourceName, req.FromSourcePath, req.ToSourceName, req.FromIndexPath, req.ToIndexPath, req.Action, req.ShareHash, adm.admittedLogical); err != nil {
			note(err)
		} else {
			adm.debitApplied = true
		}
	}

	if req.Action != "copy" {
		note(relocateRules(req))
		note(reconcileShares(req))
	}
	// A failed re-measure is the headline error: the reservation is retained
	// (adm.Reserved stays true, quotaCommitted stays false) so the caller
	// can retry Finalize once the transient failure clears. The debit and
	// rule/share legs above are safe on retry via their applied flags.
	if measureErr != nil && firstErr == nil {
		firstErr = measureErr
	}
	return firstErr
}

// finalizeQuota commits actuals against the admission reservation and
// applies signed deltas for applicable meters that held no reservation (the
// credit-netted admit whose item grew or shrank during execution). On commit
// failure the reservation is RETAINED (adm.Reserved stays true) and the
// rebuild legs are skipped, so a retried Finalize cannot double-apply.
//
// perQuota carries measured subtree nets (actual minus admission baseline)
// for accounted folder quotas rooted at-or-below the destination (C4):
// reserved ones commit at their override instead of the whole-item net;
// unreserved ones apply as signed deltas below. failure selects the
// failure-shaped rebuild builder (no in-root exemption — the source never
// moved, C1).
func finalizeQuota(adm *Admission, netLogical, netIndexed int64, perQuota map[string]int64, failure bool) error {
	req := &adm.Req
	var firstErr error

	commit := func() error {
		if len(perQuota) > 0 {
			return quota.CommitCopyMoveActualPerQuota(req.SessionID, netLogical, netIndexed, perQuota)
		}
		return quota.CommitCopyMoveActual(req.SessionID, netLogical, netIndexed)
	}

	if adm.Reserved && !adm.quotaCommitted {
		if err := commit(); err != nil {
			logger.Warningf("copymove finalize: commit-actual failed, retrying: %v", err)
			if retryErr := commit(); retryErr != nil {
				// Retain the reservation: CommitQuotaActual initializes all
				// counters before mutating, so the session is intact and a
				// later Finalize retry commits exactly once.
				return retryErr
			}
		}
		adm.Reserved = false
		adm.quotaCommitted = true
	}

	// Nested quotas that held no reservation (baseline met the item at
	// admission, so nothing was reserved) still settle their measured
	// subtree delta. Independent guard: a retry after the commit leg must
	// not re-apply, and a failure here leaves the commit intact.
	if !adm.nestedApplied && len(perQuota) > 0 {
		unreserved := map[string]int64{}
		for id, delta := range perQuota {
			if _, held := adm.reservedDeltas[id]; !held && delta != 0 {
				unreserved[id] = delta
			}
		}
		if err := state.ApplyQuotaCounterDeltas(unreserved); err != nil {
			return err
		}
		adm.nestedApplied = true
	}

	// Meters with no admission reservation: rebuild signed checks from
	// actuals and apply only the ones admission did not hold. Signed, so a
	// shrink below the credit decreases the counter. In-root moves rebuild
	// to zero (the signed builder exempts them), so this cannot
	// double-charge. Guarded by rebuildApplied: a retried Finalize after a
	// later-leg failure must not apply these deltas a second time.
	if adm.rebuildApplied {
		return firstErr
	}
	actualLogical := netLogical + adm.creditLogical
	actualIndexed := netIndexed + adm.creditIndexed
	var checks []state.QuotaReserveCheck
	if failure {
		checks = state.BuildCopyMoveFailureSignedChecks(
			req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath,
			req.FromIndexPath, req.ToIndexPath, req.Action,
			actualLogical, actualIndexed, adm.creditLogical, adm.creditIndexed,
			req.ShareHash, req.ShareLimitBytes,
		)
	} else {
		checks = state.BuildCopyMoveSignedChecks(
			req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath,
			req.FromIndexPath, req.ToIndexPath, req.Action,
			actualLogical, actualIndexed, adm.creditLogical, adm.creditIndexed,
			req.ShareHash, req.ShareLimitBytes,
		)
	}
	accounted := map[string]int64{}
	indexed := map[string]int64{}
	for _, chk := range checks {
		if chk.DeltaBytes == 0 {
			continue
		}
		if _, held := adm.reservedDeltas[chk.QuotaID]; held {
			continue // committed actual above
		}
		if chk.Meter == quotadb.MeterAccounted || chk.Kind == "share" {
			accounted[chk.QuotaID] = chk.DeltaBytes
		} else {
			indexed[chk.QuotaID] = chk.DeltaBytes
		}
	}
	if err := state.ApplyQuotaCounterDeltas(accounted); err != nil {
		// Do not touch the index overlay: rebuildApplied stays false, and
		// applying the index batch here would double-add it on retry.
		return err
	}
	state.AddPendingIndexDeltas(indexed)
	adm.rebuildApplied = true
	return firstErr
}

// relocateRules rewrites access rules from the old path to the new path for
// BOTH the lexical and resolved representations when they differ (M10).
// Same-source only: rules live per source and cannot follow a cross-source
// move (admission refuses those when rules exist under the source).
func relocateRules(req *Request) error {
	if req.FromSourcePath != req.ToSourcePath {
		return nil
	}
	srcIdx := indexing.GetIndex(req.FromSourceName)
	dstIdx := indexing.GetIndex(req.ToSourceName)
	if srcIdx == nil || dstIdx == nil {
		return nil
	}
	fromLexical := req.FromLexicalIndexPath
	if fromLexical == "" {
		fromLexical = req.FromIndexPath
	}
	toLexical := req.ToLexicalIndexPath
	if toLexical == "" {
		toLexical = req.ToIndexPath
	}
	lexicalOld := utils.IndexPathFromNormalized(fromLexical, req.IsSrcDir)
	lexicalNew := utils.IndexPathFromNormalized(toLexical, req.IsSrcDir)
	resolvedOld := srcIdx.MakeIndexPath(req.FromRealPath, req.IsSrcDir)
	resolvedNew := dstIdx.MakeIndexPath(req.ToRealPath, req.IsSrcDir)

	var firstErr error
	seen := map[string]bool{}
	for _, pair := range [][2]utils.IndexPath{{lexicalOld, lexicalNew}, {resolvedOld, resolvedNew}} {
		key := pair[0].String() + "->" + pair[1].String()
		if seen[key] {
			continue
		}
		seen[key] = true
		if pair[0].String() == pair[1].String() {
			continue
		}
		if _, err := state.UpdateAccessRulesOnMove(req.FromSourcePath, pair[0], pair[1]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// reconcileShares rewrites authoritative share paths after a move, mirroring
// the REST handler's previous behavior (resolved index paths).
func reconcileShares(req *Request) error {
	srcIdx := indexing.GetIndex(req.FromSourceName)
	dstIdx := indexing.GetIndex(req.ToSourceName)
	if srcIdx == nil || dstIdx == nil {
		return nil
	}
	_, err := state.UpdateSharesForMovedResource(
		srcIdx.Path,
		srcIdx.MakeIndexPath(req.FromRealPath, req.IsSrcDir).String(),
		dstIdx.Path,
		dstIdx.MakeIndexPath(req.ToRealPath, req.IsSrcDir).String(),
	)
	return err
}

func useLogicalSizeFor(sourceName string) bool {
	idx := indexing.GetIndex(sourceName)
	return idx == nil || idx.Config.UseLogicalSize
}
