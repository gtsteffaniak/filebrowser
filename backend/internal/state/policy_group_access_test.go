package state

import (
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestApplyConfigGroupAccess_UpsertsBindingsWithoutMembers(t *testing.T) {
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
			GroupAccess: map[string]settings.GroupAccessActions{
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
	if err := applyConfigGroupAccess(); err != nil {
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
		t.Fatal("yaml groupAccess must not add members")
	}
	if err := SetGroupMembers("staff", []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	if !UserHasBoundSources(alice.ID) {
		t.Fatal("expected access after local membership")
	}
}

func TestApplyConfigGroupAccess_EmptySkipped(t *testing.T) {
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

	if err := applyConfigGroupAccess(); err != nil {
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
