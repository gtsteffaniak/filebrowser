package sqldb

import (
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
)

func TestAccessPolicyTablesExistOnFreshDB(t *testing.T) {
	store := newGroupTestStore(t)
	var n int
	if err := store.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='access_bindings'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("access_bindings missing, count=%d", n)
	}
	var ver int
	if err := store.DB().QueryRow(`SELECT version FROM schema_version ORDER BY version DESC LIMIT 1`).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	if ver != currentSchemaVersion {
		t.Fatalf("schema_version=%d want %d (must not bump for v2.3 policy tables)", ver, currentSchemaVersion)
	}
}

func TestReplaceAccessPolicy_TransactionAndStaleRevision(t *testing.T) {
	store := newGroupTestStore(t)
	snap := &access.PolicySnapshot{
		Sources: []access.AccessSource{{ID: "s1", CanonicalPath: "/srv/a", DisplayName: "A", Active: true}},
		Groups:  []access.AccessGroup{{ID: "g1", Name: "staff", Origin: access.OriginLocal, ExternalKey: "staff"}},
		Memberships: []access.AccessMembership{
			{UserID: "1", GroupID: "g1", Provenance: access.OriginLocal},
		},
		Bindings: []access.AccessBinding{
			{ID: "b1", SourceID: "s1", GroupID: "g1", RootTemplate: "/", Actions: access.FileActions{Read: true}},
		},
	}
	if err := store.ReplaceAccessPolicy(0, snap, "1", "import"); err != nil {
		t.Fatalf("first replace: %v", err)
	}
	if snap.Meta.Revision != 1 || !snap.Meta.Initialized {
		t.Fatalf("meta: %+v", snap.Meta)
	}
	loaded, err := store.LoadAccessPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Meta.Revision != 1 || len(loaded.Bindings) != 1 {
		t.Fatalf("loaded: rev=%d bindings=%d", loaded.Meta.Revision, len(loaded.Bindings))
	}
	err = store.ReplaceAccessPolicy(0, snap, "1", "stale")
	if err == nil || !strings.Contains(err.Error(), "stale policy revision") {
		t.Fatalf("expected stale revision, got %v", err)
	}
	still, err := store.LoadAccessPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if still.Meta.Revision != 1 {
		t.Fatalf("failed write must keep revision 1, got %d", still.Meta.Revision)
	}
}
