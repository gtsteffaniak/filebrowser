package web

import (
	"fmt"
	"net/http"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/shadowregress"
	"github.com/gtsteffaniak/filebrowser/backend/internal/gomedia"
	"github.com/gtsteffaniak/go-logger/logger"
)

// shadowRegressionStore holds shadow regressions. It opens lazily, so
// the database file is not created unless a regression is recorded or the viewer is used.
var shadowRegressionStore = &shadowregress.Store{}

// registerShadowRegressionSink routes shadow regressions from gomedia into the
// database. Recording only happens when shadow mode is on (ffmpeg is available).
func registerShadowRegressionSink() {
	gomedia.SetRegressionSink(func(r gomedia.Regression) {
		err := shadowRegressionStore.Record(shadowregress.Entry{
			FileKey:           r.FileKey,
			CreatedAt:         r.CreatedAt,
			Operation:         r.Operation,
			Label:             r.Label,
			Detail:            r.Detail,
			Format:            r.Format,
			SizeBytes:         r.SizeBytes,
			Codecs:            r.Codecs,
			GoMs:              r.GoMs,
			FfmpegMs:          r.FfmpegMs,
			GoWarmMs:          r.GoWarmMs,
			ShadowLoadAtStart: r.ShadowLoadAtStart,
			ConcurrentAtStart: r.ConcurrentAtStart,
		})
		if err != nil {
			logger.Errorf("failed to record shadow regression for %s: %v", r.Operation, err)
		}
	})
	gomedia.SetIncompatibleSink(func(r gomedia.Incompatible) {
		err := shadowRegressionStore.RecordIncompatible(shadowregress.IncompatibleEntry{
			FileKey:   r.FileKey,
			CreatedAt: r.CreatedAt,
			Operation: r.Operation,
			Path:      r.Path,
			Format:    r.Format,
			SizeBytes: r.SizeBytes,
		})
		if err != nil {
			logger.Errorf("failed to record incompatible file for %s: %v", r.Operation, err)
		}
	})
}

func settingsShadowIncompatibleGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	entries, err := shadowRegressionStore.ListIncompatible()
	if err != nil {
		logger.Errorf("failed to read incompatible files: %v", err)
		return http.StatusInternalServerError, fmt.Errorf("failed to read incompatible files")
	}
	return RenderJSON(w, r, entries)
}

func settingsShadowRegressionsGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	entries, err := shadowRegressionStore.List()
	if err != nil {
		logger.Errorf("failed to read shadow regressions: %v", err)
		return http.StatusInternalServerError, fmt.Errorf("failed to read shadow regressions")
	}
	return RenderJSON(w, r, entries)
}

// settingsShadowRegressionStatsHandler returns the in-memory tally per operation.
// It is not stored, so it resets on restart or on clear.
func settingsShadowRegressionStatsHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	return RenderJSON(w, r, gomedia.ShadowStats())
}

func settingsShadowRegressionsClearHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	// Reset the in-memory tally first, so the spotlights clear even if the
	// database step fails.
	gomedia.ResetShadowStats()
	if err := shadowRegressionStore.Clear(); err != nil {
		logger.Errorf("failed to clear shadow regressions: %v", err)
		return http.StatusInternalServerError, fmt.Errorf("failed to clear shadow regressions")
	}
	return RenderJSON(w, r, map[string]bool{"cleared": true})
}
