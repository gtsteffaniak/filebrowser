package sqldb

import (
	"path/filepath"
	"testing"
)

func TestListAllSharesToleratesNullPasswordHash(t *testing.T) {
	store, _, err := NewSQLStore(filepath.Join(t.TempDir(), "null-password.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if _, execErr := store.db.Exec(`INSERT OR IGNORE INTO users (user_id, username, perm_api, perm_admin, perm_realtime, user_data)
		VALUES ('1', 'owner', 0, 0, 0, '{}')`); execErr != nil {
		t.Fatal(execErr)
	}
	if _, execErr := store.db.Exec(`
		INSERT INTO shares (hash, alias, user_id, source, path, expire, downloads, password_hash, share_settings, version)
		VALUES ('null-pw', '', '1', '/tmp', '/f', 0, 0, NULL, '{"shareType":"normal"}', 1)`); execErr != nil {
		t.Fatal(execErr)
	}

	links, err := store.ListAllShares()
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].PasswordHash != "" {
		t.Fatalf("shares = %#v", links)
	}
}