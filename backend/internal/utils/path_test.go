package utils

import (
	"path/filepath"
	"testing"
)

func TestJoinScopedIndexPath_absoluteRelDoesNotDropScope(t *testing.T) {
	const scope = "/home/alice"
	got := JoinScopedIndexPath(scope, "/etc/passwd")
	want := "/home/alice/etc/passwd"
	if got != want {
		t.Fatalf("JoinScopedIndexPath(%q, /etc/passwd) = %q, want %q", scope, got, want)
	}
}

func TestJoinScopedIndexPath_traversalResolvedUnderScope(t *testing.T) {
	const scope = "/home/alice"
	got := JoinScopedIndexPath(scope, "/../../../etc/passwd")
	want := "/home/alice/etc/passwd"
	if got != want {
		t.Fatalf("JoinScopedIndexPath(%q, /../../../etc/passwd) = %q, want %q", scope, got, want)
	}
}

func TestJoinScopedIndexPath_relativeTraversalWithoutLeadingSlash(t *testing.T) {
	const scope = "/home/alice"
	got := JoinScopedIndexPath(scope, "../../../etc/passwd")
	want := "/home/alice/etc/passwd"
	if got != want {
		t.Fatalf("JoinScopedIndexPath(%q, ../../../etc/passwd) = %q, want %q", scope, got, want)
	}
}

func TestJoinScopedIndexPath_rootScope(t *testing.T) {
	got := JoinScopedIndexPath("/", "projects/acme/file.txt")
	if got != "/projects/acme/file.txt" {
		t.Fatalf("got %q want /projects/acme/file.txt", got)
	}
}

func TestJoinUnderSourceRoot_absoluteIndexPathStaysUnderSource(t *testing.T) {
	const sourceRoot = "/srv/mount"
	got := JoinUnderSourceRoot(sourceRoot, "/etc/passwd")
	want := filepath.Join(sourceRoot, "etc/passwd")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot = %q, want %q", got, want)
	}
}

func TestJoinUnderSourceRoot_relativeIndexPath(t *testing.T) {
	const sourceRoot = "/srv/mount"
	got := JoinUnderSourceRoot(sourceRoot, "/home/alice/projects/foo")
	want := filepath.Join(sourceRoot, "home/alice/projects/foo")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot = %q, want %q", got, want)
	}
}

func TestJoinUnderSourceRoot_relativeTraversalWithoutLeadingSlash(t *testing.T) {
	const sourceRoot = "/srv/mount"
	got := JoinUnderSourceRoot(sourceRoot, "../../../etc/passwd")
	want := filepath.Join(sourceRoot, "etc/passwd")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot = %q, want %q", got, want)
	}
}

func TestRelativizeHostPath_windowsDriveCaseAndSlashes(t *testing.T) {
	tests := []struct {
		name       string
		sourceRoot string
		hostPath   string
		wantRel    string
		wantUnder  bool
	}{
		{"matching backslashes", `d:\SharedDir`, `d:\SharedDir\MyFile`, "MyFile", true},
		{"case mismatch", `d:\SharedDir`, `D:\SharedDir\MyFile`, "MyFile", true},
		{"forward slashes on host path", `d:\SharedDir`, "D:/SharedDir/MyFile", "MyFile", true},
		{"sanitized leading slash drive", `d:\SharedDir`, "/D:/SharedDir/MyFile", "MyFile", true},
		{"source itself", `d:\SharedDir`, `D:\SharedDir`, "", true},
		{"nested", `C:\Users`, `c:\Users\testfolder\nestedfolder`, "testfolder/nestedfolder", true},
		{"not under other drive", `d:\SharedDir`, `C:\Windows\System32`, "", false},
		{"unix under", "/srv/docs", "/srv/docs/readme.txt", "readme.txt", true},
		{"unix boundary", "/srv", "/srv.tar.gz", "", false},
		{"unix source itself", "/srv", "/srv", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, under := RelativizeHostPath(tt.sourceRoot, tt.hostPath)
			if under != tt.wantUnder || got != tt.wantRel {
				t.Fatalf("RelativizeHostPath(%q, %q) = (%q, %v), want (%q, %v)",
					tt.sourceRoot, tt.hostPath, got, under, tt.wantRel, tt.wantUnder)
			}
		})
	}
}

func TestJoinUnderSourceRoot_windowsHostPathDoesNotDuplicateSource(t *testing.T) {
	const sourceRoot = `d:\SharedDir`
	want := filepath.Join(sourceRoot, "MyFile")
	inputs := []string{
		"/MyFile",
		"MyFile",
		`D:\SharedDir\MyFile`,
		"D:/SharedDir/MyFile",
		"/D:/SharedDir/MyFile",
		`d:\SharedDir\MyFile`,
	}
	for _, in := range inputs {
		got := JoinUnderSourceRoot(sourceRoot, in)
		if got != want {
			t.Errorf("JoinUnderSourceRoot(%q, %q) = %q, want %q", sourceRoot, in, got, want)
		}
	}
}

func TestJoinUnderSourceRoot_unixStillClampsAbsoluteIndexPath(t *testing.T) {
	const sourceRoot = "/srv/mount"
	got := JoinUnderSourceRoot(sourceRoot, "/etc/passwd")
	want := filepath.Join(sourceRoot, "etc/passwd")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot = %q, want %q", got, want)
	}
}

func TestJoinUnderSourceRoot_indexPathStartingWithSourcePrefix(t *testing.T) {
	// Source /srv, host file /srv/srv/x is indexed as /srv/x. Joining that
	// index path must not treat it as a host path and strip /srv again.
	const sourceRoot = "/srv"
	got := JoinUnderSourceRoot(sourceRoot, "/srv/x")
	want := filepath.Join(sourceRoot, "srv/x")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot(%q, /srv/x) = %q, want %q", sourceRoot, got, want)
	}
	got = JoinUnderSourceRoot(sourceRoot, "/srv")
	want = filepath.Join(sourceRoot, "srv")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot(%q, /srv) = %q, want %q (scope /srv is host /srv/srv)", sourceRoot, got, want)
	}
}

func TestJoinUnderSourceRoot_volumePathTraversalStaysUnderSource(t *testing.T) {
	const sourceRoot = "/srv/mount"
	for _, in := range []string{"C:/../../etc/passwd", "/C:/../etc/passwd", "/C:/../../etc/passwd"} {
		got := JoinUnderSourceRoot(sourceRoot, in)
		want := filepath.Join(sourceRoot, "etc/passwd")
		if got != want {
			t.Errorf("JoinUnderSourceRoot(%q, %q) = %q, want %q", sourceRoot, in, got, want)
		}
	}
	got := JoinUnderSourceRoot(`d:\SharedDir`, "C:/../../etc/passwd")
	want := filepath.Join(`d:\SharedDir`, "etc/passwd")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot(windows volume, C:/../../etc/passwd) = %q, want %q", got, want)
	}
}

func TestJoinUnderSourceRoot_unixSourceKeepsWindowsLookingIndexPath(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("Unix source root with a Windows-looking index path is Unix-specific")
	}
	const sourceRoot = "/srv"
	got := JoinUnderSourceRoot(sourceRoot, "/C:/dir/secret")
	want := filepath.Join(sourceRoot, "C:/dir/secret")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot(%q, /C:/dir/secret) = %q, want %q", sourceRoot, got, want)
	}
}

func TestJoinUnderSourceRoot_unixPreservesBackslashInFilename(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("backslash is the path separator on this platform")
	}
	const sourceRoot = "/srv"
	got := JoinUnderSourceRoot(sourceRoot, `a\b`)
	want := filepath.Join(sourceRoot, `a\b`)
	if got != want {
		t.Fatalf("JoinUnderSourceRoot(%q, a\\b) = %q, want %q", sourceRoot, got, want)
	}
}

func TestRelativizeHostPath_unicodeCaseFoldDoesNotPanic(t *testing.T) {
	// Go lowercases K (U+212A) to k, which shortens the source prefix in bytes.
	got, under := RelativizeHostPath("C:/K", "C:/k/x")
	if !under || got != "x" {
		t.Fatalf("RelativizeHostPath(C:/K, C:/k/x) = (%q, %v), want (x, true)", got, under)
	}
	got, under = RelativizeHostPath("C:/KK", "C:/kk/x")
	if !under || got != "x" {
		t.Fatalf("RelativizeHostPath(C:/KK, C:/kk/x) = (%q, %v), want (x, true)", got, under)
	}
}

func TestRelativizeHostPath_unixPreservesBackslashInFilename(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("backslash is the path separator on this platform")
	}
	got, under := RelativizeHostPath("/srv", `/srv/a\b`)
	if !under || got != `a\b` {
		t.Fatalf("RelativizeHostPath(/srv, /srv/a\\b) = (%q, %v), want (a\\b, true)", got, under)
	}
}

func TestRelativizeHostPath_unixVolumeLookingSourceKeepsBackslash(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("backslash is the path separator on this platform")
	}
	got, under := RelativizeHostPath("/C:/docs", "/C:/docs/a\\b")
	if !under || got != "a\\b" {
		t.Fatalf("RelativizeHostPath(/C:/docs, /C:/docs/a\\b) = (%q, %v), want (a\\b, true)", got, under)
	}
}

func TestJoinUnderSourceRoot_unixVolumeLookingSourceKeepsIndexPath(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("backslash is the path separator on this platform")
	}
	got := JoinUnderSourceRoot("/C:/docs", "/C:/other/a\\b")
	want := filepath.Join("/C:/docs", "C:/other/a\\b")
	if got != want {
		t.Fatalf("JoinUnderSourceRoot(/C:/docs, /C:/other/a\\b) = %q, want %q", got, want)
	}
}
