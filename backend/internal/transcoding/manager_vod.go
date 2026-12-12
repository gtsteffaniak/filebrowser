package transcoding

import (
	"context"
	"io"
	"os"
	"sync"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/go-logger/logger"
)

// leasedSegmentFile wraps an opened VOD segment so Close() also releases the
// HLSVODSession serve-path lease once the handler finishes copying.
type leasedSegmentFile struct {
	*os.File
	release func()
	once    sync.Once
}

func (f *leasedSegmentFile) Close() error {
	var err error
	f.once.Do(func() {
		err = f.File.Close()
		if f.release != nil {
			f.release()
		}
	})
	return err
}

func vodJobRunning(p *producer) bool {
	return p != nil && p.job != nil && p.job.Running()
}

// vodCopyCSVRequired limits the current job's live CSV readiness check to
// segments that job can write. Completed segments outside its range belong
// to previous jobs and are not listed in this CSV.
func vodCopyCSVRequired(p *producer, index int) bool {
	if p == nil {
		return false
	}
	if p.jobStarting || p.vodRestartIndex >= 0 {
		return true
	}
	if !vodJobRunning(p) {
		return false
	}
	if bounds, ok := p.job.(interface {
		StartIndex() int
		StopIndex() int
	}); ok {
		start, stop := bounds.StartIndex(), bounds.StopIndex()
		return index >= start && (stop <= start || index < stop)
	}
	// An engine without job bounds cannot safely exempt any segment.
	return true
}

// vodJobView snapshots the producer for DecideHLSVODSegmentAction.
// EncodeHead mirrors go-ffmpeg's session: the first not-yet-ready index at or
// after the job start.
func vodJobView(p *producer) ffmpeg.HLSVODJobView {
	if p == nil {
		return ffmpeg.HLSVODJobView{}
	}
	return ffmpeg.HLSVODJobView{
		Running:    vodJobRunning(p) || p.jobStarting || p.vodRestartIndex >= 0,
		StartIndex: p.startIndex,
		EncodeHead: p.encodeHead,
	}
}

// vodDemandState survives individual HTTP requests. An accepted newer seek
// permanently removes the authority of older requests to reposition the job.
type vodDemandState struct {
	lastRestart uint64
	active      int
}

type vodSegmentDemand struct {
	ctx      context.Context
	state    *vodDemandState
	clientID string
	order    uint64
	index    int
}

// Caller holds Manager.mu. Only registered client IDs get independent state;
// anonymous/native HLS requests use the sole live lease, or a legacy bucket.
func beginVODDemandLocked(ctx context.Context, sess *playbackSession, clientID string, index int) *vodSegmentDemand {
	if clientID != "" {
		clientID = normalizeClientID(clientID)
	}
	if _, ok := sess.clients[clientID]; (!ok && sess.vodDemands[clientID] == nil) || clientID == "" {
		clientID = ""
		for id, lease := range sess.clients {
			if time.Since(lease.seen) > reconnectGrace {
				continue
			}
			if clientID != "" {
				clientID = ""
				break
			}
			clientID = id
		}
	}
	if sess.vodDemands == nil {
		sess.vodDemands = make(map[string]*vodDemandState)
	}
	state := sess.vodDemands[clientID]
	if state == nil {
		state = &vodDemandState{}
		sess.vodDemands[clientID] = state
	}
	state.active++
	sess.vodDemandSequence++
	return &vodSegmentDemand{ctx: ctx, state: state, clientID: clientID, order: sess.vodDemandSequence, index: index}
}

// endVODDemandLocked releases the request's reference to its ordering state.
// A temporarily disconnected client must keep the same state on reconnect
// while an older HTTP request is still in flight. Caller holds Manager.mu.
func endVODDemandLocked(sess *playbackSession, demand *vodSegmentDemand) {
	demand.state.active--
	if _, live := sess.clients[demand.clientID]; !live && demand.state.active == 0 &&
		sess.vodDemands[demand.clientID] == demand.state {
		delete(sess.vodDemands, demand.clientID)
	}
}

// openVODSegment waits for the segment the way go-ffmpeg's HLSVODSession does:
// serve a publishable fragment, wait while the request sits within the forward
// gap of the encode head, and reposition the producer when it is behind the
// job start or too far ahead. The returned file holds a serve-path lease on
// the segment so an in-flight read survives a producer rewrite; callers must
// Close it.
func (m *Manager) openVODSegment(ctx context.Context, sess *playbackSession, jobDir string, segIndex int, demand *vodSegmentDemand) (io.ReadCloser, error) {
	if segIndex < 0 || segIndex >= sess.plan.vodList.Count() {
		return nil, ErrInvalidSegment
	}
	session := sess.vodSession
	segPath := ffmpeg.HLSVODSegmentPath(jobDir, segIndex)
	explicitCopy := planUsesExplicitCopy(sess.plan)
	cfg := vodDecisionConfig(sess.plan)
	waitStart := time.Now()
	waited := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m.mu.Lock()
		p := m.producers[sess.info.ID]
		// Snapshot under the lock: the producer goroutine refreshes encodeHead
		// and swaps job while a request is in flight.
		view := vodJobView(p)
		launchingCopy := explicitCopy && p != nil && p.jobStarting
		var f *os.File
		var ready bool
		var err error
		if explicitCopy {
			// Don't trust a previous job's CSV while a new job is installing.
			// Hold m.mu across the range check and open so a new launch can't
			// change which job owns this index between the two operations.
			if !launchingCopy {
				f, ready, err = ffmpeg.HLSVODOpenReadyExplicitCopySegment(jobDir, segIndex, vodCopyCSVRequired(p, segIndex))
			}
			m.mu.Unlock()
		} else {
			m.mu.Unlock()
			f, ready, err = ffmpeg.HLSVODOpenReadySegment(segPath)
		}
		if err != nil {
			return nil, err
		}
		if ready && f != nil {
			if waited {
				logger.Debugf("transcode segment served after wait session=%s seg=%d elapsed=%s",
					sess.info.ID, segIndex, time.Since(waitStart).Round(time.Millisecond))
			}
			if session == nil {
				return f, nil
			}
			session.AcquireServePath(segPath)
			return &leasedSegmentFile{
				File:    f,
				release: func() { session.ReleaseServePath(segPath) },
			}, nil
		}
		if f != nil {
			f.Close()
		}

		if p == nil && !ready && segIndex < sess.startIndex {
			return nil, ErrNeedsRestart
		}

		action := ffmpeg.DecideHLSVODSegmentAction(cfg, view, segIndex, false)
		if launchingCopy {
			action = ffmpeg.HLSVODActionWait
		}
		mayWake := true
		if action == ffmpeg.HLSVODActionRestart {
			// Producers leave m.producers once their job finishes or fails, so
			// nil means no producer can reposition; seek-back before the
			// generation start needs a fresh session at that playhead.
			if p == nil {
				if segIndex < sess.startIndex {
					return nil, ErrNeedsRestart
				}
				return nil, ErrNotReady
			}
			logger.Debugf("transcode segment wait restart session=%s seg=%d head=%d jobStart=%d running=%v",
				sess.info.ID, segIndex, view.EncodeHead, view.StartIndex, view.Running)
			mayWake = m.signalVODRestart(sess, p, segIndex, demand)
		} else if p == nil {
			// Wait action only makes sense while a producer can still write.
			return nil, ErrNotReady
		}
		if p != nil && mayWake {
			// Demand for an unproduced segment wakes a producer suspended by
			// all-paused playback; it relaunches at the encode head or the
			// reposition signalled above.
			m.mu.Lock()
			m.resumeProducerLocked(p)
			m.mu.Unlock()
		}
		waited = true
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(vodSegmentPollInterval * time.Millisecond):
		}
	}
}

// signalVODRestart repositions the producer to segIndex and cancels the running
// job; runProducerJob picks the pending restart up at its next job launch.
// Stale segments at or after segIndex are cleared by the new job so a rewrite
// cannot serve stale output. The restart is deferred while another attached
// session's playhead sits inside the job's servable window and the job still
// has reposition cooldown left — repositioning sooner would pull the encode
// out from under them before it produced anything there.
// A false return means the request is obsolete: it may still read a cached
// fragment, but must not reposition or wake the producer.
func (m *Manager) signalVODRestart(sess *playbackSession, p *producer, segIndex int, demand *vodSegmentDemand) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.producers[sess.info.ID] != p || demand.ctx.Err() != nil || demand.order < demand.state.lastRestart {
		return false
	}
	if ffmpeg.DecideHLSVODSegmentAction(vodDecisionConfig(sess.plan), vodJobView(p), segIndex, false) != ffmpeg.HLSVODActionRestart {
		return true
	}
	if planUsesExplicitCopy(sess.plan) {
		if p.jobStarting {
			return true
		}
		// The requested fragment may have become ready since the poll.
		if ready, err := ffmpeg.HLSVODExplicitCopySegmentReady(sess.jobDir, segIndex, vodCopyCSVRequired(p, segIndex)); err == nil && ready {
			return true
		}
	} else if m.vodSegmentReadyLocked(p, segIndex) {
		return true
	}
	// Different clients retain independent demand. Do not cancel their
	// freshly repositioned job before it can produce the requested fragment.
	// The HTTP context bounds this protection even if the encoder stalls.
	if previous := p.restartDemand; previous != nil && previous.state != demand.state &&
		previous.ctx.Err() == nil && !m.vodSegmentReadyLocked(p, previous.index) {
		return true
	}
	if m.vodRestartBlockedLocked(sess, p) {
		return true
	}
	demand.state.lastRestart = demand.order
	p.restartDemand = demand
	p.vodRestartIndex = segIndex
	p.startIndex = segIndex
	p.startSec = vodPlaylistStartSec(sess.plan, segIndex)
	p.clearSegmentsOnStart = true
	p.encodeHead = segIndex
	if p.job != nil {
		p.job.Cancel()
	}
	m.resumeProducerLocked(p)
	return true
}

func (m *Manager) refreshVODEncodeHead(p *producer, jobDir string, plan hlsPlan) {
	if p == nil {
		return
	}
	// Encode head only advances over ready segments and is reset to startIndex
	// on reposition, so the scan resumes where it left off instead of
	// re-parsing every produced segment each tick.
	head := p.startIndex
	if p.encodeHead > head {
		head = p.encodeHead
	}
	explicitCopy := planUsesExplicitCopy(plan)
	for head < plan.vodList.Count() {
		var ready bool
		var err error
		if explicitCopy {
			ready, err = ffmpeg.HLSVODExplicitCopySegmentReady(jobDir, head, vodCopyCSVRequired(p, head))
		} else {
			ready, err = ffmpeg.HLSVODSegmentReady(ffmpeg.HLSVODSegmentPath(jobDir, head))
		}
		if err != nil || !ready {
			break
		}
		head++
	}
	p.encodeHead = head
}

// firstMissingSegmentBeforeIndex returns the smallest index in [0, before) that
// is not publishable on disk, or -1 when that prefix is complete.
func (m *Manager) firstMissingSegmentBeforeIndex(jobDir string, plan hlsPlan, before int) int {
	if before <= 0 {
		return -1
	}
	explicitCopy := planUsesExplicitCopy(plan)
	for i := 0; i < before && i < plan.vodList.Count(); i++ {
		var ready bool
		var err error
		if explicitCopy {
			ready, err = ffmpeg.HLSVODExplicitCopySegmentReady(jobDir, i, false)
		} else {
			ready, err = ffmpeg.HLSVODSegmentReady(ffmpeg.HLSVODSegmentPath(jobDir, i))
		}
		if err != nil || !ready {
			return i
		}
	}
	return -1
}

// firstVODHole returns the first missing segment that sits after a produced
// one, or -1 when the produced range is contiguous through the end. A
// generation that began mid-file has no hole: its range simply starts later.
func (m *Manager) firstVODHole(jobDir string, plan hlsPlan) int {
	explicitCopy := planUsesExplicitCopy(plan)
	seen := false
	for i := 0; i < plan.vodList.Count(); i++ {
		var ready bool
		var err error
		if explicitCopy {
			ready, err = ffmpeg.HLSVODExplicitCopySegmentReady(jobDir, i, false)
		} else {
			ready, err = ffmpeg.HLSVODSegmentReady(ffmpeg.HLSVODSegmentPath(jobDir, i))
		}
		if err == nil && ready {
			seen = true
		} else if seen {
			return i
		}
	}
	return -1
}

func (m *Manager) writeVODPlaylist(jobDir, body string) error {
	return m.store.WriteServePlaylist(jobDir, body)
}

func (m *Manager) markVODComplete(jobDir string, durationSec float64) {
	_ = m.store.WriteVODComplete(jobDir, durationSec)
}
