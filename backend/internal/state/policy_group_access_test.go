package state

import (
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestApplyConfigAccessGroups_UpsertsBindingsWithoutMembers(t *testing.T) {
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
				"staff": {Read: true, Download: true},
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
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}

	bindings, err := ListSourceBindings("files")
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Group != "staff" {
		t.Fatalf("bindings=%#v", bindings)
	}
	if !bindings[0].Actions.Read || !bindings[0].Actions.Download || bindings[0].Actions.Create {
		t.Fatalf("actions=%#v", bindings[0].Actions)
	}
	if UserHasBoundSources(alice.ID) {
		t.Fatal("yaml accessGroups must not add members")
	}
	if err := SetGroupMembers("staff", []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	if !UserHasBoundSources(alice.ID) {
		t.Fatal("expected access after local membership")
	}
}

func TestApplyConfigAccessGroups_EmptySkipped(t *testing.T) {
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

	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	bindings, err := ListSourceBindings("files")
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 0 {
		t.Fatalf("expected no bindings, got %#v", bindings)
	}
}

func TestApplyConfigAccessGroups_UpdatesProviderGroupOnRestart(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	source := &settings.Source{
		Path: root,
		Name: "files",
		Config: settings.SourceConfig{
			AccessGroups: map[string]settings.AccessGroupActions{
				"staff": {Read: true, Download: true, Create: true, Modify: true, Delete: true},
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
	if err := SyncProviderMemberships(alice.ID, access.OriginOIDC, "", []string{"staff"}, true); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "staff", access.FileActions{
		Read: true, Download: true, Create: true, Modify: true, Delete: true,
	}, nil, false); err != nil {
		t.Fatal(err)
	}
	before, err := ListSourceBindings("files")
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 1 {
		t.Fatalf("bindings=%#v", before)
	}
	groupID := before[0].GroupID
	if before[0].Origin != access.OriginOIDC && before[0].Origin != access.OriginLocal {
		t.Fatalf("origin=%s", before[0].Origin)
	}
	_ = Close()

	source.Config.AccessGroups = map[string]settings.AccessGroupActions{
		"staff": {Read: true},
	}
	if _, err = Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })
	InstallProductionPolicyAccessForTest(t)

	settings.Config.Server.Sources = []*settings.Source{source}
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"files": source}
	if err = InitAccessPolicy(); err != nil {
		t.Fatal(err)
	}

	after, listErr := ListSourceBindings("files")
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(after) != 1 {
		t.Fatalf("bindings=%#v", after)
	}
	if after[0].GroupID != groupID {
		t.Fatalf("expected same group id %s got %s origin=%s", groupID, after[0].GroupID, after[0].Origin)
	}
	if !after[0].Actions.Read || after[0].Actions.Create || after[0].Actions.Delete {
		t.Fatalf("reduced actions=%#v", after[0].Actions)
	}
}

func TestYamlDefaultEnabled_GrantsWithoutBinding(t *testing.T) {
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
			DefaultPermissions: users.SourceFilePermissions{
				View:     true,
				Download: true,
				Modify:   false,
				Create:   false,
				Delete:   false,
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
	if len(alice.BackendScopes) != 0 {
		t.Fatalf("defaultEnabled must not persist BackendScopes: %+v", alice.BackendScopes)
	}
	if !UserHasBoundSources(alice.ID) {
		t.Fatal("YAML defaultEnabled must grant the source")
	}
	scope, perms, ok := (policyAccessImpl{}).ResolveSource(alice.ID, alice.Username, root, "")
	if !ok || scope != "/" {
		t.Fatalf("resolve: ok=%v scope=%q", ok, scope)
	}
	if !perms.View || !perms.Download || perms.Modify || perms.Create || perms.Delete {
		t.Fatalf("defaultPermissions: %+v", perms)
	}
	d := DecideFileAccess(alice.ID, alice.Username, root, "/")
	if !d.OK || !d.Actions.Read || d.Actions.Modify {
		t.Fatalf("decide: %+v", d)
	}
}
