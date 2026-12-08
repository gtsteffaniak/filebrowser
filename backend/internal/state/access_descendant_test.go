package state

import (
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestDescendantDenied(t *testing.T) {
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	dbPath := filepath.Join(t.TempDir(), "descendant.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	source := "/data"
	settings.Config.Server.SourceMap = map[string]*settings.Source{
		source: {Path: source, Name: "data", Config: settings.SourceConfig{}},
	}

	actor := "actor"
	other := "other"
	parent := utils.IndexPathFromNormalized("/parent/", true)
	child := utils.IndexPathFromNormalized("/parent/hidden/", true)

	if err := AllowUser(source, parent, actor); err != nil {
		t.Fatal(err)
	}
	if err := DenyUser(source, child, actor); err != nil {
		t.Fatal(err)
	}
	if !DescendantDenied(source, parent, actor) {
		t.Fatal("expected descendant denial when child path denies actor")
	}

	if _, err := RemoveDenyUser(source, child, actor); err != nil {
		t.Fatal(err)
	}
	if err := AllowUser(source, child, actor); err != nil {
		t.Fatal(err)
	}
	if DescendantDenied(source, parent, actor) {
		t.Fatal("allow-only descendant rule should not block actor")
	}

	if _, err := RemoveAllowUser(source, child, actor); err != nil {
		t.Fatal(err)
	}
	if err := DenyUser(source, child, other); err != nil {
		t.Fatal(err)
	}
	if DescendantDenied(source, parent, actor) {
		t.Fatal("deny for another user should not block actor")
	}
	if !DescendantRulesExist(source, parent) {
		t.Fatal("expected descendant rules while other user is denied under parent")
	}
}
