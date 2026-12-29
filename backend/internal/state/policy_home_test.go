package state

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestEffectiveScope_CreateUserDirHome(t *testing.T) {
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
	source := &settings.Source{
		Path: root,
		Name: "files",
		Config: settings.SourceConfig{
			CreateUserDir:    true,
			DefaultUserScope: "/",
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}
	settings.InitializeUserResolvers()
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "staff", access.FileActions{Read: true}, []string{"alice"}, true); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	scope, err := saved.GetScopeForSourcePath(root)
	if err != nil {
		t.Fatalf("GetScopeForSourcePath: %v", err)
	}
	if scope != "/alice" {
		t.Fatalf("effective scope=%q, want /alice", scope)
	}
	if len(saved.BackendScopes) > 0 && saved.BackendScopes[0].Scope != "/" {
		t.Fatalf("frozen json should stay /, got %q", saved.BackendScopes[0].Scope)
	}
	if err := files.MakeUserDirs(&saved, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "alice")); err != nil {
		t.Fatalf("home dir: %v", err)
	}
}

func TestEffectiveScope_IgnoresDeprecatedDefaultUserScope(t *testing.T) {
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
	source := &settings.Source{
		Path: root,
		Name: "files",
		Config: settings.SourceConfig{
			CreateUserDir:    true,
			DefaultUserScope: "/students",
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}
	settings.InitializeUserResolvers()
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "staff", access.FileActions{Read: true}, []string{"alice"}, true); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	scope, err := saved.GetScopeForSourcePath(root)
	if err != nil {
		t.Fatalf("GetScopeForSourcePath: %v", err)
	}
	if scope != "/alice" {
		t.Fatalf("deprecated defaultUserScope must not prefix home, got %q", scope)
	}
}

func TestEffectiveScope_PreservesMigratedHome(t *testing.T) {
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
	source := &settings.Source{
		Path: root,
		Name: "files",
		Config: settings.SourceConfig{
			CreateUserDir: true,
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}
	settings.InitializeUserResolvers()
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}

	alice := &users.User{
		FrontendUser: users.FrontendUser{Username: "alice"},
		BackendScopes: []users.BackendScope{
			{Path: root, Scope: "/students/alice"},
		},
	}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "staff", access.FileActions{Read: true}, []string{"alice"}, true); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	scope, err := saved.GetScopeForSourcePath(root)
	if err != nil {
		t.Fatalf("GetScopeForSourcePath: %v", err)
	}
	if scope != "/students/alice" {
		t.Fatalf("migrated home=%q, want /students/alice", scope)
	}
	if len(saved.BackendScopes) == 0 || saved.BackendScopes[0].Scope != "/students/alice" {
		t.Fatalf("frozen json rewritten: %#v", saved.BackendScopes)
	}
}

func TestReplaceGroupMembersRevokesPolicyAccess(t *testing.T) {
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
	source := &settings.Source{
		Path: root,
		Name: "files",
		Config: settings.SourceConfig{
			CreateUserDir:    true,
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
	if err := UpsertSourceBinding("files", "staff", access.FileActions{Read: true}, []string{"alice"}, true); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saved.GetScopeForSourcePath(root); err != nil {
		t.Fatalf("alice should have access: %v", err)
	}
	if err = SetGroupMembers("staff", []string{}); err != nil {
		t.Fatal(err)
	}
	saved, err = GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saved.GetScopeForSourcePath(root); err == nil {
		t.Fatal("removed member must not keep source access")
	}
}
