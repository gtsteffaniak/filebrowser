package state

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes/bundled"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func openThemeTestDB(t *testing.T) {
	t.Helper()
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })
}

func TestSeededBundledThemes(t *testing.T) {
	openThemeTestDB(t)
	for _, id := range []string{themes.BundledDefaultID, themes.BundledReduceCornersID} {
		row, err := sqlDb.GetTheme(id)
		if err != nil {
			t.Fatalf("bundled %s: %v", id, err)
		}
		if !row.Bundled || row.Scope != themes.ScopeSystem {
			t.Fatalf("bundled theme %s has wrong scope", id)
		}
	}
	if err := InitThemes(); err != nil {
		t.Fatal(err)
	}
	again, err := sqlDb.GetTheme(themes.BundledDefaultID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Revision != 1 {
		t.Fatalf("second seed should be idempotent, revision=%d", again.Revision)
	}
}

func TestNormalizeThemeRef(t *testing.T) {
	openThemeTestDB(t)
	if got := NormalizeThemeRef("default"); got != themes.BundledDefaultID {
		t.Fatalf("default -> %s", got)
	}
	if got := NormalizeThemeRef("alternative"); got != themes.BundledReduceCornersID {
		t.Fatalf("alternative -> %s", got)
	}
	if got := NormalizeThemeRef(themes.BundledDefaultID); got != themes.BundledDefaultID {
		t.Fatalf("id passthrough %s", got)
	}
}

func TestCopyBundledThemesToPrivate(t *testing.T) {
	openThemeTestDB(t)
	owner := &users.User{FrontendUser: users.FrontendUser{Username: "theme-editor"}}
	if err := CreateUser(owner, ""); err != nil {
		t.Fatal(err)
	}
	actor, err := GetUserByUsername(owner.Username)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{themes.BundledDefaultID, themes.BundledReduceCornersID} {
		copy, err := CopyThemeToPrivate(&actor, id, "Copy of "+id)
		if err != nil {
			t.Fatalf("copy %s: %v", id, err)
		}
		if id == themes.BundledReduceCornersID && copy.Source != bundled.ReduceCornersCompatible {
			t.Fatal("copy lost the editable reduced corners CSS")
		}
		if copy.ReadOnly || copy.Bundled || copy.Scope != themes.ScopePrivate {
			t.Fatalf("copy of %s should be editable and private", id)
		}
	}
}

func TestCachedThemeFollowsOwnerAdminPermission(t *testing.T) {
	openThemeTestDB(t)
	owner := &users.User{FrontendUser: users.FrontendUser{Username: "theme-admin"}}
	owner.Permissions.Admin = true
	if err := CreateUser(owner, ""); err != nil {
		t.Fatal(err)
	}
	actor, err := GetUserByUsername(owner.Username)
	if err != nil {
		t.Fatal(err)
	}
	theme, err := CreatePrivateTheme(&actor, ThemeWriteInput{Name: "Remote", Source: `.a { background: url("https://example.com/a.png") }`})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := compiledCSS(theme.ID); err != nil {
		t.Fatal(err)
	}
	actor.Permissions.Admin = false
	if err := UpdateUser(&actor, "", "permissions"); err != nil {
		t.Fatal(err)
	}
	if css, _, err := compiledCSS(theme.ID); err == nil {
		t.Fatalf("demoted owner still gets cached CSS: %s", css)
	}
}

func TestDeleteThemeBlocksWhileThemeSelectionLockHeld(t *testing.T) {
	openThemeTestDB(t)
	admin := &users.User{FrontendUser: users.FrontendUser{Username: "theme-admin-del"}}
	admin.Permissions.Admin = true
	if err := CreateUser(admin, ""); err != nil {
		t.Fatal(err)
	}
	actor, err := GetUserByUsername(admin.Username)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := CreatePrivateTheme(&actor, ThemeWriteInput{Name: "Selectable", Source: `body { color: red; }`})
	if err != nil {
		t.Fatal(err)
	}
	sys, err := CopyThemeToSystem(&actor, priv.ID, "Shared system", priv.Revision)
	if err != nil {
		t.Fatal(err)
	}

	themeWriteMu.Lock()
	deleteDone := make(chan error, 1)
	go func() {
		deleteDone <- DeleteTheme(&actor, sys.ID, sys.Revision)
	}()
	time.Sleep(30 * time.Millisecond)
	select {
	case err := <-deleteDone:
		t.Fatalf("DeleteTheme should block while theme selection lock is held, got %v", err)
	default:
	}
	themeWriteMu.Unlock()

	select {
	case err := <-deleteDone:
		if err != nil {
			t.Fatalf("delete after lock release: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DeleteTheme did not finish after lock release")
	}
}

func TestEffectiveThemeLimitCached(t *testing.T) {
	openThemeTestDB(t)
	if got := EffectiveThemeLimit(0); got != themes.DefaultPrivateLimit {
		t.Fatalf("default limit %d want %d", got, themes.DefaultPrivateLimit)
	}
	if got := EffectiveThemeLimit(0); got != themes.DefaultPrivateLimit {
		t.Fatalf("cached default limit %d want %d", got, themes.DefaultPrivateLimit)
	}
}
