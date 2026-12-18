package transcoding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
)

// VideoConfiguration describes the selected track without exposing its path or decoder bytes.
type VideoConfiguration struct {
	Codec    string `json:"codec"`
	Revision string `json:"revision"`
}

func videoRevision(key mediacache.Key) string {
	digest := sha256.Sum256([]byte(key.String()))
	return hex.EncodeToString(digest[:16])
}

// ProbeVideoConfiguration runs only when a player requests Quality HLS negotiation.
func ProbeVideoConfiguration(ctx context.Context, path string) (VideoConfiguration, error) {
	key, err := mediacache.Stat(path)
	if err != nil {
		return VideoConfiguration{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	info, err := ffmpeg.Get().ProbeVideoConfiguration(ctx, path)
	if err != nil {
		return VideoConfiguration{}, err
	}
	switch info.VideoCodec {
	case "hevc", "av1", "vp9":
		if info.VideoCodecString != "" {
			return VideoConfiguration{Codec: info.VideoCodecString, Revision: videoRevision(key)}, nil
		}
	}
	return VideoConfiguration{}, nil
}

func (in StartInput) validVideoRevision() string {
	if in.Profile != ProfileQuality || in.CopyVideoRevision == "" {
		return ""
	}
	key, err := mediacache.Stat(in.RealPath)
	if err != nil || videoRevision(key) != in.CopyVideoRevision {
		return ""
	}
	return in.CopyVideoRevision
}
