package settings

import (
	"path"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// deprecated: ExpandBackendScopesForCreateUserDir only mutates frozen user JSON.
// v2.3 source grants are group bindings; path access rules hide/show (including subtrees).
// This only mutates frozen user JSON and is not called on create/login.
func ExpandBackendScopesForCreateUserDir(u *users.User) {
	if u == nil || u.Username == "" || u.Username == users.AnonymousUserName {
		return
	}
	cleanedUserName := users.CleanUsername(u.Username)
	if cleanedUserName == "" || cleanedUserName == "-" || cleanedUserName == "." {
		return
	}
	for i, scope := range u.BackendScopes {
		source, ok := Config.Server.SourceMap[scope.Path]
		if !ok {
			continue
		}
		if !source.Config.CreateUserDir {
			continue
		}
		// Keep expansion idempotent so a scope that already ends in the user's directory is left
		// alone. The source's defaultUserScope itself is not a user's home:
		// a user named after its last element ("users" with "/users") gets "/users/users".
		if scopeBaseName(scope.Scope) == cleanedUserName && !sameScopePath(scope.Scope, source.Config.DefaultUserScope) {
			continue
		}
		u.BackendScopes[i].Scope = JoinUnixScopePath(scope.Scope, cleanedUserName)
	}
}

// JoinUnixScopePath joins a source-relative scope with a single path element.
func JoinUnixScopePath(base, elem string) string {
	return joinUnixScopePath(base, elem)
}

func sameScopePath(a, b string) bool {
	return path.Clean("/"+a) == path.Clean("/"+b)
}

func scopeBaseName(scope string) string {
	scope = strings.TrimSuffix(scope, "/")
	if scope == "" || scope == "/" {
		return "/"
	}
	i := strings.LastIndex(scope, "/")
	if i < 0 {
		return scope
	}
	return scope[i+1:]
}

func joinUnixScopePath(base, elem string) string {
	base = strings.TrimSuffix(base, "/")
	if base == "" || base == "/" {
		return "/" + strings.TrimPrefix(elem, "/")
	}
	return base + "/" + strings.TrimPrefix(elem, "/")
}
