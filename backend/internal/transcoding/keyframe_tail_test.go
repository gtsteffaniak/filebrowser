package transcoding

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestVerifiedKeyframeTail(t *testing.T) {
	span := mediaSpan{durationSec: 5320.640}
	// Model the complete cue index, including its head.
	var times []float64
	for sec := 0.0; sec < 5188.266; sec += 8 {
		times = append(times, sec)
	}
	times = append(times, 5188.266, 5191.311, 5194.356, 5197.359, 5200.362)
	index, ok := mergeVerifiedKeyframeTail(times, span, 4, ffmpeg.HLSTail{EndSec: 5202.208, Keyframes: []float64{5197.359, 5200.362}})
	if !ok || index.durationSec != 5202.208 || len(index.times) != len(times) {
		t.Fatalf("tail recovery: %+v, %v", index, ok)
	}
	for _, tail := range []ffmpeg.HLSTail{
		{EndSec: 5320.640, Keyframes: []float64{5200.362}},
		{EndSec: 5202.208, Keyframes: []float64{5197.359}},
		{EndSec: 5202.208, Keyframes: []float64{5200.362, 5203}},
	} {
		if _, accepted := mergeVerifiedKeyframeTail(times, span, 4, tail); accepted {
			t.Fatalf("accepted unsafe tail: %+v", tail)
		}
	}
	index, ok = mergeVerifiedKeyframeTail(times, span, 4, ffmpeg.HLSTail{EndSec: 5210.5, Keyframes: []float64{5200.362, 5205, 5210}})
	if !ok || len(index.times) != len(times)+2 {
		t.Fatalf("missing cues not recovered: %+v, %v", index, ok)
	}

	t.Run("leading gap", func(t *testing.T) {
		span := mediaSpan{durationSec: 40}
		tail := ffmpeg.HLSTail{EndSec: 40, Keyframes: []float64{18, 20, 22, 24, 26, 28, 30, 32, 34, 36, 38}}
		for _, tc := range []struct {
			name  string
			times []float64
			ok    bool
		}{
			{"complete head", []float64{0, 4, 8, 12, 14, 16, 18}, true},
			{"at copy cap", []float64{12, 14, 16, 18}, true},
			{"above copy cap", []float64{12.001, 14, 16, 18}, false},
			{"missing head cues", []float64{14, 16, 18}, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				index, ok := mergeVerifiedKeyframeTail(tc.times, span, 4, tail)
				if ok != tc.ok {
					t.Fatalf("tail recovery: %+v, ok=%v want %v", index, ok, tc.ok)
				}
				if ok && index.durationSec != tail.EndSec {
					t.Fatalf("unexpected recovered duration: %v", index.durationSec)
				}
			})
		}
	})
}

func TestHLSSubtitleInflatedDuration(t *testing.T) {
	if testing.Short() {
		t.Skip("encodes a fixture")
	}
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "long.srt")
	if writeErr := os.WriteFile(sub, []byte("1\n00:00:19,000 --> 00:00:45,000\nSubtitle after video\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	path := filepath.Join(dir, "tail.mkv")
	out, err := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=128x96:rate=25:duration=20",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=20",
		"-i", sub, "-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "libx264", "-g", "50", "-keyint_min", "50", "-sc_threshold", "0",
		"-c:a", "ac3", "-c:s", "srt", path).CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v: %s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if initErr := ffmpeg.Initialize(ctx, ffmpeg.InitOptions{FFmpegPath: ffmpegPath, CacheDir: dir, SkipHWTests: true}); initErr != nil {
		t.Fatal(initErr)
	}
	svc := ffmpeg.Get()
	tail, err := svc.ProbeHLSTail(ctx, path, 6)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(tail.EndSec-20) > 0.1 {
		t.Fatalf("unexpected media end: %+v", tail)
	}
	times, err := svc.ProbeVideoKeyframeTimes(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	index, ok := mergeVerifiedKeyframeTail(times, mediaSpan{durationSec: 45}, 4, tail)
	if !ok || math.Abs(index.durationSec-20) > 0.1 {
		t.Fatalf("tail recovery: %+v ok=%v", index, ok)
	}
	withTranscodeProfiles(t)
	previousCacheDir := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = dir
	t.Cleanup(func() { settings.Config.Server.CacheDir = previousCacheDir })
	plan, err := NewMediaEngine().BuildPlan(ctx, path, ProfileQuality, "")
	if err != nil {
		t.Fatal(err)
	}
	if !plan.videoCopy || plan.needsTranscode || !plan.durationCorrected || math.Abs(plan.mediaDurationSec-20) > 0.1 {
		t.Fatalf("expected a corrected stream-copy plan, got videoCopy=%v transcode=%v corrected=%v duration=%.3f", plan.videoCopy, plan.needsTranscode, plan.durationCorrected, plan.mediaDurationSec)
	}
	if vodMaxSegmentDuration(plan.vodList) > maxCopySegmentDurationSec(plan.segmentSec) {
		t.Fatal("corrected playlist contains an oversized segment")
	}
}
