package transcoding

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
	"github.com/gtsteffaniak/go-cache/cache"
)

// SubtitleWindowSeconds is the grid used by the player's incremental requests.
const SubtitleWindowSeconds = 12

// Allow a little overlap between independent reads. The interval describes
// where cue starts are known; a cue can extend beyond either end.
const subtitleReadOverlap = 0.25

type subtitleInterval struct {
	start, end float64
}

type subtitleCue struct {
	start, end int64 // milliseconds on the playback timeline
	body       string
}

type subtitleTrackCache struct {
	covered []subtitleInterval
	cues    map[subtitleCue]struct{}
}

var (
	subtitleTracksMu  sync.Mutex
	subtitleTracks    = cache.NewCache[subtitleTrackCache](time.Hour)
	subtitleMediaInfo = cache.NewCache[ffmpeg.StreamInfo](time.Hour)
	subtitleFlightsMu sync.Mutex
	subtitleFlights   = make(map[string]chan struct{})
)

func rememberSubtitlePiece(key string, covered subtitleInterval, cues []subtitleCue) {
	if covered.end <= covered.start {
		return
	}
	subtitleTracksMu.Lock()
	defer subtitleTracksMu.Unlock()
	track, _ := subtitleTracks.Get(key)
	track.covered = append(track.covered, covered)
	slices.SortFunc(track.covered, func(a, b subtitleInterval) int { return cmp.Compare(a.start, b.start) })
	merged := track.covered[:0]
	for _, piece := range track.covered {
		if len(merged) > 0 && piece.start <= merged[len(merged)-1].end {
			last := &merged[len(merged)-1]
			last.end = max(last.end, piece.end)
		} else {
			merged = append(merged, piece)
		}
	}
	track.covered = merged
	if track.cues == nil {
		track.cues = make(map[subtitleCue]struct{}, len(cues))
	}
	for _, cue := range cues {
		track.cues[cue] = struct{}{}
	}
	subtitleTracks.Set(key, track)
}

func cachedSubtitleInterval(key string, wanted subtitleInterval) ([]subtitleInterval, []subtitleCue) {
	subtitleTracksMu.Lock()
	defer subtitleTracksMu.Unlock()
	track, _ := subtitleTracks.Get(key)
	start := wanted.start
	var gaps []subtitleInterval
	for _, piece := range track.covered {
		if piece.start >= wanted.end || start >= wanted.end {
			break
		}
		if piece.end <= start {
			continue
		}
		if piece.start > start {
			gaps = append(gaps, subtitleInterval{start, piece.start})
		}
		start = piece.end
	}
	if start < wanted.end {
		gaps = append(gaps, subtitleInterval{start, wanted.end})
	}
	if len(gaps) > 0 {
		return gaps, nil
	}
	var cues []subtitleCue
	for cue := range track.cues {
		if float64(cue.end)/1000 > wanted.start && float64(cue.start)/1000 < wanted.end {
			cues = append(cues, cue)
		}
	}
	return nil, cues
}

type subtitleJob struct {
	media   mediacache.Key
	dir     string
	start   float64
	outputs []ffmpeg.VODSubtitleOutput
}

func (m *Manager) prepareSubtitleJobLocked(p *producer, realPath string, start float64) *subtitleJob {
	if p.subtitlesDisabled {
		return nil
	}
	var tracks []int
	now := time.Now()
	for _, session := range m.sessions {
		if session.generation != p.generation {
			continue
		}
		for _, lease := range session.clients {
			if lease.subtitle != nil && now.Sub(lease.seen) <= reconnectGrace && !slices.Contains(tracks, *lease.subtitle) {
				tracks = append(tracks, *lease.subtitle)
			}
		}
	}
	if len(tracks) == 0 {
		return nil
	}
	key, err := mediacache.Stat(realPath)
	if err != nil {
		return nil
	}
	slices.Sort(tracks)
	dir, err := os.MkdirTemp(p.jobDir, ".subtitles-")
	if err != nil {
		return nil
	}
	job := &subtitleJob{media: key, dir: dir, start: start}
	for _, track := range tracks {
		job.outputs = append(job.outputs, ffmpeg.VODSubtitleOutput{
			StreamIndex: track,
			Path:        filepath.Join(dir, fmt.Sprintf("%d.vtt", track)),
		})
	}
	return job
}

func (job *subtitleJob) publish(end float64) {
	for _, output := range job.outputs {
		data, err := os.ReadFile(output.Path)
		if err != nil {
			continue
		}
		cues, _ := parseSubtitlePiece(string(data), 0)
		rememberSubtitlePiece(job.media.Stream(output.StreamIndex), subtitleInterval{job.start, end}, cues)
	}
}

// SelectSubtitle records demand for this playback client. A selection does not
// wake, reposition, or restart the shared AV producer.
func (m *Manager) SelectSubtitle(username, id, client, realPath string, index *int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, err := m.ownedSessionLocked(username, id)
	if err != nil {
		return err
	}
	if realPath != "" && session.realPath != realPath {
		return ErrNotFound
	}
	clientID := normalizeClientID(client)
	lease, ok := session.clients[clientID]
	if !ok {
		return ErrNotFound
	}
	lease.subtitle = index
	session.clients[clientID] = lease
	return nil
}

func (m *Manager) activeSubtitleOutput(username, id string, media mediacache.Key, index int, wanted subtitleInterval) (string, float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, err := m.ownedSessionLocked(username, id)
	if err != nil || session.realPath != media.Path {
		return "", 0
	}
	p := m.producerForGenerationLocked(session.generation)
	if p == nil || p.subtitles == nil || p.subtitles.media != media || p.subtitles.start >= wanted.end {
		return "", 0
	}
	for _, output := range p.subtitles.outputs {
		if output.StreamIndex == index {
			return output.Path, p.subtitles.start
		}
	}
	return "", 0
}

// ReadSubtitleWindow uses a window already produced by HLS when available. If
// a seek or track switch hits an uncovered window, read only that interval.
func (m *Manager) ReadSubtitleWindow(ctx context.Context, username, id, path string, index, start int) (string, error) {
	media, err := mediacache.Stat(path)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	session, err := m.ownedSessionLocked(username, id)
	if err != nil || session.realPath != path {
		m.mu.Unlock()
		return "", ErrNotFound
	}
	containerStart := session.plan.info.StartTime
	mediaEnd := session.plan.mediaDurationSec
	m.mu.Unlock()

	wanted := subtitleInterval{float64(start), min(float64(start+SubtitleWindowSeconds), mediaEnd)}
	output, jobStart := m.activeSubtitleOutput(username, id, media, index, wanted)
	return readSubtitleWindow(ctx, media, index, wanted, containerStart, mediaEnd, output, jobStart, ffmpeg.Get().ExtractSubtitleWindow)
}

// ReadNativeSubtitleWindow reads the same cached intervals without an HLS
// session. Callers must authorize access to path before invoking it.
func ReadNativeSubtitleWindow(ctx context.Context, path string, index, start int) (string, error) {
	media, err := mediacache.Stat(path)
	if err != nil {
		return "", err
	}
	svc := ffmpeg.Get()
	info, ok := subtitleMediaInfo.Get(media.String())
	if !ok {
		info, err = svc.ProbeMediaStream(ctx, path)
		if err != nil {
			return "", err
		}
		subtitleMediaInfo.Set(media.String(), info)
	}
	_, mediaEnd := ffmpeg.PrepareHLSMediaTimeline(nil, info.Duration, info.StartTime)
	if mediaEnd <= 0 {
		// Unknown duration must not force a full-file extraction.
		mediaEnd = float64(start+SubtitleWindowSeconds) + subtitleReadOverlap
	}
	wanted := subtitleInterval{float64(start), min(float64(start+SubtitleWindowSeconds), mediaEnd)}
	return readSubtitleWindow(ctx, media, index, wanted, info.StartTime, mediaEnd, "", 0, svc.ExtractSubtitleWindow)
}

type subtitleWindowExtractor func(context.Context, string, int, float64, float64) (string, error)

// Coalesce identical windows only. A seek to a different window must not
// wait for the previous window's extraction. Waiters can cancel independently
// and recheck the cache after acquiring the slot.
func acquireSubtitleFlight(ctx context.Context, key string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		subtitleFlightsMu.Lock()
		if done := subtitleFlights[key]; done != nil {
			subtitleFlightsMu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-done:
				continue
			}
		}
		done := make(chan struct{})
		subtitleFlights[key] = done
		subtitleFlightsMu.Unlock()
		return func() {
			subtitleFlightsMu.Lock()
			delete(subtitleFlights, key)
			close(done)
			subtitleFlightsMu.Unlock()
		}, nil
	}
}

func renderSubtitleWindow(cues []subtitleCue, wanted subtitleInterval) string {
	cues = slices.DeleteFunc(cues, func(cue subtitleCue) bool {
		return float64(cue.end)/1000 <= wanted.start || float64(cue.start)/1000 >= wanted.end
	})
	return renderSubtitleCues(cues)
}

func readSubtitleWindow(ctx context.Context, media mediacache.Key, index int, wanted subtitleInterval, containerStart, mediaEnd float64, output string, jobStart float64, extract subtitleWindowExtractor) (string, error) {
	if wanted.end <= wanted.start {
		return renderSubtitleCues(nil), nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	key := media.Stream(index)
	gaps, cues := cachedSubtitleInterval(key, wanted)
	if len(gaps) == 0 {
		return renderSubtitleWindow(cues, wanted), nil
	}
	flightKey := fmt.Sprintf("%s:%g:%g", key, wanted.start, wanted.end)
	release, err := acquireSubtitleFlight(ctx, flightKey)
	if err != nil {
		return "", err
	}
	defer release()
	if output != "" {
		if data, err := os.ReadFile(output); err == nil {
			// A later cue proves that FFmpeg passed its start time. Its text
			// may still be in flight, so publish only complete earlier cues.
			partial, watermark := parseSubtitlePiece(string(data), 0)
			if watermark > jobStart && watermark > wanted.start {
				partial = slices.DeleteFunc(partial, func(cue subtitleCue) bool {
					return float64(cue.start)/1000 >= watermark
				})
				rememberSubtitlePiece(key, subtitleInterval{jobStart, watermark}, partial)
			}
		}
	}
	gaps, cues = cachedSubtitleInterval(key, wanted)
	for _, gap := range gaps {
		// Adjacent outputs can contain the same caption. Keep the original
		// times and deduplicate, including cues that span a request boundary.
		from := max(0, gap.start-subtitleReadOverlap)
		to := min(mediaEnd, gap.end+subtitleReadOverlap)
		if err := ctx.Err(); err != nil {
			return "", err
		}
		content, err := extract(ctx, media.Path, index, containerStart+from, to-from)
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		partial, _ := parseSubtitlePiece(content, from)
		rememberSubtitlePiece(key, subtitleInterval{from, to}, partial)
	}
	if len(gaps) > 0 {
		gaps, cues = cachedSubtitleInterval(key, wanted)
		if len(gaps) != 0 {
			return "", fmt.Errorf("subtitle interval not fully cached")
		}
	}
	return renderSubtitleWindow(cues, wanted), nil
}

var subtitleTiming = regexp.MustCompile(`(?m)^([0-9:.]+) --> ([0-9:.]+)([^\n]*)$`)

func subtitleTimestamp(value string) float64 {
	var timestamp float64
	for _, part := range strings.Split(value, ":") {
		number, _ := strconv.ParseFloat(part, 64)
		timestamp = timestamp*60 + number
	}
	return timestamp
}

func formatSubtitleTimestamp(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func parseSubtitlePiece(content string, offset float64) ([]subtitleCue, float64) {
	var cues []subtitleCue
	var watermark float64
	for block := range strings.SplitSeq(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n") {
		loc := subtitleTiming.FindStringSubmatchIndex(block)
		if loc == nil {
			continue
		}
		from := int64(math.Round((subtitleTimestamp(block[loc[2]:loc[3]]) + offset) * 1000))
		to := int64(math.Round((subtitleTimestamp(block[loc[4]:loc[5]]) + offset) * 1000))
		watermark = max(watermark, float64(from)/1000)
		if to <= from {
			continue
		}
		cues = append(cues, subtitleCue{
			start: from,
			end:   to,
			body:  strings.TrimRight(block[loc[6]:], "\n"),
		})
	}
	return cues, watermark
}

func renderSubtitleCues(cues []subtitleCue) string {
	slices.SortFunc(cues, func(a, b subtitleCue) int {
		if order := cmp.Compare(a.start, b.start); order != 0 {
			return order
		}
		if order := cmp.Compare(a.end, b.end); order != 0 {
			return order
		}
		return cmp.Compare(a.body, b.body)
	})
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, cue := range cues {
		fmt.Fprintf(&b, "%s --> %s%s\n\n", formatSubtitleTimestamp(cue.start), formatSubtitleTimestamp(cue.end), cue.body)
	}
	return b.String()
}
