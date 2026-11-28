package indexing

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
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
	drive := "c:"
	if runtime.GOOS == "windows" {
		drive = "C:"
	}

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

func TestTargetWithinRoot(t *testing.T) {
	base := filepath.FromSlash("/base")
	root := filepath.Join(base, "root")

	type targetCase struct {
		name   string
		root   string
		target string
		want   bool
	}

	tests := []targetCase{
		{
			name:   "root itself",
			root:   root,
			target: root,
			want:   true,
		},
		{
			name:   "nested child",
			root:   root,
			target: filepath.Join(root, "child", "x"),
			want:   true,
		},
		{
			name:   "sibling directory",
			root:   root,
			target: filepath.Join(base, "sibling"),
			want:   false,
		},
		{
			name:   "prefix trick",
			root:   root,
			target: root + "evil",
			want:   false,
		},
		{
			name:   "parent of root",
			root:   root,
			target: base,
			want:   false,
		},
		{
			name:   "extended-length root accepts plain target",
			root:   `\\?\` + filepath.FromSlash("C:/source"),
			target: filepath.FromSlash("C:/source/file.txt"),
			want:   true,
		},
		{
			name:   "plain root accepts extended-length target",
			root:   filepath.FromSlash("C:/source"),
			target: `\\?\` + filepath.FromSlash("C:/source/file.txt"),
			want:   true,
		},
		{
			name:   "extended-length root accepts extended-length target",
			root:   `\\?\` + filepath.FromSlash("C:/source"),
			target: `\\?\` + filepath.FromSlash("C:/source/file.txt"),
			want:   true,
		},
		{
			name:   "rejects distinct unicode i vs U+0130",
			root:   filepath.FromSlash("C:/source/i"),
			target: filepath.FromSlash("C:/source/\u0130/private"),
			want:   false,
		},
		{
			name:   "rejects sibling prefix",
			root:   filepath.FromSlash("C:/source"),
			target: filepath.FromSlash("C:/sourceevil"),
			want:   false,
		},
		{
			name:   "rejects unrelated sibling",
			root:   filepath.FromSlash("C:/source"),
			target: filepath.FromSlash("C:/other"),
			want:   false,
		},
		{
			name:   "rejects case-folded components",
			root:   filepath.FromSlash("C:/source/s"),
			target: filepath.FromSlash("C:/source/ſ/private"),
			want:   false,
		},
	}

	if runtime.GOOS == "windows" {
		tests = append(tests,
			targetCase{
				name:   "accepts lowercase drive root with uppercase drive target",
				root:   filepath.FromSlash("c:/source"),
				target: filepath.FromSlash("C:/source/a"),
				want:   true,
			},
			targetCase{
				name:   "windows extended-length root accepts plain target",
				root:   `\\?\C:\source`,
				target: `C:\source\file.txt`,
				want:   true,
			},
			targetCase{
				name:   "windows plain root accepts extended-length target",
				root:   `C:\source`,
				target: `\\?\C:\source\file.txt`,
				want:   true,
			},
			targetCase{
				name:   "windows unc extended-length root accepts plain unc target",
				root:   `\\?\UNC\srv\share`,
				target: `\\srv\share\file.txt`,
				want:   true,
			},
			targetCase{
				name:   "windows plain unc root accepts extended-length unc target",
				root:   `\\srv\share`,
				target: `\\?\UNC\srv\share\file.txt`,
				want:   true,
			},
			targetCase{
				name:   "windows rejects different drive",
				root:   `C:\source`,
				target: `D:\source\file.txt`,
				want:   false,
			},
		)
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := targetWithinRoot(tc.root, tc.target); got != tc.want {
				t.Fatalf("targetWithinRoot(%q, %q) = %v, want %v", tc.root, tc.target, got, tc.want)
			}
		})
	}
}

func TestResolveSymlinksContainedRejectsOutOfRootLink(t *testing.T) {
	base := t.TempDir()
	sourceRoot := filepath.Join(base, "source")
	insideSubdir := filepath.Join(sourceRoot, "subdir")
	outsideDir := filepath.Join(base, "outside")

	if err := os.MkdirAll(insideSubdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}

	insideLink := filepath.Join(sourceRoot, "inside_link")
	if err := os.Symlink(insideSubdir, insideLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	outsideLink := filepath.Join(sourceRoot, "outside_link")
	if err := os.Symlink(outsideDir, outsideLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	idx := symlinkTestIndex(sourceRoot)

	if _, err := idx.resolveSymlinksContained(outsideLink, "/"); !errors.Is(err, liberrors.ErrPathEscapesScope) {
		t.Fatalf("expected ErrPathEscapesScope for out-of-root link, got %v", err)
	}

	got, err := idx.resolveSymlinksContained(insideLink, "/")
	if err != nil {
		t.Fatalf("expected in-root link to resolve, got error: %v", err)
	}
	want, err := resolveLinkTarget(insideSubdir)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("resolveSymlinksContained(%q) = %q, want %q", insideLink, got, want)
	}
}
