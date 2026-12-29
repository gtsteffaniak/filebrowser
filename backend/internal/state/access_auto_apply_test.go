package state

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestCleanAccessGroupSourceName(t *testing.T) {
	if got := convertedDefaultPermissionsGroupName("playwright + files"); got != "defaultPermissions-playwright-files" {
		t.Fatalf("got %q", got)
	}
}

func TestConvertedDefaultActions_MapsYAMLViewToRead(t *testing.T) {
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
			DefaultEnabled: true,
			DefaultPermissions: &users.SourceFilePermissions{
				View: true, Download: false, Modify: true,
			},
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}
	CaptureYAMLDefaultPermissionSources()
	settings.ApplySourceAccessDefaultsToAllSources(settings.BuiltinDefaultSourceFilePermissions())
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	bindings, err := ListSourceBindings("files")
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Group != "defaultPermissions-files" {
		t.Fatalf("bindings=%#v", bindings)
	}
	if !bindings[0].Actions.Read || bindings[0].Actions.Download || !bindings[0].Actions.Modify {
		t.Fatalf("view must map to Read from YAML, not overlaid defaults: %#v", bindings[0].Actions)
	}
}

func TestAutoApply_SkipsUsersWithExistingBinding(t *testing.T) {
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
			DefaultEnabled: true,
			DefaultPermissions: &users.SourceFilePermissions{
				View: true, Download: true,
			},
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "basic", access.FileActions{Read: true}, []string{"alice"}, true); err != nil {
		t.Fatal(err)
	}
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	d := DecideFileAccess(alice.ID, alice.Username, root, "/")
	if !d.OK || !d.Actions.Read || d.Actions.Download {
		t.Fatalf("existing view-only binding must not gain auto-apply Download: %+v", d)
	}
}

func TestApplyConfigAccessGroups_AutoApplyExistingUser(t *testing.T) {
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
			DefaultEnabled: true,
			DefaultPermissions: &users.SourceFilePermissions{
				View: true, Download: true,
			},
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.GetScopeForSourcePath(root); err == nil {
		t.Fatal("user should not have the new source before conversion")
	}
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saved.GetScopeForSourcePath(root); err != nil {
		t.Fatalf("existing users must receive converted auto-apply membership: %v", err)
	}
}

func TestApplyConfigAccessGroups_AccessGroupsDefaultEnabled(t *testing.T) {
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
			AccessGroups: map[string]settings.AccessGroupActions{
				"staff": {Read: true, Download: true, DefaultEnabled: true},
			},
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if !UserHasBoundSources(alice.ID) {
		t.Fatal("accessGroups defaultEnabled must auto-apply membership")
	}
}

func TestApplyConfigAccessGroups_ConvertedNameCollision(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	a := t.TempDir()
	b := t.TempDir()
	srcA := &settings.Source{Path: a, Name: "Files", Config: settings.SourceConfig{DefaultEnabled: true}}
	srcB := &settings.Source{Path: b, Name: "files", Config: settings.SourceConfig{DefaultEnabled: true}}
	settings.Config.Server.Sources = []*settings.Source{srcA, srcB}
	settings.Config.Server.SourceMap = map[string]*settings.Source{a: srcA, b: srcB}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"Files": srcA, "files": srcB}

	err := applyConfigAccessGroups()
	if err == nil || !strings.Contains(err.Error(), "collides") {
		t.Fatalf("err=%v, want collision", err)
	}
}

func TestSyncProviderMemberships_DoesNotRevokeAutoApply(t *testing.T) {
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
			DefaultEnabled: true,
			DefaultPermissions: &users.SourceFilePermissions{
				View: true, Download: true,
			},
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if err := SyncProviderMemberships(alice.ID, access.OriginOIDC, "", nil, true); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saved.GetScopeForSourcePath(root); err != nil {
		t.Fatalf("auto-apply membership revoked by omitted IdP claim: %v", err)
	}
}

func TestApplyConfigAccessGroups_SkipsAdministratorsAutoApply(t *testing.T) {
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
			AccessGroups: map[string]settings.AccessGroupActions{
				access.AdministratorsGroup: {Read: true, DefaultEnabled: true},
			},
		},
	}
	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}

	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if policyUserIsAdmin(CurrentAccessPolicy(), access.PolicyUserID(alice.ID)) {
		t.Fatal("Administrators must not be auto-applied")
	}
}
