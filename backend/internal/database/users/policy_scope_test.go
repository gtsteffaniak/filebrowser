package users

import (
	"fmt"
	"testing"
)

type fakePolicyAccess struct {
	paths []string
}

func (f fakePolicyAccess) ScopeForSourcePath(userID uint64, username, sourcePath string) (string, error) {
	return f.EffectiveScope(userID, username, sourcePath, "")
}

func (f fakePolicyAccess) EffectiveScope(userID uint64, username, sourcePath, jsonScope string) (string, error) {
	if !f.HasSourcePath(userID, username, sourcePath) {
		return "", fmt.Errorf("scope not found for source %v", sourcePath)
	}
	if jsonScope != "" {
		return jsonScope, nil
	}
	return "/", nil
}

func (f fakePolicyAccess) HasSourcePath(userID uint64, username, sourcePath string) bool {
	for _, p := range f.paths {
		if p == sourcePath {
			return true
		}
	}
	return false
}

func (f fakePolicyAccess) SourcePaths(userID uint64, username string) []string {
	return f.paths
}

func (f fakePolicyAccess) FilePermsForSourcePath(userID uint64, username, sourcePath, jsonScope string) (SourceFilePermissions, bool) {
	_, perms, ok := f.ResolveSource(userID, username, sourcePath, jsonScope)
	return perms, ok
}

func (f fakePolicyAccess) ResolveSource(userID uint64, username, sourcePath, jsonScope string) (string, SourceFilePermissions, bool) {
	scope, err := f.EffectiveScope(userID, username, sourcePath, jsonScope)
	if err != nil {
		return "", DenyAllSourceFilePermissions(), false
	}
	return scope, SourceFilePermissions{View: true, Download: true}, true
}

func TestGetFrontendScopes_RespectsJsonAndDefaultScope(t *testing.T) {
	prev := policyAccess
	t.Cleanup(func() { SetPolicyAccess(prev) })
	SetPolicyAccess(fakePolicyAccess{paths: []string{"/vol/media"}})
	SetSourceConfig(&SourceConfigProvider{
		GetSourceByPath: func(path string) (SourceInfo, bool) {
			if path == "/vol/media" {
				return SourceInfo{Path: path, Name: "media", DefaultUserScope: "/students"}, true
			}
			return SourceInfo{}, false
		},
		GetSourceByName: func(name string) (SourceInfo, bool) {
			return SourceInfo{}, false
		},
	})
	t.Cleanup(func() {
		SetSourceConfig(nil)
		SetSourceNameResolver(nil)
	})

	jsonUser := &User{
		ID: 1,
		BackendScopes: []BackendScope{{
			Path:  "/vol/media",
			Scope: "/home/alice",
		}},
	}
	got := jsonUser.GetFrontendScopes()
	if len(got) != 1 || got[0].Scope != "/home/alice" {
		t.Fatalf("json scope should tighten binding, got %+v", got)
	}

	defaultUser := &User{ID: 2}
	got = defaultUser.GetFrontendScopes()
	if len(got) != 1 || got[0].Scope != "/" {
		t.Fatalf("empty json must not use defaultUserScope as a grant, got %+v", got)
	}
}

func TestGetFrontendScopes_InstalledPolicyDoesNotUseJson(t *testing.T) {
	prev := policyAccess
	t.Cleanup(func() {
		SetPolicyAccess(prev)
		SetSourceConfig(nil)
		SetSourceNameResolver(nil)
	})
	SetPolicyAccess(fakePolicyAccess{})
	SetSourceNameResolver(func(name string) (string, error) {
		if name == "media" {
			return "/vol/media", nil
		}
		return "", fmt.Errorf("unknown source")
	})
	SetSourceConfig(&SourceConfigProvider{
		GetSourceByPath: func(path string) (SourceInfo, bool) {
			if path == "/vol/media" {
				return SourceInfo{Path: path, Name: "media"}, true
			}
			return SourceInfo{}, false
		},
		GetSourceByName: func(name string) (SourceInfo, bool) {
			return SourceInfo{}, false
		},
	})
	user := &User{
		ID: 1,
		BackendScopes: []BackendScope{{
			Path:  "/vol/media",
			Scope: "/",
			Permissions: SourceFilePermissions{
				View: true, Download: true, Create: true, Modify: true, Delete: true,
			},
		}},
	}
	if got := user.GetFrontendScopes(); len(got) != 0 {
		t.Fatalf("no group binding must hide frozen json scopes, got %+v", got)
	}
	if _, err := user.GetScopeForSourcePath("/vol/media"); err == nil {
		t.Fatal("no group binding must deny GetScope")
	}
	if _, err := user.FilePermsForSourceName("media"); err == nil {
		t.Fatal("no group binding must deny file perms")
	}
}
