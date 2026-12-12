package transcoding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
	"github.com/gtsteffaniak/go-cache/cache"
)

// PlaybackSupport contains verdicts for the first mapped tracks in fMP4.
// Missing verdicts mean unknown. These hints never supply FFmpeg arguments.
type PlaybackSupport struct {
	Revision string `json:"revision"`
	Video    *bool  `json:"video,omitempty"`
	Audio    *bool  `json:"audio,omitempty"`
}

type PlaybackProbe struct {
	Revision string            `json:"revision"`
	Stream   ffmpeg.StreamInfo `json:"stream"`
}

// Unlike the listing cache this retains the full stream parameters required
// for planning. Reuse the preview probe when the player starts an HLS session.
var playbackProbes = cache.NewCache[ffmpeg.StreamInfo](5 * time.Minute)

func playbackRevision(key mediacache.Key) string {
	digest := sha256.Sum256([]byte(key.String()))
	return hex.EncodeToString(digest[:16])
}

func ProbePlayback(ctx context.Context, path string) (PlaybackProbe, error) {
	key, err := mediacache.Stat(path)
	if err != nil {
		return PlaybackProbe{}, err
	}
	revision := playbackRevision(key)
	info, ok := playbackProbes.Get(revision)
	if !ok {
		svc := ffmpeg.Get()
		if svc == nil {
			return PlaybackProbe{}, ErrUnavailable
		}
		info, err = svc.ProbeMediaStream(ctx, path)
		if err != nil {
			return PlaybackProbe{}, err
		}
		info.Message = ""
		playbackProbes.Set(revision, info)
	}
	return PlaybackProbe{Revision: revision, Stream: info}, nil
}

func (s PlaybackSupport) forFile(path string) PlaybackSupport {
	if s.Revision == "" {
		return PlaybackSupport{}
	}
	key, err := mediacache.Stat(path)
	if err != nil || s.Revision != playbackRevision(key) {
		return PlaybackSupport{}
	}
	return s
}

func (s PlaybackSupport) key() string {
	verdict := func(v *bool) string {
		if v == nil {
			return "?"
		}
		if *v {
			return "1"
		}
		return "0"
	}
	if s.Revision == "" {
		return ""
	}
	return ":" + s.Revision + ":" + verdict(s.Video) + verdict(s.Audio)
}
