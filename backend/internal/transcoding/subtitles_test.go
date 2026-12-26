package transcoding

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
)

func TestSubtitlePiecesOverlapAcrossPlaybackWindows(t *testing.T) {
	key := t.Name()
	first := parseSubtitlePiece("WEBVTT\n\n00:00:10.000 --> 00:00:14.000 align:start\nfirst\n", 0)
	second := parseSubtitlePiece("WEBVTT\n\n00:01.000 --> 00:05.000 align:start\nfirst\n\n00:03.000 --> 00:04.000\nsecond\n", 9)
	rememberSubtitlePiece(key, subtitleInterval{0, 10.5}, first)
	rememberSubtitlePiece(key, subtitleInterval{9, 24}, second)

	gaps, cues := cachedSubtitleInterval(key, subtitleInterval{0, 12})
	content := renderSubtitleCues(cues)
	if len(gaps) != 0 || strings.Count(content, "00:00:10.000 --> 00:00:14.000 align:start\nfirst") != 1 || strings.Contains(content, "second") {
		t.Fatalf("unexpected first window, gaps %v: %s", gaps, content)
	}
	gaps, cues = cachedSubtitleInterval(key, subtitleInterval{12, 24})
	content = renderSubtitleCues(cues)
	if len(gaps) != 0 || !strings.Contains(content, "00:00:10.000 --> 00:00:14.000 align:start\nfirst") || !strings.Contains(content, "00:00:12.000 --> 00:00:13.000\nsecond") {
		t.Fatalf("unexpected second window, gaps %v: %s", gaps, content)
	}
}

func TestSubtitlePiecesReadOnlyUncoveredIntervals(t *testing.T) {
	key := t.Name()
	rememberSubtitlePiece(key, subtitleInterval{0, 10.5}, nil)
	rememberSubtitlePiece(key, subtitleInterval{11.5, 24}, nil)
	wanted := subtitleInterval{0, 12}
	gaps, _ := cachedSubtitleInterval(key, wanted)
	if !slices.Equal(gaps, []subtitleInterval{{10.5, 11.5}}) {
		t.Fatalf("unexpected gaps: %v", gaps)
	}
	rememberSubtitlePiece(key, subtitleInterval{10.25, 11.75}, nil)
	gaps, cues := cachedSubtitleInterval(key, wanted)
	if len(gaps) != 0 || len(cues) != 0 {
		t.Fatalf("empty interval must be cached, got gaps %v and cues %v", gaps, cues)
	}
}

func TestSubtitlePieceRestoresSeekOffset(t *testing.T) {
	cues := parseSubtitlePiece("WEBVTT\n\n00:03.125 --> 00:05.250\ncaption\n", 24)
	if content := renderSubtitleCues(cues); !strings.Contains(content, "00:00:27.125 --> 00:00:29.250\ncaption") {
		t.Fatalf("unexpected timestamp: %s", content)
	}
}

func TestSubtitlePieceWindowSharesCache(t *testing.T) {
	media := mediacache.Key{Path: t.Name(), Size: 100}
	wanted := subtitleInterval{24, 36}
	calls := 0
	extract := func(_ context.Context, path string, index int, start, duration float64) (string, error) {
		calls++
		if path != media.Path || index != 3 || start != 25.75 || duration != 12.5 {
			t.Fatalf("unexpected extraction: %s %d %v %v", path, index, start, duration)
		}
		return "WEBVTT\n\n00:01.250 --> 00:03.250\ncaption\n", nil
	}
	for range 2 {
		got, err := readSubtitleWindow(context.Background(), media, 3, wanted, 2, 100, extract)
		if err != nil || !strings.Contains(got, "00:00:25.000 --> 00:00:27.000\ncaption") {
			t.Fatalf("unexpected window: %q, %v", got, err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected one bounded extraction, got %d", calls)
	}
}

func TestSubtitlePieceFreshSeekPrioritizesCurrentWindow(t *testing.T) {
	media := mediacache.Key{Path: t.Name(), Size: 100}
	wanted := subtitleInterval{60, 72}
	calls := 0
	// A cue already cached from an earlier window must still be displayed.
	rememberSubtitlePiece(media.Stream(3), subtitleInterval{48, 60}, []subtitleCue{
		{start: 58000, end: 62000, body: "\nactive"},
	})
	extract := func(_ context.Context, path string, index int, start, duration float64) (string, error) {
		calls++
		if start != 59.75 || duration != 12.5 {
			t.Fatalf("seek must not read an earlier 30-second interval: %v + %v", start, duration)
		}
		return "WEBVTT\n\n00:03.250 --> 00:04.250\ncurrent\n", nil
	}
	for range 2 {
		got, err := readSubtitleWindow(context.Background(), media, 3, wanted, 0, 100, extract)
		if err != nil || !strings.Contains(got, "00:00:58.000 --> 00:01:02.000\nactive") ||
			!strings.Contains(got, "00:01:03.000 --> 00:01:04.000\ncurrent") {
			t.Fatalf("unexpected seek window: %q, %v", got, err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected one extraction, got %d", calls)
	}
}

func TestSubtitlePieceDifferentWindowsDoNotBlockSeek(t *testing.T) {
	media := mediacache.Key{Path: t.Name(), Size: 100}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	unblock := make(chan struct{})
	defer close(unblock)
	oldDone := make(chan error, 1)
	go func() {
		_, err := readSubtitleWindow(ctx, media, 3, subtitleInterval{0, 12}, 0, 100,
			func(ctx context.Context, _ string, _ int, _, _ float64) (string, error) {
				close(started)
				select {
				case <-unblock:
					return "WEBVTT\n\n", nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			})
		oldDone <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	got, err := readSubtitleWindow(ctx, media, 3, subtitleInterval{60, 72}, 0, 100,
		func(_ context.Context, _ string, _ int, start, duration float64) (string, error) {
			if start != 59.75 || duration != 12.5 {
				t.Fatalf("unexpected seek interval: %v + %v", start, duration)
			}
			return "WEBVTT\n\n00:03.250 --> 00:04.250\nnew position\n", nil
		})
	if err != nil || !strings.Contains(got, "new position") {
		t.Fatalf("seek blocked by another window: %q, %v", got, err)
	}
	select {
	case oldErr := <-oldDone:
		t.Fatalf("old extraction unexpectedly ended: %v", oldErr)
	default:
	}
}

func TestSubtitlePieceFlightCancellation(t *testing.T) {
	key := t.Name()
	release, err := acquireSubtitleFlight(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		unlock, acquireErr := acquireSubtitleFlight(ctx, key)
		if unlock != nil {
			unlock()
		}
		result <- acquireErr
	}()
	cancel()
	if waitErr := <-result; !errors.Is(waitErr, context.Canceled) {
		t.Fatalf("waiter did not cancel: %v", waitErr)
	}
	release()
	next, err := acquireSubtitleFlight(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	next()
}

func TestSubtitleWindowExtractGoMediaPathCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	media := mediacache.Key{Path: filepath.Join(t.TempDir(), "missing.mkv"), Size: 1}
	// A missing file makes go-media return quickly; cancel before the goroutine runs.
	cancel()
	_, err := subtitleWindowExtract(ctx, media.Path, 0, 0, 5)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestSubtitlePieceCanceledExtractionIsNotCached(t *testing.T) {
	media := mediacache.Key{Path: t.Name(), Size: 100}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wanted := subtitleInterval{0, 12}
	_, err := readSubtitleWindow(ctx, media, 3, wanted, 0, 100,
		func(context.Context, string, int, float64, float64) (string, error) {
			cancel()
			return "WEBVTT\n\n", nil
		})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
	gaps, _ := cachedSubtitleInterval(media.Stream(3), wanted)
	if len(gaps) != 1 || gaps[0] != wanted {
		t.Fatalf("canceled extraction marked as cached: %v", gaps)
	}
}

func TestSubtitlePieceConcurrentRequestsReuseExtraction(t *testing.T) {
	media := mediacache.Key{Path: t.Name(), Size: 100}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wanted := subtitleInterval{0, 12}
	started := make(chan struct{})
	unblock := make(chan struct{})
	calls := make(chan struct{}, 2)
	extract := func(ctx context.Context, _ string, _ int, _, _ float64) (string, error) {
		calls <- struct{}{}
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-unblock:
			return "WEBVTT\n\n00:01.000 --> 00:02.000\ncaption\n", nil
		}
	}
	type result struct {
		content string
		err     error
	}
	results := make(chan result, 2)
	read := func() {
		content, err := readSubtitleWindow(ctx, media, 3, wanted, 0, 100, extract)
		results <- result{content, err}
	}
	go read()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go read()
	close(unblock)
	for range 2 {
		select {
		case got := <-results:
			if got.err != nil || !strings.Contains(got.content, "caption") {
				t.Fatalf("unexpected result: %q, %v", got.content, got.err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if len(calls) != 1 {
		t.Fatalf("expected one extraction, got %d", len(calls))
	}
}
