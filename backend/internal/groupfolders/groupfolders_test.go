package groupfolders

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func setupGroupFoldersTest(t *testing.T, sourcePath string, cfg settings.SourceConfig) *settings.Source {
	t.Helper()
	saved := settings.Config
	t.Cleanup(func() {
		state.Close()
		indexing.ClearTestIndices()
		settings.Config = saved
	})
	dbPath := filepath.Join(t.TempDir(), "groupfolders-test.sqlite")
	if _, err := state.Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	source := &settings.Source{Name: "Internal", Path: sourcePath, Config: cfg}
	settings.Config.Server.SourceMap = map[string]*settings.Source{sourcePath: source}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"Internal": source}
	settings.Config.Server.Sources = []*settings.Source{source}
	indexing.SetTestIndex("Internal", sourcePath)
	return source
}

func TestReconcileStartupCreatesDirsAndReconcilesMappings(t *testing.T) {
	root := filepath.Join(t.TempDir(), "internal")
	sourcePath := root
	cfg := settings.SourceConfig{
		DenyByDefault: true,
		CreateDir:     true,
		GroupFolders: settings.GroupFoldersConfig{
			Enabled:           true,
			CreateMissingDirs: true,
			DirMode:           "0770",
			Mappings: map[string]string{
				"org-asta":    "/AStA - Allgemein",
				"org-asta-it": "/AStA - Referat IT",
				"org-stupa":   "/StuPa - Allgemein",
			},
		},
	}
	setupGroupFoldersTest(t, sourcePath, cfg)
	// Mimic setupSources defaults.
	settings.Config.Server.SourceMap[sourcePath].Config.GroupFolders.DirMode = "0770"

	if err := ReconcileStartup(settings.Config); err != nil {
		t.Fatalf("ReconcileStartup: %v", err)
	}
	for _, rel := range []string{"AStA - Allgemein", "AStA - Referat IT", "StuPa - Allgemein"} {
		info, err := os.Stat(filepath.Join(root, rel))
		if err != nil || !info.IsDir() {
			t.Fatalf("expected directory %s: %v", rel, err)
		}
		if info.Mode().Perm() != 0o770 {
			t.Fatalf("expected mode 0770 for %s, got %o", rel, info.Mode().Perm())
		}
	}
	// The source refresh helper must not fail or panic for a registered index.
	for _, rel := range []string{"AStA - Allgemein", "AStA - Referat IT", "StuPa - Allgemein"} {
		if err := indexing.EnsureDirectoryIndexed("Internal", "/"+rel); err != nil {
			t.Fatalf("EnsureDirectoryIndexed(%s): %v", rel, err)
		}
	}
	if err := indexing.EnsureDirectoryIndexed("MissingSource", "/x"); err == nil {
		t.Fatal("expected error for missing source index")
	}

	// Add a manual rule and a manual rule on the same managed path is blocked by design;
	// manual rules on other paths must survive reconciliation.
	if err := state.AllowGroup(sourcePath, utils.IndexPathFromNormalized("/manual", true), "manual-group"); err != nil {
		t.Fatalf("manual AllowGroup: %v", err)
	}
	if !state.PathHasManagedRules(sourcePath, utils.IndexPathFromNormalized("/AStA - Allgemein", true)) {
		t.Fatal("expected managed rule flag")
	}

	// Remove StuPa mapping, add new mapping, and change an existing one.
	source := settings.Config.Server.SourceMap[sourcePath]
	source.Config.GroupFolders.Mappings = map[string]string{
		"org-asta":    "/AStA - Allgemein",
		"org-asta-it": "/AStA - IT",
		"org-new":     "/New Folder",
	}
	if err := ReconcileStartup(settings.Config); err != nil {
		t.Fatalf("second ReconcileStartup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "StuPa - Allgemein")); err != nil {
		t.Fatalf("stale directory should not be deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "AStA - IT")); err != nil {
		t.Fatalf("renamed mapping directory missing: %v", err)
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/StuPa - Allgemein", true)); ok {
		t.Fatal("stale config-managed rule should be removed")
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/AStA - Referat IT", true)); ok {
		t.Fatal("old mapped path rule should be removed")
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/manual", true)); !ok {
		t.Fatal("manual rule should be preserved")
	}
}

func TestProvisionForLoginFiltersClaimsAndRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	cfg := settings.SourceConfig{
		DenyByDefault: true,
		GroupFolders: settings.GroupFoldersConfig{
			Enabled:           true,
			CreateMissingDirs: true,
			DirMode:           "0770",
			Dynamic: settings.GroupFoldersDynamic{
				Enabled:      true,
				IncludeRegex: "^org-",
				PathTemplate: "/groups/{group}",
			},
			Mappings: map[string]string{
				"org-explicit": "/Explicit",
			},
		},
	}
	sourcePath := root
	setupGroupFoldersTest(t, sourcePath, cfg)

	groups := []string{
		"org-asta-it",
		"mail-asta-it",
		"org-explicit",
		"../etc",
		"org-../../secret",
		"org-a/b",
		"org-a\\b",
		"org-\x00evil",
	}
	ProvisionForLogin(settings.Config, groups)

	if info, err := os.Stat(filepath.Join(root, "groups", "org-asta-it")); err != nil || !info.IsDir() {
		t.Fatalf("expected dynamically provisioned dir: %v", err)
	}
	for _, rel := range []string{"groups/mail-asta-it", "groups/org-explicit", "groups/org-a"} {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Fatalf("unexpected directory %s (err=%v)", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "secret")); !os.IsNotExist(err) {
		t.Fatalf("traversal escaped source root: %v", err)
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/groups/org-asta-it", true)); !ok {
		t.Fatal("expected dynamic rule for org-asta-it")
	}
	if state.GroupHasManagedRules("mail-asta-it") {
		t.Fatal("excluded group must not receive managed rule")
	}
	rule, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/groups/org-asta-it", true))
	if !ok || len(rule.ManagedGroups) != 1 || rule.ManagedGroups[0] != "org-asta-it" {
		t.Fatalf("expected managed metadata, got %+v ok=%v", rule, ok)
	}
	// Explicit mapping group must not get a dynamic rule.
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/groups/org-explicit", true)); ok {
		t.Fatal("explicitly mapped group must skip dynamic provisioning")
	}
	// Idempotent concurrent calls must not fail or duplicate rules.
	done := make(chan struct{}, 2)
	for range 2 {
		go func() {
			ProvisionForLogin(settings.Config, []string{"org-asta-it"})
			done <- struct{}{}
		}()
	}
	<-done
	<-done
}

func TestReconcileStartupRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	sourcePath := root
	cfg := settings.SourceConfig{
		GroupFolders: settings.GroupFoldersConfig{
			Enabled:           true,
			CreateMissingDirs: true,
			DirMode:           "0755",
			Mappings: map[string]string{
				"org-evil": "/escape/sub",
			},
		},
	}
	setupGroupFoldersTest(t, sourcePath, cfg)
	_ = ReconcileStartup(settings.Config)
	if _, err := os.Stat(filepath.Join(outside, "sub")); !os.IsNotExist(err) {
		t.Fatalf("symlink escape created directory outside root: %v", err)
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/escape/sub", true)); ok {
		t.Fatal("unsafe mapping must not create access rule")
	}
}

func TestReconcileStartupDisabledRemovesConfigGrantsOnly(t *testing.T) {
	root := t.TempDir()
	cfg := settings.SourceConfig{
		DenyByDefault: true,
		GroupFolders: settings.GroupFoldersConfig{
			Enabled:           true,
			CreateMissingDirs: true,
			DirMode:           "0770",
			Mappings:          map[string]string{"org-config": "/Config"},
		},
	}
	sourcePath := root
	setupGroupFoldersTest(t, sourcePath, cfg)
	if err := ReconcileStartup(settings.Config); err != nil {
		t.Fatal(err)
	}
	if _, err := state.EnsureManagedAllowGroup(sourcePath, utils.IndexPathFromNormalized("/Dynamic", true), "org-dynamic", "dynamic"); err != nil {
		t.Fatal(err)
	}
	if err := state.AllowGroup(sourcePath, utils.IndexPathFromNormalized("/Manual", true), "manual-group"); err != nil {
		t.Fatal(err)
	}

	source := settings.Config.Server.SourceMap[sourcePath]
	source.Config.GroupFolders.Enabled = false
	source.Config.GroupFolders.Mappings = nil
	if err := ReconcileStartup(settings.Config); err != nil {
		t.Fatal(err)
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/Config", true)); ok {
		t.Fatal("disabled groupFolders must remove config-managed grant")
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/Manual", true)); !ok {
		t.Fatal("manual grant must survive disabling groupFolders")
	}
	if _, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/Dynamic", true)); !ok {
		t.Fatal("dynamic grant must survive disabling groupFolders")
	}
}

func TestProvisionForLoginRejectsCaseFoldCollisions(t *testing.T) {
	root := t.TempDir()
	cfg := settings.SourceConfig{
		DenyByDefault: true,
		GroupFolders: settings.GroupFoldersConfig{
			Enabled:           true,
			CreateMissingDirs: true,
			DirMode:           "0770",
			Dynamic: settings.GroupFoldersDynamic{
				Enabled:      true,
				PathTemplate: "/{group}",
			},
		},
	}
	sourcePath := root
	setupGroupFoldersTest(t, sourcePath, cfg)
	ProvisionForLogin(settings.Config, []string{"org-A", "org-a"})

	if _, err := os.Stat(filepath.Join(root, "org-A")); err != nil {
		t.Fatalf("expected first group dir: %v", err)
	}
	rule, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/org-A", true))
	if !ok || len(rule.ManagedGroups) != 1 || rule.ManagedGroups[0] != "org-A" || len(rule.Allow.Groups) != 1 {
		t.Fatalf("unexpected rule for colliding groups: %+v ok=%v", rule, ok)
	}
}

func TestStaticMappingsRejectCaseFoldCollisions(t *testing.T) {
	root := t.TempDir()
	cfg := settings.SourceConfig{
		DenyByDefault: true,
		GroupFolders: settings.GroupFoldersConfig{
			Enabled:           true,
			CreateMissingDirs: true,
			DirMode:           "0770",
			Mappings: map[string]string{
				"org-upper":  "/Team",
				"org-lower":  "/team",
				"org-shared": "/team",
			},
		},
	}
	sourcePath := root
	setupGroupFoldersTest(t, sourcePath, cfg)
	if err := ReconcileStartup(settings.Config); err == nil {
		t.Fatal("expected collision error for differing-case static targets")
	}
	if _, err := os.Stat(filepath.Join(root, "team")); err != nil {
		t.Fatalf("expected selected target dir: %v", err)
	}
	rule, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/team", true))
	if !ok || len(rule.ManagedGroups) != 2 || len(rule.Allow.Groups) != 2 {
		t.Fatalf("explicitly shared mapping should keep both groups, got %+v ok=%v", rule, ok)
	}
	for _, group := range rule.ManagedGroups {
		if group == "org-upper" {
			t.Fatalf("case-colliding mapping must be skipped: %+v", rule)
		}
	}
}

func TestProvisionForLoginPersistedCollisionWithoutDirs(t *testing.T) {
	root := t.TempDir()
	cfg := settings.SourceConfig{
		DenyByDefault: true,
		GroupFolders: settings.GroupFoldersConfig{
			Enabled:           true,
			CreateMissingDirs: false,
			DirMode:           "0770",
			Dynamic: settings.GroupFoldersDynamic{
				Enabled:      true,
				PathTemplate: "/{group}",
			},
		},
	}
	sourcePath := root
	setupGroupFoldersTest(t, sourcePath, cfg)

	ProvisionForLogin(settings.Config, []string{"org-A"})
	ProvisionForLogin(settings.Config, []string{"org-a"})

	rule, ok := state.GetFrontendRules(sourcePath, utils.IndexPathFromNormalized("/org-A", true))
	if !ok || len(rule.ManagedGroups) != 1 || rule.ManagedGroups[0] != "org-A" || len(rule.Allow.Groups) != 1 || rule.Allow.Groups[0] != "org-A" {
		t.Fatalf("persisted case collision bypassed: %+v ok=%v", rule, ok)
	}
}

func TestEnsureGroupDirectoryPreservesSpecialBits(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		name    string
		dirMode settings.DirectoryMode
		perm    os.FileMode
		special os.FileMode
		rel     string
	}{
		{name: "setgid", dirMode: "2770", perm: 0o770, special: os.ModeSetgid, rel: "/setgid"},
		{name: "sticky", dirMode: "1777", perm: 0o777, special: os.ModeSticky, rel: "/sticky"},
	}
	for _, tc := range tests {
		mode, err := tc.dirMode.FileMode()
		if err != nil {
			t.Fatal(err)
		}
		if err := ensureGroupDirectory(root, tc.rel, true, mode); err != nil {
			t.Fatalf("%s: ensureGroupDirectory: %v", tc.name, err)
		}
		info, err := os.Stat(filepath.Join(root, strings.TrimPrefix(tc.rel, "/")))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != tc.perm || info.Mode()&tc.special == 0 {
			t.Fatalf("%s: expected %#o with special bit, got %v", tc.name, tc.perm, info.Mode())
		}
	}
}

func TestHasCaseInsensitiveSiblingUsesCanonicalLowercase(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "org-İ"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !hasCaseInsensitiveSibling(root, "/org-i") {
		t.Fatal("expected Unicode lowercase collision for /org-i")
	}
	if hasCaseInsensitiveSibling(root, "/org-İ") {
		t.Fatal("exact directory match must not be reported as collision")
	}
}
