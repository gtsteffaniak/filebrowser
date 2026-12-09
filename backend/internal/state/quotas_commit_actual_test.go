package state

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
)

// TestCommitQuotaActual charges the measured actual instead of the reserved
// bytes (M9): growth between admission and execution lands on the counter,
// shrinkage credits back, and index meters take the indexed actual.
func TestCommitQuotaActual(t *testing.T) {
	oldReservations, oldCounters, oldPending := reservationsBySession, quotaCounters, pendingIndexDelta
	initQuotaMaps()
	t.Cleanup(func() {
		quotasMux.Lock()
		reservationsBySession, quotaCounters, pendingIndexDelta = oldReservations, oldCounters, oldPending
		quotasMux.Unlock()
	})

	accountedID := "folder-acc"
	indexID := "folder-idx"
	quotaCounters[accountedID] = &quotaCounterMem{UsedBytes: 10}
	quotaCounters[indexID] = &quotaCounterMem{UsedBytes: 10}

	checks := []QuotaReserveCheck{
		{QuotaID: accountedID, Kind: "folder", Meter: quota.MeterAccounted, LimitBytes: 1000, UsedBytes: 10, DeltaBytes: 100},
		{QuotaID: indexID, Kind: "folder", Meter: quota.MeterIndexSize, LimitBytes: 1000, UsedBytes: 10, DeltaBytes: 100},
	}
	if err := ReserveQuota("s1", checks); err != nil {
		t.Fatalf("reserve: %v", err)
	}

	// Item grew from 100 (admitted) to 150 logical / 140 indexed during execution.
	if err := CommitQuotaActual("s1", 150, 140); err != nil {
		t.Fatalf("commit actual: %v", err)
	}
	if got := quotaCounters[accountedID].UsedBytes; got != 160 {
		t.Fatalf("accounted used=%d want 160 (10 + actual 150, not reserved 100)", got)
	}
	if got := quotaCounters[accountedID].ReservedBytes; got != 0 {
		t.Fatalf("accounted reserved=%d want 0 after commit", got)
	}
	if got := pendingIndexDelta[indexID]; got != 140 {
		t.Fatalf("index pending delta=%d want 140", got)
	}
	if _, held := reservationsBySession["s1"]; held {
		t.Fatal("reservation should be released after commit-actual")
	}

	// Shrinkage: reserved 100, actual 30 credits back to 30, never negative.
	quotaCounters[accountedID] = &quotaCounterMem{UsedBytes: 10}
	if err := ReserveQuota("s2", []QuotaReserveCheck{checks[0]}); err != nil {
		t.Fatalf("reserve s2: %v", err)
	}
	if err := CommitQuotaActual("s2", 30, 0); err != nil {
		t.Fatalf("commit actual shrink: %v", err)
	}
	if got := quotaCounters[accountedID].UsedBytes; got != 40 {
		t.Fatalf("accounted used=%d want 40 (10 + actual 30)", got)
	}

	// Negative actuals clamp to zero.
	if err := ReserveQuota("s3", []QuotaReserveCheck{checks[0]}); err != nil {
		t.Fatalf("reserve s3: %v", err)
	}
	if err := CommitQuotaActual("s3", -50, -50); err != nil {
		t.Fatalf("commit actual negative: %v", err)
	}
	if got := quotaCounters[accountedID].UsedBytes; got != 40 {
		t.Fatalf("accounted used=%d want 40 (negative clamped)", got)
	}
}

// TestApplyQuotaDeltas covers the Finalize missing-reservation appliers (M9):
// accounted counter deltas clamp at zero; index deltas land in the overlay.
func TestApplyQuotaDeltas(t *testing.T) {
	oldReservations, oldCounters, oldPending := reservationsBySession, quotaCounters, pendingIndexDelta
	initQuotaMaps()
	t.Cleanup(func() {
		quotasMux.Lock()
		reservationsBySession, quotaCounters, pendingIndexDelta = oldReservations, oldCounters, oldPending
		quotasMux.Unlock()
	})

	quotaCounters["acc"] = &quotaCounterMem{UsedBytes: 25}
	if err := ApplyQuotaCounterDeltas(map[string]int64{"acc": 75}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := quotaCounters["acc"].UsedBytes; got != 100 {
		t.Fatalf("used=%d want 100", got)
	}
	if err := ApplyQuotaCounterDeltas(map[string]int64{"acc": -500}); err != nil {
		t.Fatalf("apply negative: %v", err)
	}
	if got := quotaCounters["acc"].UsedBytes; got != 0 {
		t.Fatalf("used=%d want clamped 0", got)
	}

	AddPendingIndexDeltas(map[string]int64{"idx": 42})
	if got := pendingIndexDelta["idx"]; got != 42 {
		t.Fatalf("pending=%d want 42", got)
	}
}
