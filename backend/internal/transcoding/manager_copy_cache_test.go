package transcoding

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
)

type boundedFakeCopyJob struct {
	*fakeJob
	start, stop int
}

func (j boundedFakeCopyJob) StartIndex() int { return j.start }
func (j boundedFakeCopyJob) StopIndex() int  { return j.stop }

func TestVODCopyCSVScopedToActiveJob(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "seg"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{4, 7, 8, 9} {
		if err := os.WriteFile(ffmpeg.HLSVODSegmentPath(dir, i), fakeVODSegmentPayload(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// No record for 4 or 8: this job is only writing indices 5 through 7.
	if err := os.WriteFile(filepath.Join(dir, ".ffmpeg-vod-segments.csv"), []byte("00005.m4s,0,4\n00006.m4s,4,8\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	job := boundedFakeCopyJob{fakeJob: newFakeJob(), start: 5, stop: 8}
	p := &producer{job: job, startIndex: 5, encodeHead: 7, vodRestartIndex: -1}
	for _, tc := range []struct {
		index int
		want  bool
	}{
		{4, true}, {7, false}, {8, true},
	} {
		f, ready, err := ffmpeg.HLSVODOpenReadyExplicitCopySegment(dir, tc.index, vodCopyCSVRequired(p, tc.index))
		if f != nil {
			f.Close()
		}
		if err != nil || ready != tc.want {
			t.Fatalf("index %d: ready=%v want=%v err=%v", tc.index, ready, tc.want, err)
		}
	}
	p.encodeHead = 8
	plan := hlsPlan{videoCopy: true, vodList: ffmpeg.BuildVODSegmentList(40, 4, 0, nil)}
	(&Manager{}).refreshVODEncodeHead(p, dir, plan)
	if p.encodeHead != 10 {
		t.Fatalf("cached tail not recognized: head=%d want 10", p.encodeHead)
	}
	p.jobStarting = true
	if !vodCopyCSVRequired(p, 4) {
		t.Fatal("job transition must not exempt segments from CSV checks")
	}
}

func TestVODResumeDoesNotBufferWakeForActiveJob(t *testing.T) {
	p := &producer{job: newFakeJob(), resume: make(chan struct{}, 1), vodRestartIndex: -1}
	m := &Manager{}
	m.resumeProducerLocked(p)
	if len(p.resume) != 0 || p.lastDemandAt.IsZero() {
		t.Fatal("active job should record demand without buffering a wake")
	}
	p.suspended = true
	m.resumeProducerLocked(p)
	if len(p.resume) != 1 {
		t.Fatal("suspended job must receive a wake")
	}
}

func TestVODCopyHeartbeatKeepsLookaheadParked(t *testing.T) {
	engine := NewFakeEngine()
	engine.plan.videoCopy = true
	mgr, _ := newTestManager(t, engine)
	in := testInput(t, "copy-heartbeat", "/v.mp4")
	sess := mustStart(t, mgr, in)
	waitForStarts(t, engine, 1)
	waitForProducerVODJobAttached(t, mgr, sess.ID)
	engine.LastJob().Complete()
	waitForProducerParked(t, mgr, sess.ID)
	// Janitor ticks must not turn the placeholder start lease into a pause
	// that makes the next playing heartbeat look like an unpause.
	mgr.expireSessions()

	for i := 0; i < 3; i++ {
		if err := mgr.Heartbeat(in.Username, sess.ID, HeartbeatRequest{ClientID: "c1", Paused: false}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if engine.StartCount() != 1 || !snapshotProducer(t, mgr, sess.ID).suspended {
		t.Fatal("ordinary playing heartbeats restarted a parked copy producer")
	}
	if err := mgr.Heartbeat(in.Username, sess.ID, HeartbeatRequest{ClientID: "c1", Paused: true}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Heartbeat(in.Username, sess.ID, HeartbeatRequest{ClientID: "c1", Paused: false}); err != nil {
		t.Fatal(err)
	}
	waitForStarts(t, engine, 2)
}
