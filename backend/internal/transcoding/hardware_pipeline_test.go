package transcoding

import (
	"context"
	"errors"
	"testing"
	"time"
)

// preparedTestEngine simulates the real engine's separation of planning and
// hardware validation. It prefers a fallback on the initial encode.
type preparedTestEngine struct {
	*FakeEngine
	validationCalls int
	validationErr   error
	onValidate      func()
}

func (e *preparedTestEngine) preparePlans(ctx context.Context, path string, profile Profile) ([]hlsPlan, error) {
	primary, err := e.BuildPlan(ctx, path, profile)
	if err != nil {
		return nil, err
	}
	primary.pipelineProbeRequired = true
	fallback := primary
	fallback.cacheFingerprint += "-fallback"
	return []hlsPlan{primary, fallback}, nil
}

func (e *preparedTestEngine) validatePlans(_ context.Context, _ string, plans []hlsPlan) (hlsPlan, error) {
	e.validationCalls++
	if e.onValidate != nil {
		e.onValidate()
	}
	if e.validationErr != nil {
		return hlsPlan{}, e.validationErr
	}
	plan := plans[1]
	plan.pipelineProbeRequired = false
	return plan, nil
}

func TestManagerPreparedPlansReuseLiveGenerationBeforeProbe(t *testing.T) {
	engine := &preparedTestEngine{FakeEngine: NewFakeEngine()}
	mgr, _ := newTestManager(t, engine)
	in := testInput(t, "first", "/shared.mp4")
	first := mustStart(t, mgr, in)
	waitForStarts(t, engine.FakeEngine, 1)

	// A further validation would fail admission. The covering fallback
	// generation must be attached without calling validation at all.
	engine.validationErr = ErrPipelineProbeBusy
	in.Username = "second"
	in.ClientID = "second"
	second := mustStart(t, mgr, in)
	if engine.validationCalls != 1 {
		t.Fatalf("validation calls = %d, want 1", engine.validationCalls)
	}
	if engine.StartCount() != 1 || producerFor(t, mgr, first.ID) != producerFor(t, mgr, second.ID) {
		t.Fatal("second viewer did not attach to existing producer")
	}
}

func TestManagerPreparedPlansReuseCompletedGenerationBeforeProbe(t *testing.T) {
	engine := &preparedTestEngine{FakeEngine: NewFakeEngine(), validationErr: ErrPipelineProbeBusy}
	mgr, store := newTestManager(t, engine)
	in := testInput(t, "viewer", "/cached.mp4")
	plans, err := engine.preparePlans(context.Background(), in.RealPath, in.Profile)
	if err != nil {
		t.Fatal(err)
	}
	dir := store.JobDir(plans[1].cacheFingerprint, "gen-completed")
	writeProducedRange(t, dir, 0, 3, true)
	info := mustStart(t, mgr, in)
	if info.State != StateCompleted || engine.validationCalls != 0 || engine.StartCount() != 0 {
		t.Fatal("covering completed generation should not require any encode lease")
	}
}

func TestManagerPreparedPlansRechecksAfterProbeTimeout(t *testing.T) {
	engine := &preparedTestEngine{FakeEngine: NewFakeEngine(), validationErr: ErrPipelineProbeBusy}
	mgr, store := newTestManager(t, engine)
	in := testInput(t, "viewer", "/concurrent.mp4")
	plans, err := engine.preparePlans(context.Background(), in.RealPath, in.Profile)
	if err != nil {
		t.Fatal(err)
	}
	engine.onValidate = func() {
		writeProducedRange(t, store.JobDir(plans[1].cacheFingerprint, "gen-completed"), 0, 3, true)
	}
	info := mustStart(t, mgr, in)
	if info.State != StateCompleted || engine.validationCalls != 1 || engine.StartCount() != 0 {
		t.Fatal("generation completed during validation was not reused")
	}
}

func TestManagerPreparedPlansBusyReleasesAdmission(t *testing.T) {
	engine := &preparedTestEngine{FakeEngine: NewFakeEngine(), validationErr: ErrPipelineProbeBusy}
	mgr, _ := newTestManager(t, engine)
	in := testInput(t, "viewer", "/uncached.mp4")
	if _, err := mgr.Start(context.Background(), in); !errors.Is(err, ErrPipelineProbeBusy) {
		t.Fatalf("expected transient validation error, got %v", err)
	}
	if snapshot := mgr.Snapshot(in.Username, false, 1); snapshot.UserActive != 0 || snapshot.GlobalActive != 0 {
		t.Fatal("failed validation leaked session admission")
	}
	engine.validationErr = nil
	mustStart(t, mgr, in)
	waitForStarts(t, engine.FakeEngine, 1)
}

func TestPipelineValidationTimeoutStopsFallback(t *testing.T) {
	probeCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	busy := pipelineProbeError(probeCtx, "starting probe", errors.New("encode slot unavailable"))
	if !errors.Is(busy, ErrPipelineProbeBusy) {
		t.Fatalf("admission timeout not classified as transient: %v", busy)
	}
	plans := []hlsPlan{{pipelineProbeRequired: true}, {pipelineProbeRequired: true}}
	calls := 0
	_, err := validatePreparedPlans(context.Background(), "test", plans, func(hlsPlan) error {
		calls++
		return busy
	})
	if !errors.Is(err, ErrPipelineProbeBusy) || calls != 1 {
		t.Fatalf("resource timeout must not cycle through candidates: calls=%d err=%v", calls, err)
	}
}

func TestPipelineValidationFallsBackOnIncompatible(t *testing.T) {
	plans := []hlsPlan{
		{pipelineProbeRequired: true, cacheFingerprint: "primary"},
		{pipelineProbeRequired: true, cacheFingerprint: "fallback"},
	}
	calls := 0
	plan, err := validatePreparedPlans(context.Background(), "test", plans, func(hlsPlan) error {
		calls++
		if calls == 1 {
			return errors.New("unsupported hardware pipeline")
		}
		return nil
	})
	if err != nil || calls != 2 || plan.cacheFingerprint != "fallback" || plan.pipelineProbeRequired {
		t.Fatalf("valid fallback not selected: calls=%d err=%v", calls, err)
	}
}
