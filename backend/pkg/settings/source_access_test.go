package settings_test

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestEffectiveSourceFilePermissions_nilUsesBuiltin(t *testing.T) {
	got := settings.EffectiveSourceFilePermissions(nil)
	builtin := settings.BuiltinDefaultSourceFilePermissions()
	if got != builtin {
		t.Fatalf("nil pointer: %+v want %+v", got, builtin)
	}
}

func TestEffectiveSourceFilePermissions_explicitDenyAllPreserved(t *testing.T) {
	deny := users.DenyAllSourceFilePermissions()
	got := settings.EffectiveSourceFilePermissions(&deny)
	if got.View || got.Download || got.Modify || got.Create || got.Delete {
		t.Fatalf("deny-all should stay false: %+v", got)
	}
}

func TestApplySourceAccessDefaultsToAllSources(t *testing.T) {
	settings.Config = settings.SetDefaults(true)
	settings.Config.Server.Sources = []*settings.Source{
		{Path: "/a", Name: "a"},
		{Path: "/b", Name: "b"},
	}
	perms := users.SourceFilePermissions{View: true, Modify: true}
	settings.ApplySourceAccessDefaultsToAllSources(perms)
	for _, src := range settings.Config.Server.Sources {
		if src.Config.DefaultPermissions == nil || !src.Config.DefaultPermissions.View || !src.Config.DefaultPermissions.Modify {
			t.Fatalf("source %s: %+v", src.Name, src.Config.DefaultPermissions)
		}
	}
}
