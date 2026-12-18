package gomedia

import (
	"fmt"
	"time"

	"github.com/gtsteffaniak/go-media/pkg/media"
)

const (
	// LabelColdIO marks a timing gap that disappears after a warm go-media re-run
	// (page cache hot). It is stored for visibility but not counted as a product regression.
	LabelColdIO = "coldIO"

	shadowLoadSuppressThreshold = 10
	shadowSuppressMaxGoLatency  = 500 * time.Millisecond
	shadowSuppressMaxRatio      = 5.0
	// coldIOMinGoLatency avoids storing mild cold-first comparisons that warm
	// re-measure shows are not product regressions.
	coldIOMinGoLatency = 500 * time.Millisecond
)

// timeRegressionCandidate reports whether a cold timing comparison can become a
// time regression at all. It needs no warm re-measure, so callers check it
// before paying for one. timeRegressionOutcome returns no record when it is false.
func timeRegressionCandidate(goCold, ff time.Duration) bool {
	return ff >= regressionMinFfmpegLatency && float64(goCold) > timeRegressionRatio*float64(ff)
}

// timeRegressionOutcome decides whether to record a timing comparison and with
// which label. goWarm may be zero when no warm re-measure ran.
func timeRegressionOutcome(goCold, goWarm, ff time.Duration, shadowLoad, concurrent int64) (record bool, label string, detail string) {
	if !timeRegressionCandidate(goCold, ff) {
		return false, "", ""
	}
	coldPct := (ms(goCold)/ms(ff) - 1) * 100
	warmMeasured := goWarm > 0
	ratio := float64(goCold) / float64(ff)
	warmOK := warmMeasured && float64(goWarm) <= timeRegressionRatio*float64(ff)
	underBurst := shadowLoad >= shadowLoadSuppressThreshold || concurrent >= shadowLoadSuppressThreshold
	if warmOK && underBurst && goCold < shadowSuppressMaxGoLatency && ratio < shadowSuppressMaxRatio {
		return false, "", ""
	}
	if warmOK {
		if goCold < coldIOMinGoLatency && !underBurst {
			return false, "", ""
		}
		detail = fmt.Sprintf("go-media cold %.1fms warm %.1fms vs ffmpeg %.1fms (cold +%.0f%%, warm within threshold)",
			ms(goCold), ms(goWarm), ms(ff), coldPct)
		appendLoadDetail(&detail, shadowLoad, concurrent)
		return true, LabelColdIO, detail
	}
	detail = fmt.Sprintf("go-media %.1fms vs ffmpeg %.1fms (+%.0f%%)",
		ms(goCold), ms(ff), coldPct)
	if warmMeasured {
		detail += fmt.Sprintf("; warm %.1fms", ms(goWarm))
	}
	appendLoadDetail(&detail, shadowLoad, concurrent)
	return true, LabelTimeRegression, detail
}

func appendLoadDetail(detail *string, shadowLoad, concurrent int64) {
	if concurrent > 0 {
		*detail += fmt.Sprintf(" [concurrent at start: %d go-media + %d shadow]", concurrent-shadowLoad, shadowLoad)
	}
	if shadowLoad > 0 && concurrent == 0 {
		*detail += fmt.Sprintf(" [under load: %d shadow runs in flight at start]", shadowLoad)
	}
}

// shadowWarmLatency re-runs the go-media path without probe cache so ffmpeg's
// read is not compared to a cold-first go-media sample only.
//
// Every warm measurement takes a shared media read slot first and starts the
// stopwatch after it is acquired, so time spent waiting for a slot does not
// count as read cost. The slot is released after the measurement.
func shadowWarmLatency(op, path string) time.Duration {
	switch op {
	case "probe":
		return probeShadowWarmLatency(path)
	case "duration":
		return durationShadowWarmLatency(path)
	default:
		return 0
	}
}

func probeShadowWarmLatency(path string) time.Duration {
	if !Enabled() {
		return 0
	}
	release := acquireMediaReadSlot()
	defer release()
	start := time.Now()
	f, info, err := openFileInfo(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	// Only a successful parse proves the warm read happened. A failed parse can
	// return quickly, and its latency must not stand in for a warm measurement.
	if out := parseProbe(path, f, info.Size()); !out.ok {
		return 0
	}
	return time.Since(start)
}

func durationShadowWarmLatency(path string) time.Duration {
	if !Enabled() {
		return 0
	}
	release := acquireMediaReadSlot()
	defer release()
	start := time.Now()
	f, info, err := openFileInfo(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	res, err := media.Duration(f, info.Size())
	if err != nil || res.Duration <= 0 {
		return 0
	}
	return time.Since(start)
}

// videoThumbnailWarmLatency repeats the cold thumbnail request with the same
// width, height, quality, and seek, so the warm sample does the same work as
// the request it is compared against. Only the read cost differs: the page
// cache is hot on this run.
func videoThumbnailWarmLatency(path string, width, height, quality int, seekPercent float64) time.Duration {
	if !Enabled() || !supportsVideoThumbnail(path) {
		return 0
	}
	release := acquireMediaReadSlot()
	defer release()
	start := time.Now()
	// limitRead is false because the slot is already held above.
	if _, ok := videoThumbnailFast(path, width, height, quality, seekPercent, false); !ok {
		return 0
	}
	return time.Since(start)
}