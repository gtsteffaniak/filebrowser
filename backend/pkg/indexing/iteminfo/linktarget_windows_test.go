//go:build windows

package iteminfo

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestToExtendedLengthPath(t *testing.T) {
	longTail := strings.Repeat("a", 260)
	longSlashTail := strings.Repeat("sub/", 70) + "file"
	longBackslashTail := strings.Repeat(`sub\`, 70) + "file"

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "short drive path unchanged",
			in:   `C:\src\file.txt`,
			want: `C:\src\file.txt`,
		},
		{
			name: "short UNC unchanged",
			in:   `\\server\share\file.txt`,
			want: `\\server\share\file.txt`,
		},
		{
			name: "already extended-length prefixed unchanged",
			in:   `\\?\C:\` + longTail,
			want: `\\?\C:\` + longTail,
		},
		{
			name: "already device-prefixed unchanged",
			in:   `\\.\C:\` + longTail,
			want: `\\.\C:\` + longTail,
		},
		{
			name: "long drive path gets extended-length prefix",
			in:   `C:\` + longTail,
			want: `\\?\C:\` + longTail,
		},
		{
			name: "long drive path with forward slashes is prefixed and normalized",
			in:   "C:/" + longSlashTail,
			want: `\\?\C:\` + longBackslashTail,
		},
		{
			name: "long UNC path becomes UNC extended-length path",
			in:   `\\server\share\` + longTail,
			want: `\\?\UNC\server\share\` + longTail,
		},
		{
			name: "long relative path unchanged",
			in:   `relative\` + longTail,
			want: `relative\` + longTail,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := toExtendedLengthPath(tc.in); got != tc.want {
				t.Fatalf("toExtendedLengthPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestStripFinalPathPrefix(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "dos drive prefix",
			in:   `\\?\C:\src\a`,
			want: `C:\src\a`,
		},
		{
			name: "unc prefix",
			in:   `\\?\UNC\srv\share\a`,
			want: `\\srv\share\a`,
		},
		{
			name: "plain path unchanged",
			in:   `C:\plain`,
			want: `C:\plain`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripFinalPathPrefix(tc.in); got != tc.want {
				t.Fatalf("stripFinalPathPrefix(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestCanonicalContainmentPath(t *testing.T) {
	drive := "C:"

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "strips dos extended-length prefix",
			in:   `\\?\C:\source\file.txt`,
			want: `C:\source\file.txt`,
		},
		{
			name: "strips unc extended-length prefix",
			in:   `\\?\UNC\srv\share\file.txt`,
			want: `\\srv\share\file.txt`,
		},
		{
			name: "uppercases lowercase drive letter only",
			in:   `c:\Source\sub\İ`,
			want: drive + `\Source\sub\İ`,
		},
		{
			name: "strips dos prefix and uppercases lowercase drive letter",
			in:   `\\?\c:\source\file.txt`,
			want: drive + `\source\file.txt`,
		},
		{
			name: "cleans redundant segments",
			in:   filepath.FromSlash("c:/source/sub/../file.txt"),
			want: filepath.FromSlash(drive + "/source/file.txt"),
		},
		{
			name: "preserves unix path case and cleans",
			in:   "/var/Source/i/../\u0130/private",
			want: filepath.FromSlash("/var/Source/\u0130/private"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := canonicalContainmentPath(tc.in); got != tc.want {
				t.Fatalf("canonicalContainmentPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
