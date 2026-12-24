package sql

import (
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
)

func TestDeleteStaleItems(t *testing.T) {
	db := newSearchTestDB(t, "stale_items")

	const day = 24 * time.Hour
	items := []struct {
		path string
		age  time.Duration
		keep bool
	}{
		{"/", 2 * day, true},
		{"/root.txt", 2 * day, true},
		{"/docs/", 0, true},
		{"/docs/fresh.txt", 0, true},
		{"/docs/unchanged.txt", StaleItemMaxAge - day, true},
		{"/docs/expired.txt", StaleItemMaxAge + day, false},
		{"/removed/orphan.txt", 2 * day, false},
		{"/removed/sub/", 2 * day, false},
		{"/new/fresh-orphan.txt", 0, true},
	}
	for _, item := range items {
		info := &iteminfo.FileInfo{Path: item.path, ItemInfo: iteminfo.ItemInfo{Name: item.path, Type: "text/plain"}}
		if item.path[len(item.path)-1] == '/' {
			info.Type = "directory"
		}
		if err := db.InsertItem("src", item.path, info); err != nil {
			t.Fatalf("InsertItem(%s): %v", item.path, err)
		}
		if _, err := db.Exec("UPDATE index_items SET last_updated = ? WHERE path = ?", time.Now().Add(-item.age).Unix(), item.path); err != nil {
			t.Fatalf("set age of %s: %v", item.path, err)
		}
	}
	// A folder with the same path in another source is not the parent.
	if err := db.InsertItem("other", "/removed/", &iteminfo.FileInfo{Path: "/removed/", ItemInfo: iteminfo.ItemInfo{Type: "directory"}}); err != nil {
		t.Fatal(err)
	}

	deleted, err := db.DeleteStaleItems(cleanupInterval, StaleItemMaxAge)
	if err != nil {
		t.Fatalf("DeleteStaleItems: %v", err)
	}
	if deleted != 3 {
		t.Errorf("deleted %d items, want 3", deleted)
	}
	for _, item := range items {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM index_items WHERE source = 'src' AND path = ?", item.path).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if kept := count == 1; kept != item.keep {
			t.Errorf("%s (not refreshed for %v): kept = %v, want %v", item.path, item.age, kept, item.keep)
		}
	}
}
