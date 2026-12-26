package gomedia

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAudioNoLyricsNoFlag checks that a plain file reports no lyrics.
func TestAudioNoLyricsNoFlag(t *testing.T) {
	withGate(t, false)
	mp3 := makeMP3(t)

	info, ok := Audio(mp3, false, nil)
	require.True(t, ok)
	require.False(t, info.HasLyrics)

	_, _, ok = Lyrics(mp3, nil)
	require.False(t, ok)
}
