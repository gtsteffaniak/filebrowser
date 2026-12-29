package state

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestFilterUsedProviderGroups(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Config.Auth.Methods.OidcAuth.AdminGroup = "admins"
	settings.Config.Auth.Methods.OidcAuth.UserGroups = []string{"staff"}
	got := FilterUsedProviderGroups(access.OriginOIDC, []string{"staff", "unrelated-directory-group", "admins"})
	hasStaff, hasAdmins := false, false
	for _, g := range got {
		if strings.EqualFold(g, "unrelated-directory-group") {
			t.Fatalf("imported unused IdP group: %v", got)
		}
		if strings.EqualFold(g, "staff") {
			hasStaff = true
		}
		if strings.EqualFold(g, "admins") {
			hasAdmins = true
		}
	}
	if !hasStaff || !hasAdmins {
		t.Fatalf("used groups=%v, want staff and admins", got)
	}
}

func TestSyncProviderMemberships_OmittedClaimRevokesUsedGroup(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	settings.Config.Auth.Methods.OidcAuth.UserGroups = []string{"staff"}

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })
	InstallProductionPolicyAccessForTest(t)

	root := t.TempDir()
	source := &settings.Source{
		Path: root,
		Name: "files",
		Config: settings.SourceConfig{
			DefaultUserScope: "/",
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}
	settings.InitializeUserResolvers()

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "staff", access.FileActions{Read: true}, []string{}, true); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if err = SyncProviderMemberships(saved.ID, access.OriginOIDC, "", []string{"staff"}, true); err != nil {
		t.Fatal(err)
	}
	saved, err = GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saved.GetScopeForSourcePath(root); err != nil {
		t.Fatalf("staff claim should grant access: %v", err)
	}
	if err = SyncProviderMemberships(saved.ID, access.OriginOIDC, "", nil, true); err != nil {
		t.Fatal(err)
	}
	saved, err = GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saved.GetScopeForSourcePath(root); err == nil {
		t.Fatal("empty claim must revoke used provider group access")
	}
}

func TestFilterUsedProviderGroups_PathACLDeny(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	settings.Config.Auth.Methods.OidcAuth.AdminGroup = ""
	settings.Config.Auth.Methods.OidcAuth.UserGroups = nil

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	root := t.TempDir()
	source := &settings.Source{Path: root, Name: "files"}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	if err := DenyGroup(root, utils.IndexPathFromNormalized("/secret", true), "secret"); err != nil {
		t.Fatal(err)
	}
	got := FilterUsedProviderGroups(access.OriginOIDC, []string{"secret", "unrelated-directory-group"})
	hasSecret := false
	for _, g := range got {
		if strings.EqualFold(g, "unrelated-directory-group") {
			t.Fatalf("unused IdP group kept: %v", got)
		}
		if strings.EqualFold(g, "secret") {
			hasSecret = true
		}
	}
	if !hasSecret {
		t.Fatalf("path-rule group missing from used set: %v", got)
	}
}

func TestSyncProviderMemberships_ProviderAndLocalSameName(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })
	InstallProductionPolicyAccessForTest(t)

	root := t.TempDir()
	source := &settings.Source{Path: root, Name: "files"}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "staff", access.FileActions{Read: true}, []string{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDb.EnsureAccessGroup(access.AccessGroup{
		Name:        "staff",
		Origin:      access.OriginOIDC,
		ExternalKey: "staff",
	}); err != nil {
		t.Fatal(err)
	}
	if err := reloadAccessPolicy(); err != nil {
		t.Fatal(err)
	}
	if err := SyncProviderMemberships(alice.ID, access.OriginOIDC, "", []string{"staff"}, true); err != nil {
		t.Fatalf("provider+local staff: %v", err)
	}
}

func TestSyncProviderMemberships_TwoLocalMatchesAmbiguous(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	if _, err := sqlDb.EnsureAccessGroup(access.AccessGroup{
		Name: "staff", Origin: access.OriginLocal, ExternalKey: "staff",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDb.EnsureAccessGroup(access.AccessGroup{
		Name: "staff", Origin: access.OriginMigration, ExternalKey: "staff-mig",
	}); err != nil {
		t.Fatal(err)
	}
	if err := reloadAccessPolicy(); err != nil {
		t.Fatal(err)
	}
	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	err := SyncProviderMemberships(alice.ID, access.OriginOIDC, "", []string{"staff"}, true)
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("err=%v, want ambiguous", err)
	}
}

func TestSyncUsedPathACLGroups_RevokesEverySpelling(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	root := t.TempDir()
	source := &settings.Source{Path: root, Name: "files"}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := DenyGroup(root, utils.IndexPathFromNormalized("/secret", true), "Team"); err != nil {
		t.Fatal(err)
	}
	if err := DenyGroup(root, utils.IndexPathFromNormalized("/other", true), "team"); err != nil {
		t.Fatal(err)
	}
	if err := AddUserToGroup("Team", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := AddUserToGroup("team", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := SyncUsedPathACLGroups("alice", access.OriginOIDC, nil); err != nil {
		t.Fatal(err)
	}
	members := GetGroupMembers()
	for _, name := range []string{"Team", "team"} {
		for _, u := range members[name] {
			if u == "alice" {
				t.Fatalf("%s still contains alice: %v", name, members)
			}
		}
	}
}
