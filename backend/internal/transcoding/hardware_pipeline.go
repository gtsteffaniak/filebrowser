package transcoding

import (
	"context"
	"errors"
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

// hardwarePipelineCandidates resolves the ordered hardware/software choices
// without starting FFmpeg. Their identities can match existing generations.
func (plan hlsPlan) hardwarePipelineCandidates(svc *ffmpeg.Service) ([]hlsPlan, error) {
	enc, err := svc.ResolveVideoEncoder(plan.encodeProfile)
	if err != nil {
		return nil, err
	}
	dec, err := svc.ResolveVideoDecoder(plan.decodeProfile)
	if err != nil {
		return nil, err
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
		plan.applyPipeline(ep, dp)
		return []hlsPlan{plan}, nil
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

	plans := make([]hlsPlan, 0, len(candidates))
	for _, c := range candidates {
		candidatePlan := plan
		candidatePlan.applyPipeline(c.enc, c.dec)
		candidatePlan.pipelineProbeRequired = true
		plans = append(plans, candidatePlan)
	}
	return plans, nil
}

func (plan *hlsPlan) applyPipeline(ep encode.VideoProfile, dp ffmpeg.VideoDecodeProfile) {
	plan.encodeProfile = ep
	plan.decodeProfile = dp
	plan.params.Profile = ep
	plan.params.Decode = dp
	plan.encoderName = ep.Encoder
	plan.accelName = string(ep.Accel)
}

func (e *MediaEngine) validatePlans(ctx context.Context, path string, plans []hlsPlan) (hlsPlan, error) {
	return validatePreparedPlans(ctx, path, plans, func(candidate hlsPlan) error {
		svc := ffmpeg.Get()
		if svc == nil {
			return ErrUnavailable
		}
		return candidate.probeHardwarePipeline(ctx, svc, path, candidate.encodeProfile, candidate.decodeProfile)
	})
}

// validatePreparedPlans probes only when no existing generation could be
// reused. A resource timeout is not evidence that a codec is unsupported.
func validatePreparedPlans(ctx context.Context, path string, plans []hlsPlan, probe func(hlsPlan) error) (hlsPlan, error) {
	var lastErr error
	for _, plan := range plans {
		if err := ctx.Err(); err != nil {
			return hlsPlan{}, err
		}
		if !plan.pipelineProbeRequired {
			return plan, nil
		}
		if err := probe(plan); err != nil {
			if ctx.Err() != nil {
				return hlsPlan{}, ctx.Err()
			}
			if errors.Is(err, ErrPipelineProbeBusy) || errors.Is(err, ErrUnavailable) {
				return hlsPlan{}, err
			}
			lastErr = err
			logger.Warningf("transcode: pipeline probe failed encoder=%s softwareDecode=%t: %v", plan.encoderName, plan.decodeProfile.ForceSoftware, err)
			continue
		}
		plan.pipelineProbeRequired = false
		logger.Infof("transcode: validated pipeline encoder=%s softwareDecode=%t (%s)", plan.encoderName, plan.decodeProfile.ForceSoftware, path)
		return plan, nil
	}
	return hlsPlan{}, fmt.Errorf("no compatible transcode pipeline: %w", lastErr)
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
		return pipelineProbeError(probeCtx, "starting probe (including encode admission)", err)
	}
	if err = job.Wait(); err != nil {
		return pipelineProbeError(probeCtx, "running probe", err)
	}
	for _, name := range []string{"init.m4s", filepath.Join("seg", "00000.m4s")} {
		st, statErr := os.Stat(filepath.Join(dir, name))
		if statErr != nil || st.Size() == 0 {
			return fmt.Errorf("pipeline probe produced no %s", name)
		}
	}
	return nil
}

func pipelineProbeError(ctx context.Context, phase string, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %s: %v", ErrPipelineProbeBusy, phase, err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
