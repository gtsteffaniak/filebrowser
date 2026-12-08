package transcoding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/gomedia"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

// keyframeCacheMaxEntries bounds the in-memory keyframe index cache.
const keyframeCacheMaxEntries = 256

// keyframeBoundedPreflightWindowSec is how much of a file's head the pre-flight
// keyframe probe demuxes. It only needs to be long enough to expose a GOP
// longer than the copy cap (>= 12s), so twice the cap covers a single whole
// GOP plus slack. The full-file probe still runs when the window does not
// already rule stream copy out.
const keyframeBoundedPreflightWindowSec = 24.0

// keyframeDiskCacheVersion invalidates persisted indexes when the probe format
// or the sanity rules around it change.
const keyframeDiskCacheVersion = 3

// keyframeKey identifies a file version; a changed size or mtime misses.
type keyframeKey struct {
	path    string
	size    int64
	modTime int64
}

type keyframeIndex struct {
	times       []float64
	durationSec float64 // verified packet end; zero retains the format duration
}

type keyframeEntry struct {
	mu    sync.Mutex
	ok    bool
	index keyframeIndex
}

// keyframeCache memoizes keyframe probes. The probe demuxes every video packet,
// which takes tens of seconds on a large file over a network share, so
// repeated plan builds (profile switches, restarts) must not repeat it.
// Concurrent callers for the same file wait on one probe. Successful probes are
// also written to disk so a server restart does not re-pay for the same file.
type keyframeCache struct {
	mu      sync.Mutex
	entries map[keyframeKey]*keyframeEntry
}

var defaultKeyframeCache = &keyframeCache{entries: map[keyframeKey]*keyframeEntry{}}

// get returns the keyframe timeline for key from memory, then disk, then
// probe. Concurrent callers for one key wait on a single probe; failures are
// not cached.
func (c *keyframeCache) get(ctx context.Context, key keyframeKey, probe func(context.Context) (keyframeIndex, error)) (keyframeIndex, error) {
	c.mu.Lock()
	e := c.entries[key]
	if e == nil {
		if len(c.entries) >= keyframeCacheMaxEntries {
			for k := range c.entries {
				delete(c.entries, k)
				break
			}
		}
		e = &keyframeEntry{}
		c.entries[key] = e
	}
	c.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ok {
		return e.index, nil
	}
	if index, ok := readKeyframeDiskCache(key); ok {
		e.index, e.ok = index, true
		return index, nil
	}
	index, err := probe(ctx)
	if err != nil {
		return keyframeIndex{}, err
	}
	e.index, e.ok = index, true
	writeKeyframeDiskCache(key, index)
	return index, nil
}

// keyframeDiskStamp is the persisted index plus the file identity it was built
// from. The identity is re-checked on read so a path reused for a different
// file cannot serve a stale timeline.
type keyframeDiskStamp struct {
	Version     int       `json:"version"`
	Size        int64     `json:"size"`
	ModTime     int64     `json:"modTime"`
	Times       []float64 `json:"times"`
	DurationSec float64   `json:"durationSec,omitempty"`
}

// keyframeDiskCacheEnabled reports whether a cache dir is configured. Without
// one the fallback path would be a relative directory next to the process CWD,
// so persistence is skipped rather than polluting the working tree.
func keyframeDiskCacheEnabled() bool {
	return settings.Config.Server.CacheDir != ""
}

// keyframeDiskPath returns the disk cache file for key's path.
func keyframeDiskPath(key keyframeKey) string {
	sum := sha256.Sum256([]byte(key.path))
	name := hex.EncodeToString(sum[:])[:32] + ".json"
	return filepath.Join(settings.TranscodeKeyframeCacheDir(), name)
}

// readKeyframeDiskCache returns the persisted timeline for key when it exists
// and matches the file's size, mtime, and the cache version.
func readKeyframeDiskCache(key keyframeKey) (keyframeIndex, bool) {
	if !keyframeDiskCacheEnabled() {
		return keyframeIndex{}, false
	}
	data, err := os.ReadFile(keyframeDiskPath(key))
	if err != nil {
		return keyframeIndex{}, false
	}
	var stamp keyframeDiskStamp
	if err := json.Unmarshal(data, &stamp); err != nil {
		return keyframeIndex{}, false
	}
	if stamp.Version != keyframeDiskCacheVersion || stamp.Size != key.size || stamp.ModTime != key.modTime {
		return keyframeIndex{}, false
	}
	if len(stamp.Times) == 0 {
		return keyframeIndex{}, false
	}
	return keyframeIndex{times: stamp.Times, durationSec: stamp.DurationSec}, true
}

// writeKeyframeDiskCache persists a timeline for key atomically. Errors are
// ignored; the cache is an optimization.
func writeKeyframeDiskCache(key keyframeKey, index keyframeIndex) {
	if len(index.times) == 0 || !keyframeDiskCacheEnabled() {
		return
	}
	dir := settings.TranscodeKeyframeCacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logger.Debugf("transcode: keyframe cache dir unavailable: %v", err)
		return
	}
	data, err := json.Marshal(keyframeDiskStamp{
		Version:     keyframeDiskCacheVersion,
		Size:        key.size,
		ModTime:     key.modTime,
		Times:       index.times,
		DurationSec: index.durationSec,
	})
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "kf-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	// Atomic publish: a torn write must never be read back as a valid index.
	if err := os.Rename(tmpName, keyframeDiskPath(key)); err != nil {
		os.Remove(tmpName)
	}
}

// keyframesExceedCopyCap reports whether the probed keyframe timeline contains a
// gap longer than the copy segment cap, which makes stream copy impossible for a
// VOD playlist (ffmpeg would emit a multi-minute #EXTINF segment).
func keyframesExceedCopyCap(keyframes []float64, segmentSec float64) bool {
	if len(keyframes) < 2 {
		return false
	}
	cap := maxCopySegmentDurationSec(segmentSec)
	prev := keyframes[0]
	for _, t := range keyframes[1:] {
		if t-prev > cap {
			return true
		}
		prev = t
	}
	return false
}

// keyframesWithPreflight decides a file's keyframe timeline from a bounded
// pre-flight probe and a full probe. The window only short-circuits toward
// transcode (the fail-safe direction): when it already contains a gap past the
// copy cap the full probe is skipped and nil is returned, since the VOD plan
// only needs the resulting "needs transcode" bit. When the window does not
// already rule copy out, the full-file probe runs — the plan needs every
// keyframe to build the segment grid.
func keyframesWithPreflight(boundedProbe, fullProbe func() ([]float64, error), segmentSec float64) ([]float64, error) {
	bounded, err := boundedProbe()
	if err == nil && keyframesExceedCopyCap(bounded, segmentSec) {
		return nil, errCopyImpossibleByPreflight
	}
	return fullProbe()
}

// errCopyImpossibleByPreflight marks the bounded probe short-circuit. The
// caller treats it the same as "no keyframes": force transcode, do not fail.
var errCopyImpossibleByPreflight = fmt.Errorf("pre-flight keyframe gap exceeds copy cap")

// probeKeyframesWithPreflight is keyframesWithPreflight bound to the ffmpeg
// service for a specific file.
func probeKeyframesWithPreflight(ctx context.Context, svc *ffmpeg.Service, realPath string, segmentSec float64) ([]float64, error) {
	return keyframesWithPreflight(
		func() ([]float64, error) {
			return svc.ProbeVideoKeyframeTimesBounded(ctx, realPath, keyframeBoundedPreflightWindowSec)
		},
		func() ([]float64, error) { return svc.ProbeVideoKeyframeTimes(ctx, realPath) },
		segmentSec,
	)
}

// mediaSpan is the ffprobe format duration and start time of a file, the
// values the HLS planner turns into its media timeline. The zero value means
// unknown.
type mediaSpan struct {
	durationSec  float64
	startTimeSec float64
}

// trailingGapExceedsCopyCap reports whether the stretch from the last
// keyframe to the end of the media is longer than the copy cap, measured on
// the same normalized timeline the planner builds: the final segment runs
// from the last keyframe to the media end, so such a gap forces a transcode
// just like a gap between two keyframes. An unknown span reports false.
func trailingGapExceedsCopyCap(keyframes []float64, span mediaSpan, segmentSec float64) bool {
	if len(keyframes) == 0 || span.durationSec <= 0 {
		return false
	}
	kf, mediaDur := ffmpeg.PrepareHLSMediaTimeline(keyframes, span.durationSec, span.startTimeSec)
	if len(kf) == 0 || mediaDur <= 0 {
		return false
	}
	return mediaDur-kf[len(kf)-1] > maxCopySegmentDurationSec(segmentSec)
}

// keyframeProbeTimeout bounds a single full-file keyframe probe. The default
// demux has no deadline of its own, so a slow network share would otherwise
// stall plan building (and the client's session POST) indefinitely.
const keyframeProbeTimeout = 2 * time.Minute

// probeKeyframesCached returns the keyframe timeline of a file version from
// the memory or disk cache, or probes it: go-media reads the container index
// first, and ffprobe runs only when go-media cannot answer or reports a gap
// that would rule out stream copy. span is the file's duration and start
// time, used to check the gap after the last keyframe; the zero value skips
// that check.
func probeKeyframesCached(ctx context.Context, svc *ffmpeg.Service, realPath string, size, modTime int64, segmentSec float64, span mediaSpan, preflight bool) (keyframeIndex, error) {
	key := keyframeKey{path: realPath, size: size, modTime: modTime}
	return defaultKeyframeCache.get(ctx, key, func(ctx context.Context) (keyframeIndex, error) {
		probeCtx, cancel := context.WithTimeout(ctx, keyframeProbeTimeout)
		defer cancel()
		if index, ok := gomediaKeyframes(probeCtx, svc, realPath, segmentSec, span, preflight); ok {
			return index, nil
		}
		var times []float64
		var err error
		if preflight {
			times, err = probeKeyframesWithPreflight(probeCtx, svc, realPath, segmentSec)
		} else {
			times, err = svc.ProbeVideoKeyframeTimes(probeCtx, realPath)
		}
		return keyframeIndex{times: times}, err
	})
}

// gomediaKeyframes reads the keyframe timeline from the container index with
// go-media. It reports ok=false when go-media cannot answer, and also when
// preflight is set and the timeline has a gap past the copy cap, including
// the gap from the last keyframe to the end of span (unless a tail probe
// can verify the actual media end): go-media can miss
// keyframes that ffprobe's parsers flag (IDR frames not in the index,
// partial Matroska Cues) but never adds one, so only ffprobe may decide that
// stream copy is impossible. A bounded go-media read runs first, so a file
// whose head already shows such a gap does not pay for a full index walk.
func gomediaKeyframes(ctx context.Context, svc *ffmpeg.Service, realPath string, segmentSec float64, span mediaSpan, preflight bool) (keyframeIndex, bool) {
	if preflight {
		if head, ok := gomedia.KeyframeTimesWithin(ctx, realPath, keyframeBoundedPreflightWindowSec); ok && keyframesExceedCopyCap(head, segmentSec) {
			logger.Debugf("transcode: go-media keyframe pre-flight shows a gap past the copy cap on %s; confirming with ffprobe", realPath)
			return keyframeIndex{}, false
		}
	}
	legacy := func() ([]float64, bool) {
		shadowCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), keyframeProbeTimeout)
		defer cancel()
		times, err := svc.ProbeVideoKeyframeTimes(shadowCtx, realPath)
		return times, err == nil
	}
	times, ok := gomedia.KeyframeTimes(ctx, realPath, legacy)
	if !ok {
		return keyframeIndex{}, false
	}
	if preflight && keyframesExceedCopyCap(times, segmentSec) {
		logger.Debugf("transcode: go-media keyframe index shows a gap past the copy cap on %s; confirming with ffprobe", realPath)
		return keyframeIndex{}, false
	}
	if preflight && trailingGapExceedsCopyCap(times, span, segmentSec) {
		// A subtitle can extend the format duration well beyond the last
		// video packet. Verify the tail before discarding a usable index.
		if index, ok := recoverKeyframeTail(ctx, svc, realPath, times, span, segmentSec); ok {
			logger.Infof("transcode: verified media end %.3fs (container %.3fs) on %s", index.durationSec, span.durationSec, realPath)
			return index, true
		}
		logger.Debugf("transcode: go-media keyframe index ends more than the copy cap before the end of %s; confirming with ffprobe", realPath)
		return keyframeIndex{}, false
	}
	return keyframeIndex{times: times}, true
}

// Limit the recovery to a modest tail and zero-based Matroska timelines.
// Other inputs retain the original full-probe fallback.
const maxKeyframeTailSec = 300.0

func recoverKeyframeTail(ctx context.Context, svc *ffmpeg.Service, path string, times []float64, span mediaSpan, segmentSec float64) (keyframeIndex, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if svc == nil || (ext != ".mkv" && ext != ".webm") || math.Abs(span.startTimeSec) > 0.001 || len(times) == 0 {
		return keyframeIndex{}, false
	}
	last := times[len(times)-1]
	if span.durationSec-last > maxKeyframeTailSec || last <= 0 {
		return keyframeIndex{}, false
	}
	tailCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tail, err := svc.ProbeHLSTail(tailCtx, path, math.Max(0, last-maxCopySegmentDurationSec(segmentSec)))
	if err != nil {
		return keyframeIndex{}, false
	}
	return mergeVerifiedKeyframeTail(times, span, segmentSec, tail)
}

func mergeVerifiedKeyframeTail(times []float64, span mediaSpan, segmentSec float64, tail ffmpeg.HLSTail) (keyframeIndex, bool) {
	if len(times) == 0 || tail.EndSec <= 0 || tail.EndSec > span.durationSec+0.1 {
		return keyframeIndex{}, false
	}
	last := times[len(times)-1]
	// Confirm that the seek reached the indexed portion, not merely an
	// unrelated later packet. Without overlap we cannot verify the gap.
	overlap := false
	merged := append([]float64(nil), times...)
	for _, k := range tail.Keyframes {
		if math.Abs(k-last) <= 0.002 {
			overlap = true
		}
		if k > last+0.001 {
			merged = append(merged, k)
		}
	}
	sort.Float64s(merged)
	if !overlap || tail.EndSec <= merged[len(merged)-1] || keyframesExceedCopyCap(merged, segmentSec) {
		return keyframeIndex{}, false
	}
	// Validate the planner's normalized timeline as well: it inserts a
	// zero boundary if the first indexed keyframe is missing, so an
	// incomplete head can otherwise pass the raw adjacent-gap checks.
	normalized, mediaDur := ffmpeg.PrepareHLSMediaTimeline(merged, tail.EndSec, span.startTimeSec)
	if len(normalized) == 0 || keyframesExceedCopyCap(normalized, segmentSec) ||
		mediaDur-normalized[len(normalized)-1] > maxCopySegmentDurationSec(segmentSec) {
		return keyframeIndex{}, false
	}
	return keyframeIndex{times: merged, durationSec: tail.EndSec}, true
}
