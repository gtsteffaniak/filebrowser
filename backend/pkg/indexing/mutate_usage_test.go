package indexing

import (
	"errors"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestRefreshIndexUsageFailurePreservesValuesAndRetries(t *testing.T) {
	idx := &Index{Source: settings.Source{Name: "usage-retry", Path: "/source"}}
	cacheKey := "usageCache-usage-retry"
	utils.DiskUsageCache.Delete(cacheKey)
	t.Cleanup(func() { utils.DiskUsageCache.Delete(cacheKey) })
	valid := fileutils.PartitionUsage{Total: 1000, Used: 700}
	if !refreshIndexUsage(idx, "usage-retry", func(string) (fileutils.PartitionUsage, fileutils.PartitionUsage, error) {
		return valid, valid, nil
	}) {
		t.Fatal("initial usage measurement failed")
	}

	calls := 0
	probe := func(string) (fileutils.PartitionUsage, fileutils.PartitionUsage, error) {
		calls++
		if calls == 1 {
			return fileutils.PartitionUsage{}, fileutils.PartitionUsage{}, errors.New("statfs failed")
		}
		return fileutils.PartitionUsage{Total: 2000, Used: 800}, fileutils.PartitionUsage{Total: 2000, Used: 900}, nil
	}
	utils.DiskUsageCache.Delete(cacheKey)
	if refreshIndexUsage(idx, "usage-retry", probe) {
		t.Fatal("failed measurement reported success")
	}
	if idx.DiskTotalRoot != 1000 || idx.UsedDiskRoot != 700 {
		t.Fatalf("failed measurement overwrote cached root usage: total=%d used=%d", idx.DiskTotalRoot, idx.UsedDiskRoot)
	}
	if _, ok := utils.DiskUsageCache.Get(cacheKey); ok {
		t.Fatal("failed measurement was marked as cached")
	}
	if !refreshIndexUsage(idx, "usage-retry", probe) {
		t.Fatal("retry measurement failed")
	}
	if calls != 2 {
		t.Fatalf("probe calls = %d, want 2", calls)
	}
	if idx.DiskTotalRoot != 2000 || idx.UsedDiskRoot != 900 {
		t.Fatalf("retry values not applied: total=%d used=%d", idx.DiskTotalRoot, idx.UsedDiskRoot)
	}
	if _, ok := utils.DiskUsageCache.Get(cacheKey); !ok {
		t.Fatal("successful retry was not cached")
	}
}

func TestRefreshIndexUsageFirstMeasurementFailure(t *testing.T) {
	idx := &Index{Source: settings.Source{Name: "usage-first-failure", Path: "/source"}}
	cacheKey := "usageCache-usage-first-failure"
	utils.DiskUsageCache.Delete(cacheKey)
	t.Cleanup(func() { utils.DiskUsageCache.Delete(cacheKey) })
	if refreshIndexUsage(idx, "usage-first-failure", func(string) (fileutils.PartitionUsage, fileutils.PartitionUsage, error) {
		return fileutils.PartitionUsage{}, fileutils.PartitionUsage{}, errors.New("statfs failed")
	}) {
		t.Fatal("failed first measurement reported success")
	}
	if idx.DiskTotalRoot != 0 || idx.UsedDiskRoot != 0 {
		t.Fatalf("unexpected values after failed first measurement: total=%d used=%d", idx.DiskTotalRoot, idx.UsedDiskRoot)
	}
	if _, ok := utils.DiskUsageCache.Get(cacheKey); ok {
		t.Fatal("failed first measurement was marked as cached")
	}
}
