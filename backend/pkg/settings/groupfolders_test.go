package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadGroupFoldersConfig(t *testing.T, content string) error {
	t.Helper()
	saved := Config
	t.Cleanup(func() { Config = saved })

	configFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(configFile, []byte(content), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := loadConfigWithDefaults(configFile, false); err != nil {
		return err
	}
	if err := ValidateConfig(Config); err != nil {
		return err
	}
	setupSources(false)
	return ValidateConfig(Config)
}

func TestGroupFoldersConfigParsing(t *testing.T) {
	err := loadGroupFoldersConfig(t, `
server:
  sources:
    - name: Internal
      path: "."
      config:
        createDir: true
        groupFolders:
          enabled: true
          createMissingDirs: true
          dirMode: 0o770
          dynamic:
            enabled: true
            includeRegex: "^org-"
            excludeRegex: "^org-excluded"
            pathTemplate: "/groups/{group}"
          mappings:
            org-asta: "/AStA - Allgemein"
            org-asta-it: "/AStA - Referat IT"
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	sources := Config.Server.Sources
	if len(sources) != 1 {
		t.Fatalf("expected 1 source, got %d", len(sources))
	}
	sc := sources[0].Config
	if !sc.CreateDir {
		t.Fatal("expected createDir true")
	}
	gf := sc.GroupFolders
	if !gf.Enabled || !gf.CreateMissingDirs {
		t.Fatal("expected groupFolders enabled and createMissingDirs true")
	}
	if gf.DirMode != "0770" {
		t.Fatalf("expected dirMode 0770, got %q", gf.DirMode)
	}
	if mode, modeErr := gf.DirMode.FileMode(); modeErr != nil || mode != 0o770 {
		t.Fatalf("expected file mode 0770, got %v (%v)", mode, modeErr)
	}
	if !gf.Dynamic.Enabled || gf.Dynamic.IncludeRegex != "^org-" || gf.Dynamic.ExcludeRegex != "^org-excluded" {
		t.Fatalf("unexpected dynamic config: %+v", gf.Dynamic)
	}
	if gf.Dynamic.PathTemplate != "/groups/{group}" {
		t.Fatalf("unexpected pathTemplate: %q", gf.Dynamic.PathTemplate)
	}
	if gf.Mappings["org-asta"] != "/AStA - Allgemein" || gf.Mappings["org-asta-it"] != "/AStA - Referat IT" {
		t.Fatalf("unexpected mappings: %+v", gf.Mappings)
	}
	if !Config.HasDynamicGroupFolders() {
		t.Fatal("expected HasDynamicGroupFolders to be true")
	}
}

func TestGroupFoldersQuotedModeAndDefaults(t *testing.T) {
	err := loadGroupFoldersConfig(t, `
server:
  sources:
    - name: Internal
      path: "."
      config:
        groupFolders:
          enabled: true
          dirMode: "750"
          dynamic:
            enabled: true
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	gf := Config.Server.Sources[0].Config.GroupFolders
	if gf.DirMode != "0750" {
		t.Fatalf("expected canonical mode 0750, got %q", gf.DirMode)
	}
	if gf.Dynamic.PathTemplate != "/{group}" {
		t.Fatalf("expected default pathTemplate /{group}, got %q", gf.Dynamic.PathTemplate)
	}
}

func TestGroupFoldersInvalidConfigFailsFast(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name: "invalid include regex",
			content: `
server:
  sources:
    - path: "."
      config:
        groupFolders:
          enabled: true
          dynamic:
            enabled: true
            includeRegex: "(["
`,
			wantErr: "includeRegex",
		},
		{
			name: "invalid exclude regex",
			content: `
server:
  sources:
    - path: "."
      config:
        groupFolders:
          enabled: true
          dynamic:
            enabled: true
            excludeRegex: "*"
`,
			wantErr: "excludeRegex",
		},
		{
			name: "invalid dirMode",
			content: `
server:
  sources:
    - path: "."
      config:
        groupFolders:
          enabled: true
          dirMode: "999"
`,
			wantErr: "directory mode",
		},
		{
			name: "mapping traversal",
			content: `
server:
  sources:
    - path: "."
      config:
        groupFolders:
          enabled: true
          mappings:
            org-asta: "/../secret"
`,
			wantErr: "mappings",
		},
		{
			name: "mapping root",
			content: `
server:
  sources:
    - path: "."
      config:
        groupFolders:
          enabled: true
          mappings:
            org-asta: "/"
`,
			wantErr: "mappings",
		},
		{
			name: "template missing group placeholder",
			content: `
server:
  sources:
    - path: "."
      config:
        groupFolders:
          enabled: true
          dynamic:
            enabled: true
            pathTemplate: "/groups"
`,
			wantErr: "pathTemplate",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := loadGroupFoldersConfig(t, tc.content)
			if err == nil {
				t.Fatalf("expected error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestGroupFoldersPathHelpersRejectTraversal(t *testing.T) {
	for _, group := range []string{"", ".", "..", "../etc", "org-../../secret", "org-a/b", `org-a\b`, "org\x00a", "org\na"} {
		if err := ValidateGroupClaim(group); err == nil {
			t.Errorf("ValidateGroupClaim(%q) expected error", group)
		}
	}
	if err := ValidateGroupClaim("org-asta-it"); err != nil {
		t.Fatalf("valid group rejected: %v", err)
	}

	for _, subpath := range []string{"", "/", "/../secret", "/a/../b", `/a\b`, "/a\x00b"} {
		if _, err := NormalizeGroupFolderSubpath(subpath); err == nil {
			t.Errorf("NormalizeGroupFolderSubpath(%q) expected error", subpath)
		}
	}
	if got, err := NormalizeGroupFolderSubpath("groups/org-asta"); err != nil || got != "/groups/org-asta" {
		t.Fatalf("expected /groups/org-asta, got %q (%v)", got, err)
	}

	if _, err := RenderGroupFolderPath("/groups/{group}", "org-asta"); err != nil {
		t.Fatalf("valid render failed: %v", err)
	}
	if _, err := RenderGroupFolderPath("/groups/{group}", "../secret"); err == nil {
		t.Fatal("expected unsafe group claim to be rejected")
	}
}

func TestGroupFolderDirectoryModeSpecialBits(t *testing.T) {
	tests := []struct {
		mode DirectoryMode
		want os.FileMode
	}{
		{"2770", os.ModeSetgid | 0o770},
		{"1777", os.ModeSticky | 0o777},
		{"4750", os.ModeSetuid | 0o750},
		{"0755", 0o755},
	}
	for _, tc := range tests {
		got, err := tc.mode.FileMode()
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if got != tc.want {
			t.Fatalf("%s: got %#o want %#o", tc.mode, got, tc.want)
		}
	}
}

func TestHasGroupFoldersIncludesStaticMappings(t *testing.T) {
	source := &Source{Name: "static", Config: SourceConfig{GroupFolders: GroupFoldersConfig{
		Enabled:  true,
		Mappings: map[string]string{"org": "/Org"},
	}}}
	s := Settings{}
	s.Server.SourceMap = map[string]*Source{"/static": source}
	if s.HasDynamicGroupFolders() {
		t.Fatal("static-only mappings must not report dynamic group folders")
	}
	if !s.HasGroupFolders() {
		t.Fatal("static-only mappings must report group folders")
	}
}
