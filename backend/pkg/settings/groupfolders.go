package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// DirectoryMode is an octal directory permission mode accepted either as a
// quoted string ("0770", "770", "0o770") or as a YAML octal number (0o770).
type DirectoryMode string

func (m *DirectoryMode) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	var text string
	if strings.HasPrefix(raw, "\"") {
		if err := json.Unmarshal(data, &text); err != nil {
			return fmt.Errorf("invalid directory mode: %w", err)
		}
		parsed, err := ParseModeString(text)
		if err != nil {
			return err
		}
		*m = DirectoryMode(parsed)
		return nil
	}
	if raw == "" || raw == "null" {
		*m = ""
		return nil
	}
	octalText := strings.TrimPrefix(strings.TrimPrefix(raw, "0o"), "0O")
	if strings.HasPrefix(raw, "0o") || strings.HasPrefix(raw, "0O") {
		parsed, err := ParseModeString(octalText)
		if err != nil {
			return err
		}
		*m = DirectoryMode(parsed)
		return nil
	}
	// YAML 0o770 is decoded into its numeric decimal value (504) by the JSON
	// unmarshaler path. Convert it back to the equivalent octal string.
	num, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return fmt.Errorf("invalid directory mode %q: must be an octal permission such as 0755 or 0o770", raw)
	}
	if num > 0o7777 {
		return fmt.Errorf("invalid directory mode %q: exceeds 07777", raw)
	}
	*m = DirectoryMode(fmt.Sprintf("%04o", num))
	return nil
}

// ParseModeString parses an octal permission string and returns a canonical
// 4-digit octal representation.
func ParseModeString(value string) (string, error) {
	s := strings.TrimSpace(value)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0o"), "0O")
	if len(s) < 3 || len(s) > 4 {
		return "", fmt.Errorf("invalid directory mode %q: must be 3 or 4 octal digits", value)
	}
	for _, r := range s {
		if r < '0' || r > '7' {
			return "", fmt.Errorf("invalid directory mode %q: must be octal digits 0-7", value)
		}
	}
	n, err := strconv.ParseUint(s, 8, 32)
	if err != nil || n > 0o7777 {
		return "", fmt.Errorf("invalid directory mode %q: exceeds 07777", value)
	}
	return fmt.Sprintf("%04o", n), nil
}

// FileMode converts the configured directory mode to os.FileMode.
func (m DirectoryMode) FileMode() (os.FileMode, error) {
	if m == "" {
		return 0o755, nil
	}
	canonical, err := ParseModeString(string(m))
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(canonical, 8, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid directory mode %q: %w", m, err)
	}
	mode := os.FileMode(n & 0o777)
	if n&0o4000 != 0 {
		mode |= os.ModeSetuid
	}
	if n&0o2000 != 0 {
		mode |= os.ModeSetgid
	}
	if n&0o1000 != 0 {
		mode |= os.ModeSticky
	}
	return mode, nil
}

type GroupFoldersConfig struct {
	Enabled           bool                `json:"enabled" yaml:"enabled"`                       // enable OIDC group folder provisioning for this source
	CreateMissingDirs bool                `json:"createMissingDirs" yaml:"createMissingDirs"`   // create mapped/group directories on disk if missing
	DirMode           DirectoryMode       `json:"dirMode,omitempty" yaml:"dirMode,omitempty"`   // permissions applied to group directories when createMissingDirs is enabled (default: 0755)
	Dynamic           GroupFoldersDynamic `json:"dynamic" yaml:"dynamic"`                       // claim-driven dynamic folder provisioning
	Mappings          map[string]string   `json:"mappings,omitempty" yaml:"mappings,omitempty"` // OIDC group name -> folder path relative to the source root
}

type GroupFoldersDynamic struct {
	Enabled      bool   `json:"enabled" yaml:"enabled"`                               // create folders from OIDC groups on login
	IncludeRegex string `json:"includeRegex,omitempty" yaml:"includeRegex,omitempty"` // only matching OIDC groups are provisioned
	ExcludeRegex string `json:"excludeRegex,omitempty" yaml:"excludeRegex,omitempty"` // matching OIDC groups are ignored
	PathTemplate string `json:"pathTemplate,omitempty" yaml:"pathTemplate,omitempty"` // subpath template relative to source root (default: /{group})
}

// ValidateGroupClaim validates an external OIDC group value before using it as
// a path segment. It rejects separators, traversal, NUL bytes and control chars.
func ValidateGroupClaim(group string) error {
	if group == "" || strings.TrimSpace(group) == "" {
		return fmt.Errorf("group name is empty")
	}
	if group == "." || strings.Contains(group, "..") {
		return fmt.Errorf("group name %q contains path traversal", group)
	}
	if strings.ContainsAny(group, "/\\") {
		return fmt.Errorf("group name %q contains a path separator", group)
	}
	for _, r := range group {
		if r == 0 || unicode.IsControl(r) {
			return fmt.Errorf("group name contains control characters")
		}
	}
	return nil
}

// NormalizeGroupFolderSubpath validates and normalizes a path relative to a
// source root, returning a leading-slash index path. Root ("/") is rejected.
func NormalizeGroupFolderSubpath(input string) (string, error) {
	if input == "" {
		return "", fmt.Errorf("group folder path is empty")
	}
	for _, r := range input {
		if r == 0 || unicode.IsControl(r) {
			return "", fmt.Errorf("group folder path contains control characters")
		}
	}
	if strings.Contains(input, "\\") {
		return "", fmt.Errorf("group folder path contains a backslash")
	}
	trimmed := strings.TrimPrefix(input, "/")
	segments := strings.Split(trimmed, "/")
	clean := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" || segment == "." {
			continue
		}
		if segment == ".." {
			return "", fmt.Errorf("group folder path contains path traversal")
		}
		clean = append(clean, segment)
	}
	if len(clean) == 0 {
		return "", fmt.Errorf("group folder path must not be the source root")
	}
	result := "/" + path.Join(clean...)
	if result == "/" || !strings.HasPrefix(result, "/") {
		return "", fmt.Errorf("invalid group folder path")
	}
	return result, nil
}

// RenderGroupFolderPath substitutes an external group name into a path template
// and returns the validated normalized subpath.
func RenderGroupFolderPath(template, group string) (string, error) {
	if err := ValidateGroupClaim(group); err != nil {
		return "", err
	}
	if template == "" {
		template = "/{group}"
	}
	if !strings.Contains(template, "{group}") {
		return "", fmt.Errorf("group folder path template %q must contain {group}", template)
	}
	rendered := strings.ReplaceAll(template, "{group}", group)
	return NormalizeGroupFolderSubpath(rendered)
}

func validateGroupFolders(config Settings) error {
	for sourceIndex, source := range config.Server.Sources {
		if source == nil {
			continue
		}
		gf := source.Config.GroupFolders
		if gf.DirMode != "" {
			if _, err := ParseModeString(string(gf.DirMode)); err != nil {
				return fmt.Errorf("server.sources[%d].config.groupFolders.dirMode: %w", sourceIndex, err)
			}
		}
		for group, target := range gf.Mappings {
			if err := ValidateGroupClaim(group); err != nil {
				return fmt.Errorf("server.sources[%d].config.groupFolders.mappings: invalid group %q: %w", sourceIndex, group, err)
			}
			if _, err := NormalizeGroupFolderSubpath(target); err != nil {
				return fmt.Errorf("server.sources[%d].config.groupFolders.mappings[%q]: %w", sourceIndex, group, err)
			}
		}
		if gf.Dynamic.IncludeRegex != "" {
			if _, err := regexp.Compile(gf.Dynamic.IncludeRegex); err != nil {
				return fmt.Errorf("server.sources[%d].config.groupFolders.dynamic.includeRegex is invalid: %w", sourceIndex, err)
			}
		}
		if gf.Dynamic.ExcludeRegex != "" {
			if _, err := regexp.Compile(gf.Dynamic.ExcludeRegex); err != nil {
				return fmt.Errorf("server.sources[%d].config.groupFolders.dynamic.excludeRegex is invalid: %w", sourceIndex, err)
			}
		}
		template := gf.Dynamic.PathTemplate
		if template != "" || gf.Dynamic.Enabled {
			if template == "" {
				template = "/{group}"
			}
			if !strings.Contains(template, "{group}") {
				return fmt.Errorf("server.sources[%d].config.groupFolders.dynamic.pathTemplate must contain {group}", sourceIndex)
			}
			if _, err := NormalizeGroupFolderSubpath(strings.ReplaceAll(template, "{group}", "group")); err != nil {
				return fmt.Errorf("server.sources[%d].config.groupFolders.dynamic.pathTemplate: %w", sourceIndex, err)
			}
		}
	}
	return nil
}

// HasDynamicGroupFolders reports whether any enabled source has dynamic OIDC
// group folder provisioning enabled.
func (s Settings) HasDynamicGroupFolders() bool {
	for _, source := range s.Server.SourceMap {
		if source == nil || source.Config.Disabled {
			continue
		}
		gf := source.Config.GroupFolders
		if gf.Enabled && gf.Dynamic.Enabled {
			return true
		}
	}
	return false
}

// HasGroupFolders reports whether any enabled source has OIDC group folder
// provisioning enabled, including static-only mappings.
func (s Settings) HasGroupFolders() bool {
	for _, source := range s.Server.SourceMap {
		if source == nil || source.Config.Disabled {
			continue
		}
		gf := source.Config.GroupFolders
		if gf.Enabled && (len(gf.Mappings) > 0 || gf.Dynamic.Enabled) {
			return true
		}
	}
	return false
}
