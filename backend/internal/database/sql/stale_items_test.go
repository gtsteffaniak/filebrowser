package sql

import (
	"slices"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestDeleteStaleItems(t *testing.T) {
	db := newSearchTestDB(t, "stale_items")

	const day = 24 * time.Hour
	items := []struct {
		source string
		path   string
		age    time.Duration
		keep   bool
	}{
		{"src", "/", 4 * day, true},
		{"src", "/root.txt", 4 * day, true},
		{"src", "/docs/", 0, true},
		{"src", "/docs/fresh.txt", 0, true},
		{"src", "/docs/unchanged.txt", StaleItemMaxAge - time.Hour, true},
		{"src", "/docs/expired.txt", StaleItemMaxAge + time.Hour, false},
		{"src", "/removed/orphan.txt", 2 * day, false},
		{"src", "/removed/sub/", 2 * day, false},
		{"src", "/removed/sub/deep/", 2 * day, false},
		{"src", "/removed/sub/deep/orphan.txt", 2 * day, false},
		{"src", "/new/fresh-orphan.txt", 0, true},
		// A folder with the same path in another source is not the parent.
		{"src2", "/removed/", 0, true},
		{"gone", "/", 2 * day, false},
		{"gone", "/old.txt", 2 * day, false},
		{"gone", "/fresh.txt", 0, true},
	}
	want := 0
	for _, item := range items {
		if !item.keep {
			want++
		}
		info := &iteminfo.FileInfo{Path: item.path, ItemInfo: iteminfo.ItemInfo{Name: item.path, Type: "text/plain"}}
		if item.path[len(item.path)-1] == '/' {
			info.Type = "directory"
		}
		if err := db.InsertItem(item.source, item.path, info); err != nil {
			t.Fatalf("InsertItem(%s, %s): %v", item.source, item.path, err)
		}
		if _, err := db.Exec("UPDATE index_items SET last_updated = ? WHERE source = ? AND path = ?", time.Now().Add(-item.age).Unix(), item.source, item.path); err != nil {
			t.Fatalf("set age of %s %s: %v", item.source, item.path, err)
		}
	}

	deleted, err := db.DeleteStaleItems(day, []string{"src", "src2"})
	if err != nil {
		t.Fatalf("DeleteStaleItems: %v", err)
	}
	if deleted != want {
		t.Errorf("deleted %d items, want %d", deleted, want)
	}
	for _, item := range items {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM index_items WHERE source = ? AND path = ?", item.source, item.path).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if kept := count == 1; kept != item.keep {
			t.Errorf("%s %s (not refreshed for %v): kept = %v, want %v", item.source, item.path, item.age, kept, item.keep)
		}
	}

	// Without indexed sources, only the age counts.
	if _, err := db.DeleteStaleItems(day, nil); err != nil {
		t.Fatalf("DeleteStaleItems without sources: %v", err)
	}
	var old int
	if err := db.QueryRow("SELECT COUNT(*) FROM index_items WHERE last_updated < ?", time.Now().Add(-day).Unix()).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if old != 0 {
		t.Errorf("%d old items left, want none", old)
	}
}

func TestIndexedSources(t *testing.T) {
	previous := settings.Config.Server.Sources
	t.Cleanup(func() { settings.Config.Server.Sources = previous })

	disabled := &settings.Source{Name: "disabled"}
	disabled.Config.ResolvedRules.IndexingDisabled = true
	settings.Config.Server.Sources = []*settings.Source{{Name: "a"}, disabled, {Name: "b"}}

	if got := indexedSources(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("indexedSources() = %v, want [a b]", got)
	}
}
