package transcoding

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gtsteffaniak/go-ffmpeg/capabilities"
	"github.com/gtsteffaniak/go-ffmpeg/encode"
	"github.com/gtsteffaniak/go-logger/logger"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
)

func hardwareAccel(accel capabilities.AccelType) bool {
	return accel != "" && accel != capabilities.AccelNone
}

// validateHardwarePipeline checks the actual input, filters, encoder and HLS muxer
// before a cache identity or public generation is allocated. A successful startup
// smoke test only establishes support for its small synthetic fixture.
func (plan *hlsPlan) validateHardwarePipeline(ctx context.Context, svc *ffmpeg.Service, path string) error {
	enc, err := svc.ResolveVideoEncoder(plan.encodeProfile)
	if err != nil {
		return err
	}
	dec, err := svc.ResolveVideoDecoder(plan.decodeProfile)
	if err != nil {
		return err
	}

	// Pin the resolved encoder for a stable cache identity and for seek/resume.
	ep := plan.encodeProfile
	ep.Encoder = enc.Encoder
	ep.Accel = enc.Accel
	ep.ForceSoftware = false
	dp := plan.decodeProfile
	if !hardwareAccel(dec.Accel) {
		dp.ForceSoftware = true
		dp.Decoder = ""
		dp.Accel = capabilities.AccelNone
	}
	if !hardwareAccel(enc.Accel) && !hardwareAccel(dec.Accel) {
		plan.encodeProfile = ep
		plan.decodeProfile = dp
		return nil
	}

	type candidate struct {
		enc encode.VideoProfile
		dec ffmpeg.VideoDecodeProfile
	}
	candidates := []candidate{{ep, dp}}
	softDecode := dp
	softDecode.ForceSoftware = true
	softDecode.Decoder = ""
	softDecode.Accel = capabilities.AccelNone
	if hardwareAccel(dec.Accel) {
		candidates = append(candidates, candidate{ep, softDecode})
	}
	// Explicit encoder/backend overrides remain authoritative; only an automatic
	// selection may fall back to another encoder.
	caps := svc.Capabilities()
	if hardwareAccel(enc.Accel) && caps != nil && caps.AllowSoftware &&
		plan.encodeProfile.Encoder == "" && plan.encodeProfile.Accel == "" {
		soft := plan.encodeProfile
		soft.ForceSoftware = true
		soft.Accel = capabilities.AccelNone
		if sw, swErr := svc.ResolveVideoEncoder(soft); swErr == nil {
			soft.Encoder = sw.Encoder
			soft.ForceSoftware = false
			if hardwareAccel(dec.Accel) {
				candidates = append(candidates, candidate{soft, dp})
			}
			candidates = append(candidates, candidate{soft, softDecode})
		}
	}

	var lastErr error
	for _, c := range candidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := plan.probeHardwarePipeline(ctx, svc, path, c.enc, c.dec); err != nil {
			lastErr = err
			logger.Warningf("transcode: pipeline probe failed encoder=%s softwareDecode=%t: %v", c.enc.Encoder, c.dec.ForceSoftware, err)
			continue
		}
		plan.encodeProfile = c.enc
		plan.decodeProfile = c.dec
		plan.encoderName = c.enc.Encoder
		plan.accelName = string(c.enc.Accel)
		logger.Infof("transcode: validated pipeline encoder=%s softwareDecode=%t (%s)", c.enc.Encoder, c.dec.ForceSoftware, path)
		return nil
	}
	return fmt.Errorf("no compatible transcode pipeline: %w", lastErr)
}

// Probe a short, isolated HLS job using the production argument builder. No
// candidate output can enter a playback generation or overwrite its init.
func (plan *hlsPlan) probeHardwarePipeline(ctx context.Context, svc *ffmpeg.Service, path string, ep encode.VideoProfile, dp ffmpeg.VideoDecodeProfile) error {
	dir, err := os.MkdirTemp("", "fbq-hls-probe-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	job, err := svc.StartHLSVODSegmentJob(probeCtx, ffmpeg.HLSVODJobOptions{
		Input:             ffmpeg.InputSource{URL: path, StreamType: ffmpeg.StreamFile},
		OutputDir:         dir,
		SegmentSec:        2,
		StopIndex:         1,
		InputStartTimeSec: plan.info.StartTime,
		Decode:            dp,
		Profile:           ep,
		MaxHeight:         plan.maxHeight,
		GOP:               plan.params.GOP,
		InputVideoCodec:   plan.info.VideoCodec,
		OmitAudio:         plan.params.OmitAudio,
	})
	if err != nil {
		return err
	}
	if err = job.Wait(); err != nil {
		return err
	}
	for _, name := range []string{"init.m4s", filepath.Join("seg", "00000.m4s")} {
		st, statErr := os.Stat(filepath.Join(dir, name))
		if statErr != nil || st.Size() == 0 {
			return fmt.Errorf("pipeline probe produced no %s", name)
		}
	}
	return nil
}
