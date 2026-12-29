package state

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func init() {
	settings.CreateUserDirOverride = SourceCreateUserDir
}

const sourceHomeSettingsKey = "sourceHomeSettings"

type sourceHomeFields struct {
	DefaultUserScope *string `json:"defaultUserScope,omitempty"`
	CreateUserDir    *bool   `json:"createUserDir,omitempty"`
}

type sourceHomeSettingsDocument struct {
	Sources map[string]sourceHomeFields `json:"sources"`
}

var (
	sourceHomeMu        sync.RWMutex
	homeOverlayByPath   map[string]sourceHomeFields
)

// SourceHomeSettings is the admin API payload for per-source home folders.
type SourceHomeSettings struct {
	Source           string `json:"source"`
	DefaultUserScope string `json:"defaultUserScope"`
	CreateUserDir    bool   `json:"createUserDir"`
	ExampleHome      string `json:"exampleHome,omitempty"`
}

// InitSourceHomeSettings loads the SQLite overlay for createUserDir / defaultUserScope.
func InitSourceHomeSettings() error {
	if sqlDb == nil {
		return fmt.Errorf("sqlDb not initialized")
	}
	raw, err := sqlDb.GetSetting(sourceHomeSettingsKey)
	if err != nil {
		if strings.Contains(err.Error(), "setting not found") {
			sourceHomeMu.Lock()
			homeOverlayByPath = map[string]sourceHomeFields{}
			sourceHomeMu.Unlock()
			return nil
		}
		return err
	}
	var doc sourceHomeSettingsDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("parse %s: %w", sourceHomeSettingsKey, err)
	}
	if doc.Sources == nil {
		doc.Sources = map[string]sourceHomeFields{}
	}
	sourceHomeMu.Lock()
	homeOverlayByPath = doc.Sources
	sourceHomeMu.Unlock()
	applyHomeOverlayToConfig()
	return nil
}

func applyHomeOverlayToConfig() {
	sourceHomeMu.RLock()
	defer sourceHomeMu.RUnlock()
	for path, ov := range homeOverlayByPath {
		src, ok := settings.Config.Server.SourceMap[path]
		if !ok || src == nil {
			continue
		}
		if ov.DefaultUserScope != nil {
			src.Config.DefaultUserScope = normalizeHomeBase(*ov.DefaultUserScope)
		}
		if ov.CreateUserDir != nil {
			src.Config.CreateUserDir = *ov.CreateUserDir
		}
	}
}

func overlayForSourcePath(sourcePath string) sourceHomeFields {
	sourceHomeMu.RLock()
	defer sourceHomeMu.RUnlock()
	if homeOverlayByPath == nil {
		return sourceHomeFields{}
	}
	return homeOverlayByPath[sourcePath]
}

// SourceCreateUserDir is YAML createUserDir with an optional SQLite overlay.
func SourceCreateUserDir(src *settings.Source) bool {
	if src == nil {
		return false
	}
	ov := overlayForSourcePath(src.Path)
	if ov.CreateUserDir != nil {
		return *ov.CreateUserDir
	}
	return src.Config.CreateUserDir
}

// SourceDefaultUserScope returns the stored YAML/overlay value for API display.
// It is deprecated and is not used for browse scope or home folders.
func SourceDefaultUserScope(src *settings.Source) string {
	if src == nil {
		return "/"
	}
	ov := overlayForSourcePath(src.Path)
	if ov.DefaultUserScope != nil && strings.TrimSpace(*ov.DefaultUserScope) != "" {
		return normalizeHomeBase(*ov.DefaultUserScope)
	}
	if strings.TrimSpace(src.Config.DefaultUserScope) == "" {
		return "/"
	}
	return normalizeHomeBase(src.Config.DefaultUserScope)
}

func normalizeHomeBase(scope string) string {
	base, err := validateHomeBase(scope)
	if err != nil {
		return "/"
	}
	return base
}

func validateHomeBase(scope string) (string, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "/", nil
	}
	if strings.Contains(scope, "\\") || strings.Contains(scope, "\x00") {
		return "", fmt.Errorf("invalid user folder path")
	}
	if !strings.HasPrefix(scope, "/") {
		scope = "/" + scope
	}
	parts := strings.Split(scope, "/")
	var cleaned []string
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return "", fmt.Errorf("invalid user folder path")
		}
		cleaned = append(cleaned, part)
	}
	if len(cleaned) == 0 {
		return "/", nil
	}
	return "/" + strings.Join(cleaned, "/"), nil
}

// GetSourceHomeSettings returns live home settings for a configured source name.
func GetSourceHomeSettings(sourceName string) (SourceHomeSettings, error) {
	src, err := configuredSource(sourceName)
	if err != nil {
		return SourceHomeSettings{}, err
	}
	base := SourceDefaultUserScope(src)
	create := SourceCreateUserDir(src)
	out := SourceHomeSettings{
		Source:           sourceName,
		DefaultUserScope: base,
		CreateUserDir:    create,
	}
	if create {
		out.ExampleHome = "/username"
	}
	return out, nil
}

// PatchSourceHomeSettings overlays createUserDir / defaultUserScope for one source.
func PatchSourceHomeSettings(sourceName string, defaultUserScope *string, createUserDir *bool) (SourceHomeSettings, error) {
	if sqlDb == nil {
		return SourceHomeSettings{}, fmt.Errorf("sqlDb not initialized")
	}
	src, err := configuredSource(sourceName)
	if err != nil {
		return SourceHomeSettings{}, err
	}
	sourceHomeMu.Lock()
	if homeOverlayByPath == nil {
		homeOverlayByPath = map[string]sourceHomeFields{}
	}
	ov := homeOverlayByPath[src.Path]
	if defaultUserScope != nil {
		base, err := validateHomeBase(*defaultUserScope)
		if err != nil {
			sourceHomeMu.Unlock()
			return SourceHomeSettings{}, err
		}
		ov.DefaultUserScope = &base
	}
	if createUserDir != nil {
		v := *createUserDir
		ov.CreateUserDir = &v
	}
	pending := homeOverlayByPath
	if pending == nil {
		pending = map[string]sourceHomeFields{}
	}
	next := make(map[string]sourceHomeFields, len(pending)+1)
	for k, v := range pending {
		next[k] = v
	}
	next[src.Path] = ov
	doc := sourceHomeSettingsDocument{Sources: next}
	if err := sqlDb.SaveSetting(sourceHomeSettingsKey, doc); err != nil {
		sourceHomeMu.Unlock()
		return SourceHomeSettings{}, err
	}
	homeOverlayByPath = next
	if ov.DefaultUserScope != nil {
		src.Config.DefaultUserScope = *ov.DefaultUserScope
	}
	if ov.CreateUserDir != nil {
		src.Config.CreateUserDir = *ov.CreateUserDir
	}
	sourceHomeMu.Unlock()
	return GetSourceHomeSettings(sourceName)
}
