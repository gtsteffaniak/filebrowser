//go:build !windows

package iteminfo

import "path/filepath"

func resolveLinkTarget(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

func canonicalContainmentPath(p string) string { return filepath.Clean(p) }

// isLinkReparsePoint returns false because reparse points only exist on Windows.
func isLinkReparsePoint(string) bool { return false }
