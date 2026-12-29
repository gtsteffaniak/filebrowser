package state

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
)

func TestStripImplicitSourceGrants_RemovesAdminMigratedBinding(t *testing.T) {
	adminGID := "g-admin"
	migGID := "g-mig"
	srcID := "src-1"
	adminUID := "1"
	snap := &access.PolicySnapshot{
		Groups: []access.AccessGroup{
			{ID: adminGID, Name: access.AdministratorsGroup, Origin: access.OriginSystem},
			{ID: migGID, Name: "migrated-1", Origin: access.OriginMigration},
		},
		Memberships: []access.AccessMembership{
			{UserID: adminUID, GroupID: adminGID, Provenance: access.OriginSystem},
			{UserID: adminUID, GroupID: migGID, Provenance: access.OriginMigration},
		},
		Bindings: []access.AccessBinding{
			{ID: "b-admin", SourceID: srcID, GroupID: adminGID, RootTemplate: "/"},
			{ID: "b-mig", SourceID: srcID, GroupID: migGID, RootTemplate: "/", Actions: access.FileActions{Read: true}},
		},
	}
	if !stripImplicitSourceGrants(snap) {
		t.Fatal("expected strip to change policy")
	}
	if len(snap.Bindings) != 0 {
		t.Fatalf("admin must not keep implicit source bindings, got %+v", snap.Bindings)
	}
	if len(snap.Memberships) != 1 || snap.Memberships[0].GroupID != adminGID {
		t.Fatalf("admin should remain only in Administrators, got %+v", snap.Memberships)
	}
	for _, g := range snap.Groups {
		if g.ID == migGID {
			t.Fatal("empty migrated group should be removed")
		}
	}
}

func TestStripImplicitSourceGrants_KeepsNonAdminMigratedBinding(t *testing.T) {
	snap := &access.PolicySnapshot{
		Groups: []access.AccessGroup{
			{ID: "g-admin", Name: access.AdministratorsGroup, Origin: access.OriginSystem},
			{ID: "g-mig", Name: "migrated-1", Origin: access.OriginMigration},
		},
		Memberships: []access.AccessMembership{
			{UserID: "1", GroupID: "g-admin", Provenance: access.OriginSystem},
			{UserID: "2", GroupID: "g-mig", Provenance: access.OriginMigration},
		},
		Bindings: []access.AccessBinding{
			{ID: "b-mig", SourceID: "src-1", GroupID: "g-mig", RootTemplate: "/"},
		},
	}
	stripImplicitSourceGrants(snap)
	if len(snap.Bindings) != 1 || snap.Bindings[0].ID != "b-mig" {
		t.Fatalf("non-admin migrated binding must remain, got %+v", snap.Bindings)
	}
}
