package groupfolders

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

var provisionMu sync.Mutex

// ReconcileStartup provisions configured source roots and declarative group
// folders, refreshes their index entries and reconciles config-managed access
// rules. Stale config-managed rules are removed; manual rules and dynamically
// provisioned rules are preserved.
func ReconcileStartup(config settings.Settings) error {
	provisionMu.Lock()
	defer provisionMu.Unlock()

	var errs []error
	sources := append([]*settings.Source(nil), config.Server.Sources...)
	sort.SliceStable(sources, func(i, j int) bool { return sources[i].Name < sources[j].Name })

	for _, source := range sources {
		if source == nil || source.Config.Disabled {
			continue
		}
		gf := source.Config.GroupFolders
		mode, modeErr := gf.DirMode.FileMode()
		if modeErr != nil {
			errs = append(errs, fmt.Errorf("source %q: %w", source.Name, modeErr))
			continue
		}
		if source.Config.CreateDir {
			if err := os.MkdirAll(source.Path, mode); err != nil {
				errs = append(errs, fmt.Errorf("source %q: create source root: %w", source.Name, err))
				continue
			}
		}
		if !gf.Enabled {
			// Remove config-managed grants left behind after groupFolders was disabled.
			if _, _, err := state.ReconcileManagedOrigin(source.Path, access.RuleOriginConfig, nil); err != nil {
				logger.Errorf("group folders: source %q access cleanup failed: %v", source.Name, err)
				errs = append(errs, fmt.Errorf("source %q access cleanup: %w", source.Name, err))
			}
			continue
		}

		groups := make([]string, 0, len(gf.Mappings))
		for group := range gf.Mappings {
			groups = append(groups, group)
		}
		sort.Strings(groups)

		claims := make(map[string]*pathClaim)
		desired := make([]access.ManagedGroupRule, 0, len(groups))
		for _, group := range groups {
			indexPathString, err := settings.NormalizeGroupFolderSubpath(gf.Mappings[group])
			if err != nil {
				logger.Warningf("group folders: source %q mapping %q skipped: %v", source.Name, group, err)
				errs = append(errs, fmt.Errorf("source %q mapping %q: %w", source.Name, group, err))
				continue
			}
			indexPath := utils.IndexPathFromNormalized(indexPathString, true)
			canonical := access.CanonicalRuleKey(indexPath)
			if claim, ok := claims[canonical]; ok {
				if claim.path != indexPathString {
					logger.Warningf("group folders: source %q mapping %q skipped: path %q collides case-insensitively with %q", source.Name, group, indexPathString, claim.path)
					errs = append(errs, fmt.Errorf("source %q mapping %q: path %q collides with %q", source.Name, group, indexPathString, claim.path))
					continue
				}
				claim.groups[group] = struct{}{}
			} else {
				claims[canonical] = &pathClaim{path: indexPathString, groups: map[string]struct{}{group: {}}}
			}
			if err := ensureGroupDirectory(source.Path, indexPathString, gf.CreateMissingDirs, mode); err != nil {
				logger.Warningf("group folders: source %q mapping %q skipped: %v", source.Name, group, err)
				errs = append(errs, fmt.Errorf("source %q mapping %q: %w", source.Name, group, err))
				continue
			}
			refreshSourceDirectory(source.Name, indexPath)
			desired = append(desired, access.ManagedGroupRule{IndexPath: indexPath, Group: group})
		}

		if _, _, err := state.ReconcileManagedOrigin(source.Path, access.RuleOriginConfig, desired); err != nil {
			logger.Errorf("group folders: source %q access reconciliation failed: %v", source.Name, err)
			errs = append(errs, fmt.Errorf("source %q access reconciliation: %w", source.Name, err))
		}
	}
	return errors.Join(errs...)
}

type pathClaim struct {
	path   string
	groups map[string]struct{}
}

// ProvisionForLogin dynamically provisions group folders and access rules for
// OIDC groups on login. Invalid or unsafe groups are logged and skipped without
// failing the login flow.
func ProvisionForLogin(config settings.Settings, groups []string) {
	if len(groups) == 0 {
		return
	}
	provisionMu.Lock()
	defer provisionMu.Unlock()

	sources := append([]*settings.Source(nil), config.Server.Sources...)
	sort.SliceStable(sources, func(i, j int) bool { return sources[i].Name < sources[j].Name })

	for _, source := range sources {
		if source == nil || source.Config.Disabled {
			continue
		}
		gf := source.Config.GroupFolders
		if !gf.Enabled || !gf.Dynamic.Enabled {
			continue
		}
		include, err := compileOptionalRegex(gf.Dynamic.IncludeRegex)
		if err != nil {
			logger.Warningf("group folders: source %q invalid includeRegex: %v", source.Name, err)
			continue
		}
		exclude, err := compileOptionalRegex(gf.Dynamic.ExcludeRegex)
		if err != nil {
			logger.Warningf("group folders: source %q invalid excludeRegex: %v", source.Name, err)
			continue
		}
		mode, err := gf.DirMode.FileMode()
		if err != nil {
			logger.Warningf("group folders: source %q invalid dirMode: %v", source.Name, err)
			continue
		}
		template := gf.Dynamic.PathTemplate
		if template == "" {
			template = "/{group}"
		}

		claims := configuredPathClaims(gf.Mappings)
		sortedGroups := append([]string(nil), groups...)
		sort.Strings(sortedGroups)
		seenGroups := make(map[string]struct{}, len(sortedGroups))
		for _, group := range sortedGroups {
			if _, seen := seenGroups[group]; seen {
				continue
			}
			seenGroups[group] = struct{}{}
			if _, mapped := gf.Mappings[group]; mapped {
				continue
			}
			if include != nil && !include.MatchString(group) {
				continue
			}
			if exclude != nil && exclude.MatchString(group) {
				continue
			}
			indexPathString, err := settings.RenderGroupFolderPath(template, group)
			if err != nil {
				logger.Warningf("group folders: source %q skipped unsafe/invalid group claim %q: %v", source.Name, group, err)
				continue
			}
			indexPathString, err = settings.NormalizeGroupFolderSubpath(indexPathString)
			if err != nil {
				logger.Warningf("group folders: source %q skipped unsafe/invalid group claim %q: %v", source.Name, group, err)
				continue
			}
			indexPath := utils.IndexPathFromNormalized(indexPathString, true)
			canonical := access.CanonicalRuleKey(indexPath)
			if claim, ok := claims[canonical]; ok {
				if claim.path != indexPathString || len(claim.groups) > 1 {
					logger.Warningf("group folders: source %q skipped group %q: path %q collides case-insensitively with %q", source.Name, group, indexPathString, claim.path)
					continue
				}
				if _, sameGroup := claim.groups[group]; !sameGroup {
					logger.Warningf("group folders: source %q skipped group %q: path %q collides case-insensitively with %q", source.Name, group, indexPathString, claim.path)
					continue
				}
			}
			if hasCaseInsensitiveSibling(source.Path, indexPathString) {
				logger.Warningf("group folders: source %q skipped group %q: path %q collides case-insensitively with an existing directory", source.Name, group, indexPathString)
				continue
			}
			if hasPersistedGroupConflict(source.Path, indexPath, group) {
				logger.Warningf("group folders: source %q skipped group %q: path %q already has access grants for another group", source.Name, group, indexPathString)
				continue
			}
			claims[canonical] = &pathClaim{path: indexPathString, groups: map[string]struct{}{group: {}}}
			if err := ensureGroupDirectory(source.Path, indexPathString, gf.CreateMissingDirs, mode); err != nil {
				logger.Warningf("group folders: source %q skipped group %q: %v", source.Name, group, err)
				continue
			}
			if _, err := state.EnsureManagedAllowGroup(source.Path, indexPath, group, access.RuleOriginDynamic); err != nil {
				if errors.Is(err, access.ErrManagedGroupConflict) {
					logger.Warningf("group folders: source %q skipped group %q: path %q already has access grants for another group", source.Name, group, indexPathString)
					continue
				}
				logger.Warningf("group folders: source %q group %q access rule failed: %v", source.Name, group, err)
				continue
			}
			refreshSourceDirectory(source.Name, indexPath)
			logger.Debugf("group folders: source %q provisioned group %q at %q", source.Name, group, indexPathString)
		}
	}
}

// hasPersistedGroupConflict reports whether the canonical access rule for
// indexPath already grants a different managed or allowed group.
func hasPersistedGroupConflict(sourcePath string, indexPath utils.IndexPath, group string) bool {
	existing, ok := state.GetFrontendRules(sourcePath, indexPath)
	if !ok {
		return false
	}
	for _, managedGroup := range existing.ManagedGroups {
		if managedGroup != group {
			return true
		}
	}
	for _, allowedGroup := range existing.Allow.Groups {
		if allowedGroup != group {
			return true
		}
	}
	return false
}

func configuredPathClaims(mappings map[string]string) map[string]*pathClaim {
	claims := make(map[string]*pathClaim)
	groups := make([]string, 0, len(mappings))
	for group := range mappings {
		groups = append(groups, group)
	}
	sort.Strings(groups)
	for _, group := range groups {
		indexPathString, err := settings.NormalizeGroupFolderSubpath(mappings[group])
		if err != nil {
			continue
		}
		canonical := access.CanonicalRuleKey(utils.IndexPathFromNormalized(indexPathString, true))
		if claim, ok := claims[canonical]; ok {
			if claim.path == indexPathString {
				claim.groups[group] = struct{}{}
			}
			continue
		}
		claims[canonical] = &pathClaim{path: indexPathString, groups: map[string]struct{}{group: {}}}
	}
	return claims
}

// hasCaseInsensitiveSibling reports whether an existing directory entry along
// indexPath differs only by case from the requested segment.
func hasCaseInsensitiveSibling(root, indexPath string) bool {
	trimmed := strings.TrimPrefix(indexPath, "/")
	segments := strings.Split(trimmed, "/")
	current := root
	for _, segment := range segments {
		entries, err := os.ReadDir(current)
		if err != nil {
			return false
		}
		exact := false
		for _, entry := range entries {
			if entry.Name() == segment {
				exact = true
				continue
			}
			if strings.ToLower(entry.Name()) == strings.ToLower(segment) {
				return true
			}
		}
		if !exact {
			return false
		}
		current = filepath.Join(current, segment)
	}
	return false
}

func compileOptionalRegex(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	return regexp.Compile(pattern)
}

func refreshSourceDirectory(sourceName string, indexPath utils.IndexPath) {
	if err := indexing.EnsureDirectoryIndexed(sourceName, indexPath.String()); err != nil {
		logger.Debugf("group folders: refresh %q in source %q: %v", indexPath.String(), sourceName, err)
	}
}

// resolveWithinRoot validates and resolves a normalized source-relative index
// path to a filesystem path strictly inside root. It also guards against
// symlink escapes by resolving the nearest existing ancestor.
func resolveWithinRoot(root, indexPath string) (string, error) {
	rootAbs, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("resolve source root: %w", err)
	}
	if strings.ContainsRune(indexPath, '\x00') {
		return "", fmt.Errorf("path contains NUL byte")
	}
	trimmed := strings.TrimPrefix(indexPath, "/")
	if trimmed == "" || strings.Contains(trimmed, "\\") {
		return "", fmt.Errorf("invalid group folder path %q", indexPath)
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == ".." || segment == "." || segment == "" {
			return "", fmt.Errorf("invalid group folder path %q", indexPath)
		}
	}
	target := filepath.Join(rootAbs, filepath.FromSlash(trimmed))
	rel, err := filepath.Rel(rootAbs, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("group folder path %q escapes source root", indexPath)
	}

	realRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("source root %q does not exist", rootAbs)
		}
		return "", fmt.Errorf("resolve source root: %w", err)
	}
	// Check the nearest existing ancestor (or the target itself) after symlink
	// resolution to detect symlinked parents escaping the source root.
	probe := target
	for {
		_, statErr := os.Lstat(probe)
		if statErr == nil {
			resolved, evalErr := filepath.EvalSymlinks(probe)
			if evalErr != nil {
				return "", fmt.Errorf("resolve group folder path: %w", evalErr)
			}
			relToRoot, relErr := filepath.Rel(realRoot, resolved)
			if relErr != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(os.PathSeparator)) || filepath.IsAbs(relToRoot) {
				return "", fmt.Errorf("group folder path %q resolves outside the source root", indexPath)
			}
			break
		}
		if !os.IsNotExist(statErr) {
			return "", fmt.Errorf("inspect group folder path: %w", statErr)
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	return target, nil
}

func ensureGroupDirectory(root, indexPath string, create bool, mode os.FileMode) error {
	if _, err := resolveWithinRoot(root, indexPath); err != nil {
		return err
	}
	if !create {
		return nil
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return fmt.Errorf("open source root: %w", err)
	}
	defer rootHandle.Close()
	rel := strings.TrimPrefix(indexPath, "/")
	_, statErr := rootHandle.Lstat(rel)
	created := os.IsNotExist(statErr)
	if statErr != nil && !created {
		return fmt.Errorf("inspect directory: %w", statErr)
	}
	if err := rootHandle.MkdirAll(rel, mode.Perm()); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	if created {
		// MkdirAll applies the process umask; enforce the configured mode.
		if err := rootHandle.Chmod(rel, mode); err != nil {
			return fmt.Errorf("set directory mode: %w", err)
		}
	}
	// Defense in depth after creation; os.Root prevents symlink escapes during creation.
	if _, err := resolveWithinRoot(root, indexPath); err != nil {
		return err
	}
	return nil
}
