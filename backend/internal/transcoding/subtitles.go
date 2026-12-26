package transcoding

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/gomedia"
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

// ReadSubtitleWindow reads cached subtitle intervals independently of native
// or HLS playback. Callers must authorize access to path before invoking it.
func ReadSubtitleWindow(ctx context.Context, path string, index, start int) (string, error) {
	media, err := mediacache.Stat(path)
	if err != nil {
		return "", err
	}
	var containerStart, mediaEnd float64
	svc := ffmpeg.Get()
	if info, ok := subtitleMediaInfo.Get(media.String()); ok {
		_, mediaEnd = ffmpeg.PrepareHLSMediaTimeline(nil, info.Duration, info.StartTime)
		containerStart = info.StartTime
	} else if svc != nil {
		info, probeErr := svc.ProbeMediaStream(ctx, path)
		if probeErr != nil {
			return "", probeErr
		}
		subtitleMediaInfo.Set(media.String(), info)
		_, mediaEnd = ffmpeg.PrepareHLSMediaTimeline(nil, info.Duration, info.StartTime)
		containerStart = info.StartTime
	} else if dur, ok := gomedia.Duration(path, nil); ok && dur > 0 {
		mediaEnd = dur
	}
	if mediaEnd <= 0 {
		// Unknown duration must not force a full-file extraction.
		mediaEnd = float64(start+SubtitleWindowSeconds) + subtitleReadOverlap
	}
	wanted := subtitleInterval{float64(start), min(float64(start+SubtitleWindowSeconds), mediaEnd)}
	return readSubtitleWindow(ctx, media, index, wanted, containerStart, mediaEnd, subtitleWindowExtract)
}

type subtitleWindowExtractor func(context.Context, string, int, float64, float64) (string, error)

func subtitleWindowExtract(ctx context.Context, path string, index int, start, duration float64) (string, error) {
	legacy := func() (string, bool) {
		svc := ffmpeg.Get()
		if svc == nil {
			return "", false
		}
		legacyCtx, cancel := context.WithTimeout(mediacache.WithoutCache(context.WithoutCancel(ctx)), time.Minute)
		defer cancel()
		vtt, extractErr := svc.ExtractSubtitleWindow(legacyCtx, path, index, start, duration)
		return vtt, extractErr == nil
	}
	type extractOut struct {
		vtt string
		ok  bool
	}
	ch := make(chan extractOut, 1)
	go func() {
		vtt, ok := gomedia.ExtractSubtitleWindow(ctx, path, index, start, duration, legacy)
		ch <- extractOut{vtt, ok}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-ch:
		if res.ok {
			return res.vtt, nil
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	svc := ffmpeg.Get()
	if svc == nil {
		return "", fmt.Errorf("ffmpeg service not available")
	}
	return svc.ExtractSubtitleWindow(ctx, path, index, start, duration)
}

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

func readSubtitleWindow(ctx context.Context, media mediacache.Key, index int, wanted subtitleInterval, containerStart, mediaEnd float64, extract subtitleWindowExtractor) (string, error) {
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
		partial := parseSubtitlePiece(content, from)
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

func parseSubtitlePiece(content string, offset float64) []subtitleCue {
	var cues []subtitleCue
	for block := range strings.SplitSeq(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n") {
		loc := subtitleTiming.FindStringSubmatchIndex(block)
		if loc == nil {
			continue
		}
		from := int64(math.Round((subtitleTimestamp(block[loc[2]:loc[3]]) + offset) * 1000))
		to := int64(math.Round((subtitleTimestamp(block[loc[4]:loc[5]]) + offset) * 1000))
		if to <= from {
			continue
		}
		cues = append(cues, subtitleCue{
			start: from,
			end:   to,
			body:  strings.TrimRight(block[loc[6]:], "\n"),
		})
	}
	return cues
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
