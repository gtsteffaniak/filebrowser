package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	goffmpeg "github.com/gtsteffaniak/go-ffmpeg"
	ffexec "github.com/gtsteffaniak/go-ffmpeg/exec"
)

// HLSTail describes the selected video and audio packets at the end of a
// local input. EndSec excludes subtitles, attachments and other audio tracks.
type HLSTail struct {
	EndSec    float64
	Keyframes []float64
}

// ProbeHLSTail seeks into a local file and reads packets through EOF. The
// caller bounds the seek range and deadline. Keep the same concurrency class
// and protocol whitelist as other ffprobe operations.
func (s *Service) ProbeHLSTail(ctx context.Context, path string, startSec float64) (HLSTail, error) {
	if s == nil || s.inner == nil {
		return HLSTail{}, errUnavailable()
	}
	if err := s.inner.Acquire(ctx, goffmpeg.SlotProbe); err != nil {
		return HLSTail{}, err
	}
	defer s.inner.Release(goffmpeg.SlotProbe)
	runner := &ffexec.Runner{FFprobePath: s.FFprobePath()}
	args := runner.AppendProtocolWhitelistArgs([]string{
		"-v", "error", "-read_intervals", fmt.Sprintf("%.6f%%", startSec),
		"-show_entries", "stream=index,codec_type:packet=stream_index,pts_time,duration_time,flags",
		"-of", "json",
	})
	result, err := runner.RunFFprobe(ctx, append(args, path)...)
	if err != nil {
		return HLSTail{}, err
	}
	if strings.TrimSpace(result.Stderr) != "" {
		return HLSTail{}, fmt.Errorf("tail probe reported a demux error")
	}
	return parseHLSTail(result.Stdout)
}

func parseHLSTail(raw string) (HLSTail, error) {
	var data struct {
		Streams []struct {
			Index int    `json:"index"`
			Type  string `json:"codec_type"`
		} `json:"streams"`
		Packets []struct {
			Index    int    `json:"stream_index"`
			PTS      string `json:"pts_time"`
			Duration string `json:"duration_time"`
			Flags    string `json:"flags"`
		} `json:"packets"`
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return HLSTail{}, err
	}
	video, audio := -1, -1
	for _, stream := range data.Streams {
		if stream.Type == "video" && video < 0 {
			video = stream.Index
		}
		if stream.Type == "audio" && audio < 0 {
			audio = stream.Index
		}
	}
	if video < 0 {
		return HLSTail{}, fmt.Errorf("tail probe has no video stream")
	}
	ends := map[int]float64{}
	lastPTS := map[int]float64{}
	lastDurationKnown := map[int]bool{}
	var tail HLSTail
	for _, packet := range data.Packets {
		if packet.Index != video && packet.Index != audio {
			continue
		}
		pts, err := strconv.ParseFloat(packet.PTS, 64)
		if err != nil || math.IsNaN(pts) || math.IsInf(pts, 0) {
			return HLSTail{}, fmt.Errorf("tail packet has no reliable PTS")
		}
		dur, err := strconv.ParseFloat(packet.Duration, 64)
		known := err == nil && dur > 0 && !math.IsNaN(dur) && !math.IsInf(dur, 0)
		if prev, ok := lastPTS[packet.Index]; !ok || pts >= prev {
			lastPTS[packet.Index] = pts
			lastDurationKnown[packet.Index] = known
		}
		if known && pts+dur > ends[packet.Index] {
			ends[packet.Index] = pts+dur
		}
		if packet.Index == video && strings.Contains(packet.Flags, "K") {
			tail.Keyframes = append(tail.Keyframes, pts)
		}
	}
	if !lastDurationKnown[video] || ends[video] <= 0 || (audio >= 0 && (!lastDurationKnown[audio] || ends[audio] <= 0)) {
		return HLSTail{}, fmt.Errorf("tail probe did not establish the selected stream ends")
	}
	tail.EndSec = math.Max(ends[video], ends[audio])
	return tail, nil
}
