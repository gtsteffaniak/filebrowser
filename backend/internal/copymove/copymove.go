// Package copymove is the unified copy/move/rename admission and finalization
// engine shared by the REST resource handler and WebDAV. It owns, in one place:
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

	// FromIndexPath/ToIndexPath are the lexical scoped index paths.
	FromIndexPath string
	ToIndexPath   string
	// FromRealPath/ToRealPath are the resolved real filesystem paths.
	FromRealPath string
	ToRealPath   string

	IsSrcDir bool
	// Overwrite is true when the destination exists and will be replaced,
	// earning replacement credit against destination quotas. False for
	// auto-rename (versioned destination) and fresh destinations.
	Overwrite bool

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
	// admission, used as the Finalize fallback if re-measurement fails.
	admittedLogical int64
	admittedIndexed int64

	// DebitSource is true when a successful move must free accounted usage
	// on the source side (the item leaves an accounted quota root).
	DebitSource bool
}


// Admit runs the full admission policy for req: descendant matrix first (a
// refusal must not reserve quota or measure anything), then quota sizing and
// reservation with per-meter overwrite credit.
func Admit(req *Request) (*Admission, error) {
	if err := checkDescendants(req); err != nil {
		return nil, err
	}
	adm := &Admission{Req: *req, reservedDeltas: map[string]int64{}, reservedMeters: map[string]string{}}
	if req.Principal == nil {
		return adm, nil
	}

	adm.DebitSource = req.Action != "copy" && state.CopyMoveNeedsSourceDebit(
		req.Principal, req.FromSourceName, req.FromSourcePath, req.FromIndexPath, req.ToIndexPath, req.Action,
	)

	applicable := state.HasApplicableQuotas(req.Principal, req.ToSourcePath, req.ToIndexPath, req.ShareHash, req.ShareLimitBytes)
	if !applicable && !adm.DebitSource {
		return adm, nil
	}

	// Per-meter overwrite credit from the destination as it exists now.
	if req.Overwrite {
		logical, indexed := measureDestinationCredit(req)
		adm.creditLogical, adm.creditIndexed = logical, indexed
	}

	// Source sizing: when a destination meter would gain bytes, measure the
	// filesystem for exact per-meter sizes — the index rollup holds one
	// block-rounded value and cannot stand in for logical bytes on accounted
	// meters (this is the WebDAV preflight's sizing rule, now unified).
	// Cross-source moves always need sizing (M3). When no meter gains bytes,
	// the rollup (or zero) suffices because every delta nets to zero.
	// Measurement failure fails closed.
	var itemLogical, itemIndexed int64
	if state.CopyMoveNeedsDestinationCharge(req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath, req.FromIndexPath, req.ToIndexPath, req.Action, req.ShareHash, req.ShareLimitBytes) {
		logical, indexed, err := measureItem(req.FromRealPath, req.IsSrcDir, useLogicalSizeFor(req.FromSourceName))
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

// checkDescendants evaluates the four-axis matrix: source and destination ×
// lexical and resolved.
//   - copy: denied-for-user on both source and destination (M5).
//   - move/rename: denied-for-user on source always (M7); any-rules-exist on
//     source cross-source only (rules cannot follow); denied-for-user on
//     destination when the destination exists (M6).
func checkDescendants(req *Request) error {
	srcIdx := indexing.GetIndex(req.FromSourceName)
	dstIdx := indexing.GetIndex(req.ToSourceName)
	if srcIdx == nil || dstIdx == nil {
		return ErrDescendantDenied
	}

	if req.Action == "copy" {
		if state.DescendantDeniedForUser(req.FromSourcePath, srcIdx, req.FromIndexPath, req.FromRealPath, req.IsSrcDir, req.PermUsername) {
			return ErrDescendantDenied
		}
		if state.DescendantDeniedForUser(req.ToSourcePath, dstIdx, req.ToIndexPath, req.ToRealPath, req.IsSrcDir, req.PermUsername) {
			return ErrDescendantDenied
		}
		return nil
	}

	// move / rename
	if state.DescendantDeniedForUser(req.FromSourcePath, srcIdx, req.FromIndexPath, req.FromRealPath, req.IsSrcDir, req.PermUsername) {
		return ErrDescendantDenied
	}
	if req.FromSourceName != req.ToSourceName {
		if state.DescendantRulesUnderFolder(req.FromSourcePath, srcIdx, req.FromIndexPath, req.FromRealPath, req.IsSrcDir) {
			return ErrDescendantDenied
		}
	}
	if destinationExists(req.ToRealPath) {
		if state.DescendantDeniedForUser(req.ToSourcePath, dstIdx, req.ToIndexPath, req.ToRealPath, req.IsSrcDir, req.PermUsername) {
			return ErrDescendantDenied
		}
	}
	return nil
}

func destinationExists(realPath string) bool {
	_, err := os.Lstat(realPath)
	return err == nil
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

// Finalize reconciles a successful execution with quota and access state:
// re-measure the destination and commit actuals (M9), apply deltas for
// meters that held no reservation, free the source leg, relocate access
// rules under both path representations (M10), and reconcile share rows.
// The filesystem operation has already happened; failures here are logged
// and returned, never treated as operation failures.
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
	// Re-measure only when quota reconciliation can change: a held
	// reservation, a due source debit, or a meter that gains bytes (the
	// credit-netted admit whose item grew). In-root renames and quota-free
	// operations never walk the tree.
	needsMeasure := adm.Reserved || adm.DebitSource
	if !needsMeasure && req.Principal != nil {
		needsMeasure = state.CopyMoveNeedsDestinationCharge(req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath, req.FromIndexPath, req.ToIndexPath, req.Action, req.ShareHash, req.ShareLimitBytes)
	}
	if needsMeasure {
		if logical, indexed, err := measureItem(req.ToRealPath, req.IsSrcDir, useLogicalSizeFor(req.ToSourceName)); err == nil {
			actualLogical, actualIndexed = logical, indexed
		} else {
			logger.Warningf("copymove finalize: re-measure failed for %s, committing admitted sizes: %v", req.ToRealPath, err)
		}
	}

	netLogical := actualLogical - adm.creditLogical
	if netLogical < 0 {
		netLogical = 0
	}
	netIndexed := actualIndexed - adm.creditIndexed
	if netIndexed < 0 {
		netIndexed = 0
	}

	if req.Principal != nil {
		note(finalizeQuota(adm, netLogical, netIndexed))
	}

	// Source-leg debit with the re-measured (actual) size.
	if adm.DebitSource {
		note(state.ApplyCopyMoveSourceDebit(req.Principal, req.FromSourceName, req.FromSourcePath, req.FromIndexPath, req.ToIndexPath, req.Action, req.ShareHash, actualLogical))
	}

	if req.Action != "copy" {
		note(relocateRules(req))
		note(reconcileShares(req))
	}
	return firstErr
}

// finalizeQuota commits actuals against the admission reservation and
// applies deltas for applicable meters that held no reservation (the
// credit-netted admit whose item grew during execution).
func finalizeQuota(adm *Admission, netLogical, netIndexed int64) error {
	req := &adm.Req
	var firstErr error

	if adm.Reserved {
		if err := quota.CommitCopyMoveActual(req.SessionID, netLogical, netIndexed); err != nil {
			logger.Warningf("copymove finalize: commit-actual failed, retrying: %v", err)
			if retryErr := quota.CommitCopyMoveActual(req.SessionID, netLogical, netIndexed); retryErr != nil {
				firstErr = retryErr
			}
		}
		adm.Reserved = false
	}

	// Meters with no admission reservation: rebuild checks from actuals and
	// apply only the ones admission did not hold. In-root moves rebuild to
	// nothing (the delta logic exempts them), so this cannot double-charge.
	actualLogical := netLogical + adm.creditLogical
	actualIndexed := netIndexed + adm.creditIndexed
	checks := state.BuildCopyMoveReserveChecks(
		req.Principal, req.FromSourceName, req.ToSourceName, req.ToSourcePath,
		req.FromIndexPath, req.ToIndexPath, req.Action,
		actualLogical, actualIndexed, adm.creditLogical, adm.creditIndexed,
		req.ShareHash, req.ShareLimitBytes,
	)
	accounted := map[string]int64{}
	indexed := map[string]int64{}
	for _, chk := range checks {
		if chk.DeltaBytes <= 0 {
			if _, held := adm.reservedDeltas[chk.QuotaID]; held {
				// Reserved at admission but rebuild nets to <= 0 (item shrank
				// below its credit); commit-actual already credited it back.
				continue
			}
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
	if err := state.ApplyQuotaCounterDeltas(accounted); err != nil && firstErr == nil {
		firstErr = err
	}
	state.AddPendingIndexDeltas(indexed)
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
	lexicalOld := utils.IndexPathFromNormalized(req.FromIndexPath, req.IsSrcDir)
	lexicalNew := utils.IndexPathFromNormalized(req.ToIndexPath, req.IsSrcDir)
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
