package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

// MakeUserDir makes the user directory according to settings.
func MakeUserDir(fullPath string) error {
	if err := os.MkdirAll(fullPath, os.ModePerm); err != nil {
		return err
	}
	return nil
}

func MakeUserDirs(u *users.User, createDir bool) error {
	if u.Permissions.Admin {
		return nil
	}
	cleanedUserName := users.CleanUsername(u.Username)
	if cleanedUserName == "" || cleanedUserName == "-" || cleanedUserName == "." {
		return fmt.Errorf("MakeUserDirs: invalid user for home dir creation: [%s]", u.Username)
	}
	paths := u.GetSourcePaths()
	if len(paths) == 0 {
		for _, scope := range u.BackendScopes {
			paths = append(paths, scope.Path)
		}
	}
	for _, sourcePath := range paths {
		source, ok := settings.Config.Server.SourceMap[sourcePath]
		if !ok {
			return fmt.Errorf("MakeUserDirs: source not found: %s", sourcePath)
		}
		if !settings.EffectiveCreateUserDir(source) {
			continue
		}
		scope, err := u.GetScopeForSourcePath(sourcePath)
		if err != nil || scope == "" || scope == "/" {
			continue
		}
		fullPath := filepath.Join(source.Path, filepath.FromSlash(scope))
		if !pathInsideSource(source.Path, fullPath) {
			return fmt.Errorf("MakeUserDirs: home %s is outside source %s", fullPath, source.Path)
		}
		parentDir := filepath.Dir(fullPath)
		if createDir {
			if !Exists(parentDir) {
				if err := MakeUserDir(parentDir); err != nil {
					logger.Errorf("MakeUserDirs: failed to create parent scope directory: %s - %v", scope, err)
					continue
				}
			}
			if err := MakeUserDir(fullPath); err != nil {
				return fmt.Errorf("MakeUserDirs: failed to create user home dir: %s", err)
			}
		} else if !Exists(fullPath) {
			return fmt.Errorf("MakeUserDirs: scope folder does not exist: %s", fullPath)
		}
	}
	return nil
}

func pathInsideSource(sourceRoot, fullPath string) bool {
	rootAbs, err := filepath.Abs(sourceRoot)
	if err != nil {
		return false
	}
	homeAbs, err := filepath.Abs(fullPath)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(rootAbs, homeAbs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
