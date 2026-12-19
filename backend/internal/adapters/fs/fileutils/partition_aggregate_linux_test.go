//go:build linux

package fileutils

import (
	"errors"
	"syscall"
	"testing"
)

func TestRootPartitionUsageUsesOneStatfsMeasurement(t *testing.T) {
	calls := 0
	usage, err := rootPartitionUsageWith("/source", func(path string, stat *syscall.Statfs_t) error {
		calls++
		if path != "/source" {
			t.Fatalf("statfs path = %q, want /source", path)
		}
		stat.Blocks = 100
		stat.Bavail = 35
		stat.Frsize = 4096
		return nil
	})
	if err != nil {
		t.Fatalf("rootPartitionUsageWith: %v", err)
	}
	if calls != 1 {
		t.Fatalf("statfs calls = %d, want 1", calls)
	}
	if usage.Total != 409_600 || usage.Used != 266_240 {
		t.Fatalf("usage = %+v, want total=409600 used=266240", usage)
	}
	if available := usage.Total - usage.Used; available != 143_360 {
		t.Fatalf("available = %d, want Bavail bytes 143360", available)
	}
}

func TestRootPartitionUsageStatfsFailure(t *testing.T) {
	wantErr := errors.New("statfs failed")
	usage, err := rootPartitionUsageWith("/source", func(string, *syscall.Statfs_t) error {
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
	if usage != (PartitionUsage{}) {
		t.Fatalf("usage = %+v, want zero value on failed measurement", usage)
	}
}
