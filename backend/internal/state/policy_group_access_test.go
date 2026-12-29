package state

import (
	"path/filepath"
	"strings"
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
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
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
			DefaultPermissions: &users.SourceFilePermissions{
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

	if err := applyConfigAccessGroups(); err != nil {
		t.Fatal(err)
	}
	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	if len(alice.BackendScopes) != 0 {
		t.Fatalf("defaultEnabled must not persist BackendScopes: %+v", alice.BackendScopes)
	}
	bindings, err := ListSourceBindings("files")
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Group != "defaultPermissions-files" || !bindings[0].Actions.Read {
		t.Fatalf("converted binding=%#v", bindings)
	}
	if !UserHasBoundSources(alice.ID) {
		t.Fatal("converted defaultEnabled group must grant the source")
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

func TestApplyConfigAccessGroups_LocalPlusProviderSameName(t *testing.T) {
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
				"staff": {Read: true},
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
	if err := SyncProviderMemberships(alice.ID, access.OriginOIDC, "", []string{"staff"}, true); err != nil {
		t.Fatal(err)
	}
	if err := applyConfigAccessGroups(); err != nil {
		t.Fatalf("restart with local+oidc staff: %v", err)
	}
	bindings, err := ListSourceBindings("files")
	if err != nil {
		t.Fatal(err)
	}
	if len(bindings) != 1 || bindings[0].Origin != access.OriginLocal {
		t.Fatalf("want local staff binding, got %#v", bindings)
	}
}

func TestUpsertSourceBinding_ActionOnlyPreservesMembers(t *testing.T) {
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
	if err := UpsertSourceBinding("files", "staff", access.FileActions{Read: true}, []string{"alice"}, true); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("files", "STAFF", access.FileActions{Read: true, Download: true}, nil, false); err != nil {
		t.Fatal(err)
	}
	saved, err := GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saved.GetScopeForSourcePath(root); err != nil {
		t.Fatalf("action-only update wiped members: %v", err)
	}
}

func TestDeleteAccessGroup_ProtectsAdministratorsCase(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	admin := &users.User{
		FrontendUser: users.FrontendUser{
			Username:    "admin-protect",
			Permissions: users.Permissions{Admin: true},
		},
	}
	if err := CreateUser(admin, "password"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteGroup("administrators"); err == nil {
		t.Fatal("expected error deleting Administrators")
	}
}

func TestReplaceLocalMembers_PreservesProviderProvenance(t *testing.T) {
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
	if err := SyncProviderMemberships(alice.ID, access.OriginOIDC, "", []string{"staff"}, true); err != nil {
		t.Fatal(err)
	}
	if got := membershipProvenance(t, alice.ID, "staff", access.OriginLocal); got != access.OriginOIDC {
		t.Fatalf("local staff provenance=%q, want oidc", got)
	}
	if err := SetGroupMembers("staff", []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	if got := membershipProvenance(t, alice.ID, "staff", access.OriginLocal); got != access.OriginOIDC {
		t.Fatalf("save members overwrote provenance=%q", got)
	}
	if err := SetGroupMembers("staff", []string{}); err != nil {
		t.Fatal(err)
	}
	if got := membershipProvenance(t, alice.ID, "staff", access.OriginLocal); got == "" {
		t.Fatal("empty local save removed IdP membership")
	}
}

func membershipProvenance(t *testing.T, userID uint64, groupName, origin string) string {
	t.Helper()
	p := CurrentAccessPolicy()
	if p == nil {
		t.Fatal("no policy")
	}
	uid := access.PolicyUserID(userID)
	for _, m := range p.Memberships {
		if m.UserID != uid {
			continue
		}
		g, ok := p.GroupByID(m.GroupID)
		if !ok || !strings.EqualFold(g.Name, groupName) {
			continue
		}
		if origin != "" && g.Origin != origin {
			continue
		}
		return m.Provenance
	}
	return ""
}

func TestGrantedSourcePaths_FollowsConfigSourceOrder(t *testing.T) {
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", "")
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true

	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })
	InstallProductionPolicyAccessForTest(t)

	firstRoot := t.TempDir()
	secondRoot := t.TempDir()
	first := &settings.Source{Path: firstRoot, Name: "playwright-files"}
	second := &settings.Source{Path: secondRoot, Name: "docker"}
	settings.Config.Server.Sources = []*settings.Source{first, second}
	settings.Config.Server.SourceMap = map[string]*settings.Source{
		firstRoot:  first,
		secondRoot: second,
	}
	settings.Config.Server.NameToSource = map[string]*settings.Source{
		"playwright-files": first,
		"docker":           second,
	}
	if err := InitAccessPolicy(); err != nil {
		t.Fatal(err)
	}

	alice := &users.User{FrontendUser: users.FrontendUser{Username: "alice"}}
	if err := CreateUser(alice, "password"); err != nil {
		t.Fatal(err)
	}
	full := access.FileActions{Read: true, Download: true, Create: true, Modify: true, Delete: true}
	if err := UpsertSourceBinding("docker", "staff", full, []string{"alice"}, false); err != nil {
		t.Fatal(err)
	}
	if err := UpsertSourceBinding("playwright-files", "staff", full, []string{"alice"}, false); err != nil {
		t.Fatal(err)
	}

	got := grantedSourcePaths(alice.ID, alice.Username)
	if len(got) != 2 || got[0] != firstRoot || got[1] != secondRoot {
		t.Fatalf("source order want [%s %s], got %v", firstRoot, secondRoot, got)
	}
}
