package sql

import (
	"context"
	"database/sql"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func newWALSearchTestDB(t *testing.T, name string) *IndexDB {
	t.Helper()
	dir := t.TempDir()
	cfg := testIndexSQLConfig(settings.IndexStartupIntegrityOff)
	cfg.FTS5 = true
	cfg.WalMode = true
	pop := pushTestIndexConfig(t, dir, cfg)
	t.Cleanup(pop)
	db, _, err := NewIndexDB(name, "WAL", 1000, 32, false)
	if err != nil {
		t.Fatalf("NewIndexDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSyncSearchIndexKeepsFallbackWhenLegacyDropFails(t *testing.T) {
	db := newWALSearchTestDB(t, "search_legacy_drop")
	insertSearchItem(t, db, "s1", "/a/"+unicodeAccentNFDName, unicodeAccentNFDName)

	// Replace the current FTS table with the legacy schema (name, spath).
	if _, err := db.Exec(`
		DROP TRIGGER IF EXISTS index_items_fts_ai;
		DROP TRIGGER IF EXISTS index_items_fts_ad;
		DROP TRIGGER IF EXISTS index_items_fts_au;
		DROP TABLE IF EXISTS index_items_fts;
		CREATE VIRTUAL TABLE index_items_fts USING fts5(
			name, spath,
			content='index_items', content_rowid='rowid',
			tokenize='trigram', detail=none
		);
		CREATE TRIGGER index_items_fts_ai AFTER INSERT ON index_items BEGIN
			INSERT INTO index_items_fts(rowid, name, spath) VALUES (new.rowid, new.name, new.spath);
		END;
	`); err != nil {
		t.Fatalf("create legacy FTS table: %v", err)
	}
	db.ftsReady.Store(true)

	// Pin the pool to one connection with a short busy timeout, then hold the WAL
	// write lock from another connection so dropping the legacy table fails.
	db.DB().SetMaxOpenConns(1)
	db.DB().SetMaxIdleConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout = 100`); err != nil {
		t.Fatalf("set busy_timeout: %v", err)
	}
	blocker, err := sql.Open(SqliteDriver, db.Path())
	if err != nil {
		t.Fatalf("open blocker: %v", err)
	}
	defer blocker.Close()
	ctx := context.Background()
	lockConn, err := blocker.Conn(ctx)
	if err != nil {
		t.Fatalf("blocker conn: %v", err)
	}
	if _, err := lockConn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		lockConn.Close()
		t.Fatalf("acquire write lock: %v", err)
	}

	db.syncSearchIndex(true)
	if db.FTSReady() {
		_, _ = lockConn.ExecContext(ctx, `ROLLBACK`)
		lockConn.Close()
		t.Fatal("FTS should stay unready when dropping the legacy table fails")
	}
	if _, err := lockConn.ExecContext(ctx, `ROLLBACK`); err != nil {
		lockConn.Close()
		t.Fatalf("release write lock: %v", err)
	}
	lockConn.Close()
	if !db.ftsTableExists() || db.ftsHasColumn("name_nfc") {
		t.Fatal("legacy FTS table should remain after the failed drop")
	}

	// Writes and fallback search keep working while FTS is unready.
	insertSearchItem(t, db, "s1", "/b/report.txt", "report.txt")
	filter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{unicodeAccentNFDName}}, false, false)
	if filter == nil || !filter.UseFTS {
		t.Fatalf("expected a filter with an FTS prefilter, got %#v", filter)
	}
	if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, []string{"/a/" + unicodeAccentNFDName}) {
		t.Fatalf("fallback search got %v, want [/a/%s]", got, unicodeAccentNFDName)
	}

	// The next sync retries the drop through the column check and rebuilds.
	db.syncSearchIndex(true)
	if !db.FTSReady() {
		t.Fatal("expected FTS to become ready after the retry")
	}
	if !db.ftsHasColumn("name_nfc") || !db.ftsHasColumn("name_fold") {
		t.Fatal("expected rebuilt FTS table with name_nfc and name_fold columns")
	}
	if err := db.checkFTSHealth(); err != nil {
		t.Fatalf("FTS health after rebuild: %v", err)
	}
	if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, []string{"/a/" + unicodeAccentNFDName}) {
		t.Fatalf("rebuilt FTS search got %v, want [/a/%s]", got, unicodeAccentNFDName)
	}
}
