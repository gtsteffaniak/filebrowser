package sql

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"golang.org/x/text/unicode/norm"
)

func newSearchTestDB(t *testing.T, name string) *IndexDB {
	t.Helper()
	return newSearchTestDBWithFTS(t, name, true)
}

func newSearchTestDBWithFTS(t *testing.T, name string, fts bool) *IndexDB {
	t.Helper()
	dir := t.TempDir()
	cfg := testIndexSQLConfig(settings.IndexStartupIntegrityOff)
	cfg.FTS5 = fts
	pop := pushTestIndexConfig(t, dir, cfg)
	t.Cleanup(pop)
	db, _, err := NewIndexDB(name, "OFF", 1000, 32, false)
	if err != nil {
		t.Fatalf("NewIndexDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertSearchItem(t *testing.T, db *IndexDB, source, path, name string) {
	t.Helper()
	info := &iteminfo.FileInfo{
		Path: path,
		ItemInfo: iteminfo.ItemInfo{
			Name:    name,
			Type:    "text/plain",
			ModTime: time.Unix(1, 0),
		},
	}
	if err := db.InsertItem(source, path, info); err != nil {
		t.Fatalf("InsertItem(%s): %v", path, err)
	}
}

func runSearchItems(t *testing.T, db *IndexDB, source, scope string, filter *iteminfo.NameFilter) []string {
	t.Helper()
	rows, err := db.SearchItems(context.Background(), source, scope, false, filter)
	if err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var path, name string
		var size, createdTime, modTime int64
		var mimeType string
		var isDir, hasPreview bool
		if err := rows.Scan(&path, &name, &size, &createdTime, &modTime, &mimeType, &isDir, &hasPreview); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, path)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return got
}

func seedSearchItems(t *testing.T, db *IndexDB) {
	t.Helper()
	insertSearchItem(t, db, "s1", "/a/Report 2024.pdf", "Report 2024.pdf")
	insertSearchItem(t, db, "s1", "/a/my_file.txt", "my_file.txt")
	insertSearchItem(t, db, "s1", "/a/myXfile.txt", "myXfile.txt")
	insertSearchItem(t, db, "s1", "/a/abc.txt", "abc.txt")
	insertSearchItem(t, db, "s1", "/b/report.txt", "report.txt")
	insertSearchItem(t, db, "s2", "/a/report-other.txt", "report-other.txt")
}

func TestSearchItemsFTSDefault(t *testing.T) {
	db := newSearchTestDB(t, "search_fts_default")
	if !db.FTSReady() {
		t.Fatal("expected the FTS index to be ready")
	}
	seedSearchItems(t, db)

	filter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"report"}}, false, false)
	if filter == nil || !filter.UseFTS {
		t.Fatalf("expected an FTS filter, got %#v", filter)
	}
	got := runSearchItems(t, db, "s1", "/", filter)
	want := []string{"/a/Report 2024.pdf", "/b/report.txt"}
	if !sameSet(got, want) {
		t.Fatalf("default search got %v, want %v", got, want)
	}

	// The LIKE prefilter treats '_' as a wildcard; the exact lower(name) GLOB must remove
	// the false positive myXfile.txt.
	filter = iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"my_file"}}, false, false)
	got = runSearchItems(t, db, "s1", "/", filter)
	want = []string{"/a/my_file.txt"}
	if !sameSet(got, want) {
		t.Fatalf("underscore search got %v, want %v", got, want)
	}

	// Scope is respected.
	filter = iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"report"}}, false, false)
	got = runSearchItems(t, db, "s1", "/b/", filter)
	want = []string{"/b/report.txt"}
	if !sameSet(got, want) {
		t.Fatalf("scoped search got %v, want %v", got, want)
	}
}

func TestSearchItemsCaseExactAndWildcard(t *testing.T) {
	db := newSearchTestDB(t, "search_fts_modes")
	seedSearchItems(t, db)

	// case:exact is case-sensitive.
	exact := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{
		Terms:      []string{"Report"},
		Conditions: map[string]bool{"exact": true},
	}, false, false)
	got := runSearchItems(t, db, "s1", "/", exact)
	want := []string{"/a/Report 2024.pdf"}
	if !sameSet(got, want) {
		t.Fatalf("case:exact got %v, want %v", got, want)
	}

	// Wildcard stays on the legacy (case-insensitive) path.
	wild := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"report*"}}, true, false)
	if wild == nil || wild.UseFTS {
		t.Fatalf("wildcard should use the legacy path, got %#v", wild)
	}
	got = runSearchItems(t, db, "s1", "/", wild)
	want = []string{"/a/Report 2024.pdf", "/b/report.txt"}
	if !sameSet(got, want) {
		t.Fatalf("wildcard got %v, want %v", got, want)
	}

	// Too short for trigrams => legacy path, still correct.
	short := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"ab"}}, false, false)
	if short == nil || short.UseFTS {
		t.Fatalf("short term should use the legacy path, got %#v", short)
	}
	got = runSearchItems(t, db, "s1", "/", short)
	want = []string{"/a/abc.txt"}
	if !sameSet(got, want) {
		t.Fatalf("short search got %v, want %v", got, want)
	}
}

func TestSearchItemsMultiSource(t *testing.T) {
	db := newSearchTestDB(t, "search_fts_multi")
	seedSearchItems(t, db)

	filter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"report"}}, false, false)
	rows, err := db.SearchItemsMultiSource(context.Background(),
		[]string{"s1", "s2"}, map[string]string{"s1": "/", "s2": "/"}, false, filter)
	if err != nil {
		t.Fatalf("SearchItemsMultiSource: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var source, path, name string
		var size, ct, mt int64
		var mime string
		var isDir, hasPreview bool
		if err := rows.Scan(&source, &path, &name, &size, &ct, &mt, &mime, &isDir, &hasPreview); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, source+":"+path)
	}
	want := []string{"s1:/a/Report 2024.pdf", "s1:/b/report.txt", "s2:/a/report-other.txt"}
	if !sameSet(got, want) {
		t.Fatalf("multi-source got %v, want %v", got, want)
	}
}

// TestSearchItemsQueryPlan guards the planner fix: the FTS table must drive the query.
func TestSearchItemsQueryPlan(t *testing.T) {
	db := newSearchTestDB(t, "search_fts_plan")
	seedSearchItems(t, db)

	plan, err := db.ExplainQueryPlan(
		`SELECT i.path FROM index_items_fts f CROSS JOIN index_items i ON i.rowid = f.rowid
		 WHERE i.source = ? AND i.path GLOB ? AND f.spath LIKE ? AND f.name_fold LIKE ? AND i.name_fold GLOB ?`,
		"s1", "/%", "s1:/%", "%report%", "*report*",
	)
	if err != nil {
		t.Fatalf("ExplainQueryPlan: %v", err)
	}
	if !strings.Contains(plan, "VIRTUAL TABLE") {
		t.Fatalf("expected the FTS table to drive the query, plan:\n%s", plan)
	}
	if !strings.Contains(plan, "SEARCH i USING INTEGER PRIMARY KEY") {
		t.Fatalf("expected a rowid lookup into index_items, plan:\n%s", plan)
	}
}

func TestSearchItemsFTSHealthAfterDelete(t *testing.T) {
	db := newSearchTestDB(t, "search_fts_health")
	seedSearchItems(t, db)
	if err := db.checkFTSHealth(); err != nil {
		t.Fatalf("health before delete: %v", err)
	}
	if err := db.DeleteItem("s1", "/a/abc.txt", false); err != nil {
		t.Fatalf("DeleteItem: %v", err)
	}
	if err := db.checkFTSHealth(); err != nil {
		t.Fatalf("health after delete: %v", err)
	}
	// A name-changing upsert must also keep the index in sync.
	insertSearchItem(t, db, "s1", "/a/abc.txt", "renamed.txt")
	if err := db.checkFTSHealth(); err != nil {
		t.Fatalf("health after re-insert: %v", err)
	}
}

const (
	// unicodeNFCName is "ドンケツ" with the voiced katakana composed (NFC).
	unicodeNFCName = "\u30c9\u30f3\u30b1\u30c4"
	// unicodeNFDName is the same text decomposed: ト + combining voiced sound mark + ンケツ (NFD).
	unicodeNFDName = "\u30c8\u3099\u30f3\u30b1\u30c4"
)

func TestSearchItemsUnicodeNormalization(t *testing.T) {
	if norm.NFC.String(unicodeNFDName) != unicodeNFCName {
		t.Fatalf("test fixture mismatch: NFC(NFD) = %q, want %q", norm.NFC.String(unicodeNFDName), unicodeNFCName)
	}
	for _, tc := range []struct {
		name string
		fts  bool
	}{
		{"fts", true},
		{"nofts", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newSearchTestDBWithFTS(t, "search_unicode_"+tc.name, tc.fts)
			insertSearchItem(t, db, "s1", "/nfd/"+unicodeNFDName, unicodeNFDName)
			insertSearchItem(t, db, "s1", "/nfc/"+unicodeNFCName, unicodeNFCName)
			insertSearchItem(t, db, "s1", "/other/\u30c8\u30f3\u30b1\u30c4", "\u30c8\u30f3\u30b1\u30c4")
			insertSearchItem(t, db, "s1", "/other/\u30c9\u30f3\u30b1\u30bf", "\u30c9\u30f3\u30b1\u30bf")

			bothVoiced := []string{"/nfd/" + unicodeNFDName, "/nfc/" + unicodeNFCName}
			queries := []struct {
				term string
				want []string
			}{
				{unicodeNFCName, bothVoiced},
				{unicodeNFDName, bothVoiced},
				{"\u30f3\u30b1\u30c4", append(append([]string{}, bothVoiced...), "/other/\u30c8\u30f3\u30b1\u30c4")},
				{"\u30c8\u30f3\u30b1\u30c4", []string{"/other/\u30c8\u30f3\u30b1\u30c4"}},
				{"\u30c9\u30f3\u30b1\u30bf", []string{"/other/\u30c9\u30f3\u30b1\u30bf"}},
			}
			for _, q := range queries {
				filter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{q.term}}, false, false)
				if filter == nil {
					t.Fatalf("query %q: expected a filter", q.term)
				}
				if tc.fts && !filter.UseFTS {
					t.Fatalf("query %q: expected FTS filter, got %#v", q.term, filter)
				}
				if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, q.want) {
					t.Fatalf("query %q: got %v, want %v", q.term, got, q.want)
				}
			}

			// case:exact and wildcard paths also match canonically equivalent names.
			exact := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{
				Terms:      []string{unicodeNFDName},
				Conditions: map[string]bool{"exact": true},
			}, false, false)
			if got := runSearchItems(t, db, "s1", "/", exact); !sameSet(got, bothVoiced) {
				t.Fatalf("case:exact query got %v, want %v", got, bothVoiced)
			}
			wild := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{unicodeNFDName + "*"}}, true, false)
			if got := runSearchItems(t, db, "s1", "/", wild); !sameSet(got, bothVoiced) {
				t.Fatalf("wildcard query got %v, want %v", got, bothVoiced)
			}

			// Original stored name is preserved.
			item, err := db.GetItem("s1", "/nfd/"+unicodeNFDName)
			if err != nil {
				t.Fatalf("GetItem: %v", err)
			}
			if item.Name != unicodeNFDName {
				t.Fatalf("stored name = %q, want original NFD %q", item.Name, unicodeNFDName)
			}
			if tc.fts {
				if err := db.checkFTSHealth(); err != nil {
					t.Fatalf("FTS health: %v", err)
				}
			}
		})
	}
}

func TestSearchItemsUnicodeNormalizationMigration(t *testing.T) {
	dir := t.TempDir()
	pop := pushTestIndexConfig(t, dir, testIndexSQLConfig(settings.IndexStartupIntegrityOff))
	defer pop()

	dbDir := filepath.Join(dir, "sql")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dbDir, "index_search_unicode_migration.db")
	raw, err := sql.Open(SqliteDriver, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	oldSchema := `
	CREATE TABLE index_items (
		source TEXT NOT NULL,
		path TEXT NOT NULL,
		parent_path TEXT NOT NULL,
		name TEXT NOT NULL,
		size INTEGER NOT NULL,
		created_time INTEGER NOT NULL DEFAULT 0,
		mod_time INTEGER NOT NULL,
		type TEXT NOT NULL,
		is_dir BOOLEAN NOT NULL,
		is_hidden BOOLEAN NOT NULL,
		has_preview BOOLEAN NOT NULL,
		last_updated INTEGER NOT NULL DEFAULT 0,
		spath TEXT GENERATED ALWAYS AS (source || ':' || path) VIRTUAL,
		PRIMARY KEY (source, path)
	);
	CREATE VIRTUAL TABLE index_items_fts USING fts5(
		name, spath,
		content='index_items', content_rowid='rowid',
		tokenize='trigram', detail=none
	);
	CREATE TRIGGER index_items_fts_ai AFTER INSERT ON index_items BEGIN
		INSERT INTO index_items_fts(rowid, name, spath) VALUES (new.rowid, new.name, new.spath);
	END;
	CREATE TRIGGER index_items_fts_ad AFTER DELETE ON index_items BEGIN
		INSERT INTO index_items_fts(index_items_fts, rowid, name, spath) VALUES ('delete', old.rowid, old.name, old.spath);
	END;
	CREATE TRIGGER index_items_fts_au AFTER UPDATE OF name ON index_items
	WHEN old.name IS NOT new.name BEGIN
		INSERT INTO index_items_fts(index_items_fts, rowid, name, spath) VALUES ('delete', old.rowid, old.name, old.spath);
		INSERT INTO index_items_fts(rowid, name, spath) VALUES (new.rowid, new.name, new.spath);
	END;
	`
	if _, err := raw.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO index_items (source, path, parent_path, name, size, mod_time, type, is_dir, is_hidden, has_preview, last_updated) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"s1", "/nfd/"+unicodeNFDName, "/nfd/", unicodeNFDName, 0, 1, "directory", true, false, false, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO index_items (source, path, parent_path, name, size, mod_time, type, is_dir, is_hidden, has_preview, last_updated) VALUES ('s1', '/acc/` + unicodeAccentNFDName + `', '/acc/', '` + unicodeAccentNFDName + `', 0, 1, 'text/plain', false, false, false, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, _, err := NewIndexDB("search_unicode_migration", "OFF", 1000, 32, false)
	if err != nil {
		t.Fatalf("NewIndexDB: %v", err)
	}
	defer db.Close()
	if !db.FTSReady() {
		t.Fatal("expected FTS index to be ready after migration")
	}
	if err := db.checkFTSHealth(); err != nil {
		t.Fatalf("FTS health after migration: %v", err)
	}
	filter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{unicodeNFCName}}, false, false)
	if filter == nil || !filter.UseFTS {
		t.Fatalf("expected FTS filter, got %#v", filter)
	}
	got := runSearchItems(t, db, "s1", "/", filter)
	want := []string{"/nfd/" + unicodeNFDName}
	if !sameSet(got, want) {
		t.Fatalf("migrated search got %v, want %v", got, want)
	}
	foldFilter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"\u00e9cole"}}, false, false)
	if foldFilter == nil || !foldFilter.UseFTS {
		t.Fatalf("expected FTS filter for backfilled name_fold, got %#v", foldFilter)
	}
	if got := runSearchItems(t, db, "s1", "/", foldFilter); !sameSet(got, []string{"/acc/" + unicodeAccentNFDName}) {
		t.Fatalf("migrated folded search got %v, want [/acc/%s]", got, unicodeAccentNFDName)
	}
	item, err := db.GetItem("s1", "/nfd/"+unicodeNFDName)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if item.Name != unicodeNFDName {
		t.Fatalf("stored name = %q, want original NFD %q", item.Name, unicodeNFDName)
	}
}

const (
	unicodeAccentNFCName = "\u00c9cole.txt"
	unicodeAccentNFDName = "E\u0301cole.txt"
	unicodeAccentLower   = "\u00e9cole.txt"
)

func TestSearchItemsUnicodeCaseFolding(t *testing.T) {
	if norm.NFC.String(unicodeAccentNFDName) != unicodeAccentNFCName {
		t.Fatalf("test fixture mismatch: NFC(NFD) = %q, want %q", norm.NFC.String(unicodeAccentNFDName), unicodeAccentNFCName)
	}
	for _, tc := range []struct {
		name string
		fts  bool
	}{
		{"fts", true},
		{"nofts", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newSearchTestDBWithFTS(t, "search_fold_"+tc.name, tc.fts)
			insertSearchItem(t, db, "s1", "/nfd/"+unicodeAccentNFDName, unicodeAccentNFDName)
			insertSearchItem(t, db, "s1", "/nfc/"+unicodeAccentNFCName, unicodeAccentNFCName)
			insertSearchItem(t, db, "s1", "/lower/"+unicodeAccentLower, unicodeAccentLower)

			allThree := []string{
				"/nfd/" + unicodeAccentNFDName,
				"/nfc/" + unicodeAccentNFCName,
				"/lower/" + unicodeAccentLower,
			}
			for _, term := range []string{"\u00c9cole", "E\u0301cole", "\u00e9cole", "e\u0301cole"} {
				filter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{term}}, false, false)
				if filter == nil || !filter.ExactLower {
					t.Fatalf("term %q: expected a case-insensitive filter, got %#v", term, filter)
				}
				if tc.fts && !filter.UseFTS {
					t.Fatalf("term %q: expected FTS filter, got %#v", term, filter)
				}
				if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, allThree) {
					t.Fatalf("term %q: got %v, want %v", term, got, allThree)
				}
			}

			// The multi-source entry point applies the same folding.
			multiFilter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{unicodeAccentNFDName}}, false, false)
			rows, err := db.SearchItemsMultiSource(context.Background(),
				[]string{"s1"}, map[string]string{"s1": "/"}, false, multiFilter)
			if err != nil {
				t.Fatalf("SearchItemsMultiSource: %v", err)
			}
			var gotMulti []string
			for rows.Next() {
				var source, path, name string
				var size, ct, mt int64
				var mime string
				var isDir, hasPreview bool
				if scanErr := rows.Scan(&source, &path, &name, &size, &ct, &mt, &mime, &isDir, &hasPreview); scanErr != nil {
					rows.Close()
					t.Fatalf("scan: %v", scanErr)
				}
				gotMulti = append(gotMulti, source+":"+path)
			}
			rows.Close()
			var wantMulti []string
			for _, p := range allThree {
				wantMulti = append(wantMulti, "s1:"+p)
			}
			if !sameSet(gotMulti, wantMulti) {
				t.Fatalf("multi-source folded search got %v, want %v", gotMulti, wantMulti)
			}

			// case:exact stays case-sensitive after NFC normalization.
			for _, ec := range []struct {
				term string
				want []string
			}{
				{"\u00c9cole", []string{"/nfd/" + unicodeAccentNFDName, "/nfc/" + unicodeAccentNFCName}},
				{"E\u0301cole", []string{"/nfd/" + unicodeAccentNFDName, "/nfc/" + unicodeAccentNFCName}},
				{"\u00e9cole", []string{"/lower/" + unicodeAccentLower}},
			} {
				exact := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{
					Terms:      []string{ec.term},
					Conditions: map[string]bool{"exact": true},
				}, false, false)
				if exact == nil || exact.ExactLower {
					t.Fatalf("case:exact term %q: expected a case-sensitive filter, got %#v", ec.term, exact)
				}
				if got := runSearchItems(t, db, "s1", "/", exact); !sameSet(got, ec.want) {
					t.Fatalf("case:exact term %q: got %v, want %v", ec.term, got, ec.want)
				}
			}
		})
	}
}

func TestSearchItemsWildcardPreservesGlobClasses(t *testing.T) {
	db := newSearchTestDBWithFTS(t, "search_glob_class", false)
	insertSearchItem(t, db, "s1", "/e", "e")
	insertSearchItem(t, db, "s1", "/eacute", "\u00e9")
	insertSearchItem(t, db, "s1", "/E", "E")

	// [e + combining acute] means either character; it must not be composed to [é].
	filter := iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"[e\u0301]"}}, true, false)
	if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, []string{"/e", "/E"}) {
		t.Fatalf("wildcard class got %v, want [/e /E] (folded names)", got)
	}
	// A decomposed literal is normalized to NFC and matches the composited name.
	filter = iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"e\u0301"}}, true, false)
	if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, []string{"/eacute"}) {
		t.Fatalf("decomposed wildcard literal got %v, want [/eacute]", got)
	}
	// case:exact keeps class members case-sensitive.
	filter = iteminfo.NameFilterForSearch(iteminfo.SearchOptions{
		Terms:      []string{"[E]"},
		Conditions: map[string]bool{"exact": true},
	}, true, false)
	if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, []string{"/E"}) {
		t.Fatalf("case:exact wildcard class got %v, want [/E]", got)
	}

	// Canonically equivalent singleton class members are normalized so they match
	// the NFC name column: U+212B in a class matches a U+00C5 filename.
	insertSearchItem(t, db, "s1", "/angstrom", "\u00c5ngstrom")
	filter = iteminfo.NameFilterForSearch(iteminfo.SearchOptions{
		Terms:      []string{"[\u212b]ngstrom"},
		Conditions: map[string]bool{"exact": true},
	}, true, false)
	if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, []string{"/angstrom"}) {
		t.Fatalf("case:exact singleton class got %v, want [/angstrom]", got)
	}
	filter = iteminfo.NameFilterForSearch(iteminfo.SearchOptions{Terms: []string{"[\u212b]NGSTROM"}}, true, false)
	if got := runSearchItems(t, db, "s1", "/", filter); !sameSet(got, []string{"/angstrom"}) {
		t.Fatalf("folded singleton class got %v, want [/angstrom]", got)
	}
}

func TestSearchItemsWildcardExpandsClassRanges(t *testing.T) {
	db := newSearchTestDBWithFTS(t, "search_glob_class_ranges", false)
	// U+2127 INVERTED OHM SIGN is inside the U+2126..U+212B range and is
	// unchanged by NFC normalization and case folding.
	if nfc := norm.NFC.String("\u2127"); nfc != "\u2127" {
		t.Fatalf("test fixture mismatch: NFC(U+2127) = %q, want U+2127", nfc)
	}
	// U+212A (Kelvin sign) and U+212B (Angstrom sign) are stored as K and
	// U+00C5 in name_nfc, and k and U+00E5 in name_fold.
	insertSearchItem(t, db, "s1", "/inverted-ohm", "\u2127")
	insertSearchItem(t, db, "s1", "/kelvin", "\u212a")
	insertSearchItem(t, db, "s1", "/angstrom", "\u212b")
	insertSearchItem(t, db, "s1", "/upper-z", "Z")
	insertSearchItem(t, db, "s1", "/lower-z", "z")
	insertSearchItem(t, db, "s1", "/upper-a-grave", "\u00c0")
	insertSearchItem(t, db, "s1", "/lower-a-grave", "\u00e0")

	search := func(term string, exact bool) []string {
		opts := iteminfo.SearchOptions{Terms: []string{term}}
		if exact {
			opts.Conditions = map[string]bool{"exact": true}
		}
		filter := iteminfo.NameFilterForSearch(opts, true, false)
		if filter == nil {
			t.Fatalf("term %q: expected a filter", term)
		}
		return runSearchItems(t, db, "s1", "/", filter)
	}

	tests := []struct {
		name  string
		term  string
		exact bool
		want  []string
	}{
		// The written range is expanded to its normalized member set: U+2126
		// normalizes to U+03A9, U+2127 stays itself, U+212A becomes K, and
		// U+212B becomes U+00C5.
		{"exact ohm range", "[\u2126-\u212b]", true, []string{"/inverted-ohm", "/kelvin", "/angstrom"}},
		{"exact kelvin range", "[\u212a-\u212b]", true, []string{"/kelvin", "/angstrom"}},
		{"folded kelvin range", "[\u212a-\u212b]", false, []string{"/kelvin", "/angstrom"}},
		// The negated range excludes the stored NFC names K and U+00C5.
		{"exact negated kelvin range", "[^\u212a-\u212b]", true, []string{"/inverted-ohm", "/upper-z", "/lower-z", "/upper-a-grave", "/lower-a-grave"}},
		// Range members are folded per rune so the folded pattern matches
		// name_fold: [U+00C0-U+00D6] folds to [U+00E0-U+00F6], which includes
		// the folded Angstrom sign U+00E5 as well as U+00E0.
		{"folded accented range", "[\u00c0-\u00d6]", false, []string{"/angstrom", "/upper-a-grave", "/lower-a-grave"}},
		{"exact accented range", "[\u00c0-\u00d6]", true, []string{"/angstrom", "/upper-a-grave"}},
		// ASCII letter ranges still fold so [A-Z] matches lowercase names.
		{"folded ascii range", "[A-Z]", false, []string{"/kelvin", "/upper-z", "/lower-z"}},
		// Reversed ranges follow SQLite GLOB and match only their lower endpoint.
		{"exact reversed range", "[Z-A]", true, []string{"/upper-z"}},
		{"folded reversed range", "[Z-A]", false, []string{"/upper-z", "/lower-z"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := search(tt.term, tt.exact); !sameSet(got, tt.want) {
				t.Fatalf("BuildNameGlobPattern(%q, exact=%v) matched %v, want %v", tt.term, tt.exact, got, tt.want)
			}
		})
	}
}

func TestSearchItemsWildcardClassSyntaxMembers(t *testing.T) {
	db := newSearchTestDBWithFTS(t, "search_glob_class_syntax", false)
	for _, item := range []struct{ path, name string }{
		{"/caret", "^"},
		{"/backslash", "\\"},
		{"/underscore", "_"},
		{"/rbracket", "]"},
		{"/dash", "-"},
		{"/letter-a", "a"},
		{"/letter-b", "b"},
		{"/digit-zero", "0"},
	} {
		insertSearchItem(t, db, "s1", item.path, item.name)
	}

	search := func(term string, exact bool) []string {
		opts := iteminfo.SearchOptions{Terms: []string{term}}
		if exact {
			opts.Conditions = map[string]bool{"exact": true}
		}
		filter := iteminfo.NameFilterForSearch(opts, true, false)
		if filter == nil {
			t.Fatalf("term %q: expected a filter", term)
		}
		return runSearchItems(t, db, "s1", "/", filter)
	}

	// [A-z] folds to a member set containing ']', '^', '[', and '\\' that is
	// re-emitted with ']' first and '^' last so GLOB keeps them literal.
	if got, want := search("[A-z]", false),
		[]string{"/caret", "/backslash", "/underscore", "/rbracket", "/letter-a", "/letter-b"}; !sameSet(got, want) {
		t.Fatalf("folded [A-z] matched %v, want %v", got, want)
	}
	// A literal '-' followed by a non-']' rune is a range separator in GLOB;
	// re-emitting '-' first keeps it literal.
	if got, want := search("[A-Z-0]", false),
		[]string{"/dash", "/digit-zero", "/letter-a", "/letter-b"}; !sameSet(got, want) {
		t.Fatalf("folded [A-Z-0] matched %v, want %v", got, want)
	}
	if got, want := search("[a^-]", true), []string{"/dash", "/letter-a", "/caret"}; !sameSet(got, want) {
		t.Fatalf("exact [a^-] matched %v, want %v", got, want)
	}
	// A leading ']' is a literal member, and the following '-' stays literal
	// because no member precedes it.
	if got, want := search("[]-a]", false), []string{"/rbracket", "/dash", "/letter-a"}; !sameSet(got, want) {
		t.Fatalf("folded []-a] matched %v, want %v", got, want)
	}
}

func TestSearchItemsWildcardDecomposedNamesCountNFCRunes(t *testing.T) {
	db := newSearchTestDBWithFTS(t, "search_glob_nfc_width", false)
	nfd := "e\u0301.txt"
	nfc := "\u00e9.txt"
	insertSearchItem(t, db, "s1", "/nfd/"+nfd, nfd)
	insertSearchItem(t, db, "s1", "/nfc/"+nfc, nfc)
	both := []string{"/nfd/" + nfd, "/nfc/" + nfc}

	search := func(term string, exact bool) []string {
		opts := iteminfo.SearchOptions{Terms: []string{term}}
		if exact {
			opts.Conditions = map[string]bool{"exact": true}
		}
		filter := iteminfo.NameFilterForSearch(opts, true, false)
		if filter == nil {
			t.Fatalf("term %q: expected a filter", term)
		}
		return runSearchItems(t, db, "s1", "/", filter)
	}

	// Names are matched in NFC, so '?' counts one normalized character: both
	// the decomposed and composed filenames match ?.txt, not ??.txt.
	for _, exact := range []bool{true, false} {
		if got := search("?.txt", exact); !sameSet(got, both) {
			t.Fatalf("?.txt (exact=%v) matched %v, want %v", exact, got, both)
		}
		if got := search("??.txt", exact); len(got) != 0 {
			t.Fatalf("??.txt (exact=%v) matched %v, want no matches", exact, got)
		}
	}
	// A class member is one normalized rune: [é] matches, while the decomposed
	// two-rune class [e + combining acute] matches neither stored name.
	if got := search("[\u00e9].txt", true); !sameSet(got, both) {
		t.Fatalf("[\u00e9].txt matched %v, want %v", got, both)
	}
	if got := search("[e\u0301].txt", true); len(got) != 0 {
		t.Fatalf("decomposed class matched %v, want no matches", got)
	}
}

func sameSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	set := make(map[string]int, len(got))
	for _, g := range got {
		set[g]++
	}
	for _, w := range want {
		set[w]--
		if set[w] < 0 {
			return false
		}
	}
	return true
}
