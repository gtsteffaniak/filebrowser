package ffmpeg

import "testing"

func TestParseHLSTailIgnoresUnselectedStreams(t *testing.T) {
	tail, err := parseHLSTail(`{
		"streams": [{"index":0,"codec_type":"video"},{"index":1,"codec_type":"audio"},{"index":2,"codec_type":"audio"},{"index":5,"codec_type":"subtitle"}],
		"packets": [
			{"stream_index":0,"pts_time":"5200.362","duration_time":"0.042","flags":"K__"},
			{"stream_index":0,"pts_time":"5202.154","duration_time":"0.042"},
			{"stream_index":1,"pts_time":"5202.176","duration_time":"0.032"},
			{"stream_index":2,"pts_time":"5300","duration_time":"1"},
			{"stream_index":5,"pts_time":"5200","duration_time":"120.64"}
		]
	}`)
	if err != nil || tail.EndSec < 5202.207 || tail.EndSec > 5202.209 || len(tail.Keyframes) != 1 || tail.Keyframes[0] != 5200.362 {
		t.Fatalf("unexpected tail: %+v err=%v", tail, err)
	}
}

func TestParseHLSTailRejectsUnknownFinalDuration(t *testing.T) {
	_, err := parseHLSTail(`{
		"streams":[{"index":0,"codec_type":"video"}],
		"packets":[{"stream_index":0,"pts_time":"20","duration_time":"N/A","flags":"K__"}]
	}`)
	if err == nil {
		t.Fatal("unverified final packet duration must not shorten the playlist")
	}
}
