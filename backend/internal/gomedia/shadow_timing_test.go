package gomedia

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTimeRegressionOutcomeColdIO(t *testing.T) {
	record, label, detail := timeRegressionOutcome(
		600*time.Millisecond, 50*time.Millisecond, 80*time.Millisecond, 0, 0)
	require.True(t, record)
	require.Equal(t, LabelColdIO, label)
	require.Contains(t, detail, "warm")
}

func TestTimeRegressionOutcomeRealRegression(t *testing.T) {
	record, label, _ := timeRegressionOutcome(
		400*time.Millisecond, 350*time.Millisecond, 80*time.Millisecond, 0, 0)
	require.True(t, record)
	require.Equal(t, LabelTimeRegression, label)
}

func TestTimeRegressionOutcomeSuppressMildUnderLoad(t *testing.T) {
	record, _, _ := timeRegressionOutcome(
		180*time.Millisecond, 70*time.Millisecond, 70*time.Millisecond, 12, 12)
	require.False(t, record, "mild burst regressions with warm ok are dropped")
}

func TestTimeRegressionCandidate(t *testing.T) {
	require.False(t, timeRegressionCandidate(400*time.Millisecond, 4*time.Millisecond), "ffmpeg below minimum latency")
	require.False(t, timeRegressionCandidate(100*time.Millisecond, 80*time.Millisecond), "cold within ratio")
	require.False(t, timeRegressionCandidate(160*time.Millisecond, 80*time.Millisecond), "exactly at ratio is not a regression")
	require.True(t, timeRegressionCandidate(400*time.Millisecond, 80*time.Millisecond))
}

func TestTimeRegressionOutcomeColdIOWhenNotUnderBurst(t *testing.T) {
	record, _, _ := timeRegressionOutcome(
		180*time.Millisecond, 70*time.Millisecond, 70*time.Millisecond, 2, 2)
	require.False(t, record, "mild coldIO with low concurrency is not stored")
}

func TestTimeRegressionOutcomeColdIOAboveMinLatency(t *testing.T) {
	record, label, _ := timeRegressionOutcome(
		600*time.Millisecond, 70*time.Millisecond, 70*time.Millisecond, 2, 2)
	require.True(t, record)
	require.Equal(t, LabelColdIO, label)
}
func TestProbeShadowWarmLatencyRejectsUnparseableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.mp4")
	require.NoError(t, os.WriteFile(path, []byte("not a real container"), 0o600))
	require.Zero(t, probeShadowWarmLatency(path), "a failed warm parse is not a timing measurement")
}
