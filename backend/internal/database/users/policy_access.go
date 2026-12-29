package users

// PolicyAccess resolves source membership and file actions from group-managed
// policy. When set, GetScope/HasSource/FilePerms ignore frozen BackendScopes.
type PolicyAccess interface {
	ScopeForSourcePath(userID uint64, username, sourcePath string) (string, error)
	EffectiveScope(userID uint64, username, sourcePath, jsonScope string) (string, error)
	HasSourcePath(userID uint64, username, sourcePath string) bool
	SourcePaths(userID uint64, username string) []string
	FilePermsForSourcePath(userID uint64, username, sourcePath, jsonScope string) (SourceFilePermissions, bool)
	ResolveSource(userID uint64, username, sourcePath, jsonScope string) (scope string, perms SourceFilePermissions, ok bool)
}

var policyAccess PolicyAccess

// SetPolicyAccess installs the group-policy resolver used at request time.
func SetPolicyAccess(p PolicyAccess) {
	policyAccess = p
}

func (u *User) usesPolicyAccess() bool {
	return u != nil && policyAccess != nil
}

// PolicyAccessInstalled reports whether group-managed source access is in use.
func PolicyAccessInstalled() bool {
	return policyAccess != nil
}
