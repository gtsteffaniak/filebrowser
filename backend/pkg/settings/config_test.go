package settings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestConfigLoadChanged(t *testing.T) {
	// Create isolated test directory
	testDir := t.TempDir()
	validContent, err := os.ReadFile("./validConfig.yaml")
	if err != nil {
		t.Fatalf("failed to read validConfig.yaml: %v", err)
	}
	configFile := filepath.Join(testDir, "config.yaml")
	if err = os.WriteFile(configFile, validContent, 0644); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	defaultConfig := SetDefaults(true)
	err = loadConfigWithDefaults(configFile, true)
	if err != nil {
		t.Fatalf("error loading config file: %v", err)
	}
	// Use go-cmp to compare the two structs
	if diff := cmp.Diff(defaultConfig, Config); diff == "" {
		t.Errorf("No change when there should have been (-want +got):\n%s", diff)
	}
}

func TestConfigLoadEnvVars(t *testing.T) {
	// Create isolated test directory
	testDir := t.TempDir()
	validContent, err := os.ReadFile("./validConfig.yaml")
	if err != nil {
		t.Fatalf("failed to read validConfig.yaml: %v", err)
	}
	configFile := filepath.Join(testDir, "config.yaml")
	if err = os.WriteFile(configFile, validContent, 0644); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	defaultConfig := SetDefaults(true)
	expectedKey := "MYKEY"
	t.Setenv("FILEBROWSER_ONLYOFFICE_SECRET", expectedKey)
	err = loadConfigWithDefaults(configFile, true)
	if err != nil {
		t.Fatalf("error loading config file: %v", err)
	}
	if Config.Integrations.OnlyOffice.Secret != expectedKey {
		t.Errorf("Expected OnlyOffice.Secret to be '%v', got '%s'", expectedKey, Config.Integrations.OnlyOffice.Secret)
	}
	// Use go-cmp to compare the two structs
	if diff := cmp.Diff(defaultConfig, Config); diff == "" {
		t.Errorf("No change when there should have been (-want +got):\n%s", diff)
	}
}

func TestConfigLoadHttpSection(t *testing.T) {
	testDir := t.TempDir()
	configContent := []byte(`
server:
  sources:
    - path: "."
http:
  trustProxyHeaders: true
  disableRateLimit: true
`)
	configFile := filepath.Join(testDir, "config.yaml")
	if err := os.WriteFile(configFile, configContent, 0644); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	if err := loadConfigWithDefaults(configFile, true); err != nil {
		t.Fatalf("error loading config file: %v", err)
	}

	if !Config.Http.TrustProxyHeaders {
		t.Fatal("expected http.trustProxyHeaders to be true")
	}
	if !Config.Http.DisableRateLimit {
		t.Fatal("expected http.disableRateLimit to be true")
	}
}

func TestConfigLoadSpecificValues(t *testing.T) {
	// Create isolated test directory
	testDir := t.TempDir()
	validContent, err := os.ReadFile("./validConfig.yaml")
	if err != nil {
		t.Fatalf("failed to read validConfig.yaml: %v", err)
	}
	configFile := filepath.Join(testDir, "config.yaml")
	if err = os.WriteFile(configFile, validContent, 0644); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	defaultConfig := SetDefaults(true)
	err = loadConfigWithDefaults(configFile, true)
	if err != nil {
		t.Fatalf("error loading config file: %v", err)
	}
	testCases := []struct {
		fieldName string
		globalVal interface{}
		newVal    interface{}
	}{
		{"Server.DatabaseV2", Config.Server.DatabaseV2, defaultConfig.Server.DatabaseV2},
	}

	for _, tc := range testCases {
		if tc.globalVal == tc.newVal {
			t.Errorf("Differences should have been found:\nConfig.%s: %v \nSetConfig: %v \n", tc.fieldName, tc.globalVal, tc.newVal)
		}
	}
}

func TestInvalidConfig(t *testing.T) {
	// Create isolated test directory
	testDir := t.TempDir()
	invalidContent, err := os.ReadFile("./invalidConfig.yaml")
	if err != nil {
		t.Fatalf("failed to read invalidConfig.yaml: %v", err)
	}
	configFile := filepath.Join(testDir, "config.yaml")
	if err = os.WriteFile(configFile, invalidContent, 0644); err != nil {
		t.Fatalf("failed to write test config: %v", err)
	}

	err = loadConfigWithDefaults(configFile, true)
	// Config loads successfully but validation should catch missing sources
	if err == nil {
		err = ValidateConfig(Config)
		if err == nil {
			t.Fatal("expected validation error for config with missing required sources, got nil")
		}
	}
}

func TestSearchResultsLimitConfig(t *testing.T) {
	original := Config
	t.Cleanup(func() { Config = original })
	for _, tc := range []struct {
		name    string
		value   string
		want    int
		invalid bool
	}{
		{name: "default", want: 1000},
		{name: "custom", value: "searchResultsLimit: 250", want: 250},
		{name: "zero", value: "searchResultsLimit: 0", invalid: true},
		{name: "negative", value: "searchResultsLimit: -1", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configFile := filepath.Join(t.TempDir(), "config.yaml")
			content := "server:\n  sources:\n    - path: .\n  " + tc.value + "\n"
			if err := os.WriteFile(configFile, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			if err := loadConfigWithDefaults(configFile, true); err != nil {
				t.Fatal(err)
			}
			err := ValidateConfig(Config)
			if tc.invalid {
				if err == nil {
					t.Fatal("expected invalid search result limit to be rejected")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if Config.Server.SearchResultsLimit != tc.want {
				t.Fatalf("want %d, got %d", tc.want, Config.Server.SearchResultsLimit)
			}
		})
	}
}

func TestConfigLoadWithoutServerMap(t *testing.T) {
	original := Config
	t.Cleanup(func() { Config = original })
	for _, tc := range []struct {
		name    string
		content string
		loadErr bool
	}{
		{name: "empty file", content: ""},
		{name: "no server key", content: "frontend:\n  name: test\n"},
		{name: "null server", content: "server:\n"},
		{name: "scalar server", content: "server: test\n", loadErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configFile := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(configFile, []byte(tc.content), 0644); err != nil {
				t.Fatal(err)
			}
			err := loadConfigWithDefaults(configFile, true)
			if tc.loadErr {
				if err == nil {
					t.Fatal("expected an error for a non-map server section")
				}
				return
			}
			if err != nil {
				t.Fatalf("error loading config file: %v", err)
			}
			// no sources are configured, so validation should report it
			if err := ValidateConfig(Config); err == nil {
				t.Fatal("expected validation error for config with missing required sources, got nil")
			}
		})
	}
}

func TestSetupUrlsNormalizesRootURLs(t *testing.T) {
	origHTTP := Config.Http
	origOO := Config.Integrations.OnlyOffice
	t.Cleanup(func() {
		Config.Http = origHTTP
		Config.Integrations.OnlyOffice = origOO
	})

	tests := []struct {
		name        string
		baseURL     string
		externalURL string
		internalURL string
		wantBase    string
		wantExt     string
		wantInt     string
	}{
		{
			name:        "externalUrl without trailing slash and subpath baseURL",
			baseURL:     "/files",
			externalURL: "https://example.com",
			internalURL: "http://localhost:8080",
			wantBase:    "/files/",
			wantExt:     "https://example.com",
			wantInt:     "http://localhost:8080",
		},
		{
			name:        "externalUrl with trailing slash and subpath baseURL",
			baseURL:     "files",
			externalURL: "https://example.com/",
			internalURL: "http://localhost:8080/",
			wantBase:    "/files/",
			wantExt:     "https://example.com",
			wantInt:     "http://localhost:8080",
		},
		{
			name:        "externalUrl already includes baseURL subpath",
			baseURL:     "/files/",
			externalURL: "https://example.com/files/",
			internalURL: "http://localhost:8080/files",
			wantBase:    "/files/",
			wantExt:     "https://example.com",
			wantInt:     "http://localhost:8080",
		},
		{
			name:        "nested proxy prefix preserves non-matching segment",
			baseURL:     "/files",
			externalURL: "https://example.com/proxy/files/",
			wantBase:    "/files/",
			wantExt:     "https://example.com/proxy",
		},
		{
			name:        "host matching baseURL segment is not stripped",
			baseURL:     "/files",
			externalURL: "https://files",
			wantBase:    "/files/",
			wantExt:     "https://files",
		},
		{
			name:        "root baseURL trims trailing slash on externalUrl",
			baseURL:     "/",
			externalURL: "https://example.com/",
			wantBase:    "/",
			wantExt:     "https://example.com",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			Config.Http.BaseURL = tc.baseURL
			Config.Http.ExternalUrl = tc.externalURL
			Config.Http.InternalUrl = tc.internalURL
			Config.Integrations.OnlyOffice = OnlyOffice{}

			setupUrls()

			if Config.Http.BaseURL != tc.wantBase {
				t.Fatalf("BaseURL = %q, want %q", Config.Http.BaseURL, tc.wantBase)
			}
			if Config.Http.ExternalUrl != tc.wantExt {
				t.Fatalf("ExternalUrl = %q, want %q", Config.Http.ExternalUrl, tc.wantExt)
			}
			if Config.Http.InternalUrl != tc.wantInt {
				t.Fatalf("InternalUrl = %q, want %q", Config.Http.InternalUrl, tc.wantInt)
			}
		})
	}
}
