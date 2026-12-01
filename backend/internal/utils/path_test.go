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
