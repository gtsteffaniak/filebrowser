package utils

import (
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

func GetParentDirectoryPath(path string) string {
	if path == "/" || path == "" {
		return ""
	}
	path = strings.TrimSuffix(path, "/") // Remove trailing slash if any
	lastSlash := strings.LastIndex(path, "/")
	if lastSlash == -1 {
		return "" // No parent directory for a relative path without slashes
	}
	if lastSlash == 0 {
		return "/" // If the last slash is the first character, return root
	}
	return path[:lastSlash]
}

func GetLastComponent(path string) string {
	if path == "" {
		return ""
	}
	path = strings.TrimSuffix(path, "/") // Remove trailing slash if any
	lastSlash := strings.LastIndex(path, "/")
	if lastSlash == -1 {
		return path // No parent directory for a relative path without slashes
	}
	return path[lastSlash+1:]
}

func JoinPathAsUnix(parts ...string) string {
	joinedPath := filepath.Join(parts...)
	if runtime.GOOS == "windows" {
		joinedPath = strings.ReplaceAll(joinedPath, "\\", "/")
	}
	return joinedPath
}

// CleanIndexPathSegment normalizes an index path segment and clamps ".." at the virtual root.
func CleanIndexPathSegment(segment string) string {
	return strings.TrimPrefix(path.Clean("/"+segment), "/")
}

// JoinScopedIndexPath joins a user's index scope with a sanitized path segment.
// Unlike filepath.Join, a leading slash on rel does not discard scope (avoids absolute-path scope bypass).
func JoinScopedIndexPath(scope, rel string) string {
	rel = CleanIndexPathSegment(rel)
	scope = strings.TrimRight(scope, "/")
	if rel == "" {
		if scope == "" || scope == "/" {
			return "/"
		}
		return scope
	}
	if scope == "" || scope == "/" {
		return "/" + rel
	}
	return scope + "/" + rel
}

// windowsVolumePrefix reports a leading Windows volume like "C:" or "/C:".
// The colon must be followed by a slash or end of string so "C:notes" is not treated as a volume.
func windowsVolumePrefix(p string) (prefix string, rest string, ok bool) {
	p = strings.ReplaceAll(p, `\`, "/")
	start := 0
	if strings.HasPrefix(p, "/") && len(p) >= 3 && isDriveLetter(p[1]) && p[2] == ':' {
		start = 1
	}
	if len(p) < start+2 || !isDriveLetter(p[start]) || p[start+1] != ':' {
		return "", p, false
	}
	end := start + 2
	if end < len(p) && p[end] != '/' {
		return "", p, false
	}
	return p[:end], p[end:], true
}

func isDriveLetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func convertBackslash(p string) bool {
	if filepath.Separator == '\\' {
		return true
	}
	// On Unix, only convert native drive paths (C:\\ or C:/). A POSIX path
	// that merely starts with /C: is a real directory, not a volume, so a
	// backslash in a filename under /C:/docs must be preserved.
	_, _, ok := windowsVolumePrefix(p)
	if !ok {
		return false
	}
	n := strings.ReplaceAll(p, "\\", "/")
	return !strings.HasPrefix(n, "/")
}

func normalizeSlashPath(p string) string {
	if convertBackslash(p) {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	if p == "" {
		return p
	}
	return path.Clean(p)
}

func sourcePrefixCandidates(sourceRoot string) []string {
	src := strings.TrimRight(normalizeSlashPath(sourceRoot), "/")
	if src == "" || src == "." {
		return nil
	}
	out := []string{src}
	if _, _, ok := windowsVolumePrefix(src); ok {
		if strings.HasPrefix(src, "/") {
			out = append(out, strings.TrimPrefix(src, "/"))
		} else {
			out = append(out, "/"+src)
		}
	}
	return out
}

func pathCandidates(p string) []string {
	np := normalizeSlashPath(p)
	out := []string{np}
	if _, _, ok := windowsVolumePrefix(np); ok && strings.HasPrefix(np, "/") {
		out = append(out, strings.TrimPrefix(np, "/"))
	}
	return out
}

func caseInsensitiveCompare(parts ...string) bool {
	for _, p := range parts {
		if _, _, ok := windowsVolumePrefix(p); ok {
			return true
		}
	}
	return false
}

// foldPrefixByteLen returns the byte length of a prefix of s that lowercases
// to foldedPrefix, or -1 if there is no such prefix. Path case-folding can
// change byte length (Go maps K to k), so callers must not slice with len(src).
func foldPrefixByteLen(s, foldedPrefix string) int {
	for i := 0; i <= len(s); i++ {
		if i < len(s) && !utf8.RuneStart(s[i]) {
			continue
		}
		if strings.ToLower(s[:i]) == foldedPrefix {
			return i
		}
	}
	return -1
}

// RelativizeHostPath returns a slash-separated path relative to sourceRoot when
// hostOrIndexPath is the source itself or a path under it. Comparison is
// case-insensitive for Windows volume paths (C:\ vs c:/ vs /C:/) and only
// strips at a path boundary, so source "/srv" does not match "/srv.tar.gz".
// The second result is false when hostOrIndexPath is not under sourceRoot.
func RelativizeHostPath(sourceRoot, hostOrIndexPath string) (string, bool) {
	sources := sourcePrefixCandidates(sourceRoot)
	if len(sources) == 0 {
		return "", false
	}
	cands := pathCandidates(hostOrIndexPath)
	ci := caseInsensitiveCompare(append(sources, cands...)...)
	for _, src := range sources {
		srcCmp := src
		if ci {
			srcCmp = strings.ToLower(src)
		}
		for _, cand := range cands {
			candCmp := cand
			if ci {
				candCmp = strings.ToLower(cand)
			}
			if candCmp == srcCmp {
				return "", true
			}
			if strings.HasPrefix(candCmp, srcCmp+"/") {
				cut := len(src)
				if ci {
					cut = foldPrefixByteLen(cand, srcCmp)
					if cut < 0 {
						continue
					}
				}
				rel := cand[cut:]
				return strings.TrimPrefix(rel, "/"), true
			}
		}
	}
	return "", false
}

// JoinUnderSourceRoot maps an index path onto a source filesystem root without treating
// indexPath as a host-absolute path (filepath.Join would discard sourceRoot when indexPath starts with "/").
// A Windows volume host path that is the source root or a file under it (including
// mismatched case or slashes) is first reduced to a path relative to the source.
// Regular index paths are not relativized: source /srv and index /srv/x must
// resolve to /srv/srv/x, not /srv/x.
func JoinUnderSourceRoot(sourceRoot, indexPath string) string {
	_, _, indexIsVolume := windowsVolumePrefix(indexPath)
	// Only relativize Windows volume host paths when the source is a native
	// Windows volume (C: or C:\\, or we are on Windows). A Unix source that
	// merely resembles /C:/docs is a POSIX path: index paths like
	// /C:/other/a\\b stay virtual paths under that source.
	if indexIsVolume && (convertBackslash(sourceRoot) || runtime.GOOS == "windows") {
		rel, under := RelativizeHostPath(sourceRoot, indexPath)
		if under {
			if rel == "" {
				return sourceRoot
			}
			return filepath.Join(sourceRoot, CleanIndexPathSegment(rel))
		}
		// Still volume-absolute and not under sourceRoot: keep the join lexical so
		// filepath.Join cannot drop sourceRoot on Windows.
		if _, rest, vok := windowsVolumePrefix(strings.ReplaceAll(indexPath, `\`, "/")); vok {
			rel := CleanIndexPathSegment(strings.TrimLeft(rest, "/"))
			if rel == "" {
				return sourceRoot
			}
			return filepath.Join(sourceRoot, rel)
		}
	}
	rel := indexPath
	if filepath.Separator == '\\' {
		rel = strings.ReplaceAll(rel, `\`, "/")
	}
	rel = CleanIndexPathSegment(rel)
	if rel == "" {
		return sourceRoot
	}
	return filepath.Join(sourceRoot, rel)
}

// AddTrailingSlashIfNotExists ensures a directory index path has a trailing slash (root stays "/").
func AddTrailingSlashIfNotExists(indexPath string) string {
	if indexPath == "" || indexPath == "/" {
		return "/"
	}
	if indexPath[len(indexPath)-1] != '/' {
		return indexPath + "/"
	}
	return indexPath
}
