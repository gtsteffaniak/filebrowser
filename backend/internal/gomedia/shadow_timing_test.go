package gomedia

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTimeRegressionOutcomeColdIO(t *testing.T) {
	record, label, detail := timeRegressionOutcome(
		400*time.Millisecond, 50*time.Millisecond, 80*time.Millisecond, 0, 0)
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

func TestTimeRegressionOutcomeColdIOWhenNotUnderBurst(t *testing.T) {
	record, label, _ := timeRegressionOutcome(
		180*time.Millisecond, 70*time.Millisecond, 70*time.Millisecond, 2, 2)
	require.True(t, record)
	require.Equal(t, LabelColdIO, label)
}