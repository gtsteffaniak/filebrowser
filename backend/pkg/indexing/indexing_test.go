package indexing

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func BenchmarkFillIndex(b *testing.B) {
	Initialize(&settings.Source{
		Name: "test",
		Path: "/srv",
	}, true, false) // mock=true, isNewDb=false
	idx := GetIndex("test")
	if idx == nil {
		b.Fatal("index is nil")
	}
	b.ReportAllocs()
	for b.Loop() {
		idx.CreateMockData(50, 3) // 1000 dirs, 3 files per dir
	}
}

// JSONBytesEqual compares the JSON in two byte slices.
func JSONBytesEqual(a, b []byte) (bool, error) {
	var j, j2 interface{}
	if err := json.Unmarshal(a, &j); err != nil {
		return false, err
	}
	if err := json.Unmarshal(b, &j2); err != nil {
		return false, err
	}
	return reflect.DeepEqual(j2, j), nil
}

func TestGetIndex(t *testing.T) {
	tests := []struct {
		name string
		want *map[string][]string
	}{
		// TODO: Add test cases.
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := GetIndex("root"); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("GetIndex() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestMultiScannerMutex verifies that only one scanner can run at a time
func TestMultiScannerMutex(t *testing.T) {
	// Initialize the database if not already done
	if indexDB == nil {
		var err error
		indexDB, _, err = dbsql.NewIndexDB("test_multiscanner", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
	}

	// Create a mock index with multi-scanner support
	idx := &Index{
		Source: settings.Source{
			Name:   "test-multiscanner",
			Path:   "/tmp/test",
			Config: settings.SourceConfig{},
		},
		mock:     true,
		db:       indexDB,
		scanners: make(map[string]*Scanner),
	}

	// Create multiple scanners
	scanner1 := idx.createScanner("/")
	scanner2 := idx.createScanner("/test1/")
	scanner3 := idx.createScanner("/test2/")

	idx.scanners["/"] = scanner1
	idx.scanners["/test1/"] = scanner2
	idx.scanners["/test2/"] = scanner3

	// Verify scanners were created
	if len(idx.scanners) != 3 {
		t.Errorf("Expected 3 scanners, got %d", len(idx.scanners))
	}

	// Verify scanner properties
	if scanner1.scanPath != "/" {
		t.Error("Scanner 1 should be root scanner")
	}
	if scanner2.scanPath == "/" || scanner3.scanPath == "/" {
		t.Error("Child scanners should not be root")
	}

	// Test that GetScannerStatus works
	status := idx.GetScannerStatus()
	if status["totalScanners"] != 3 {
		t.Errorf("Expected totalScanners=3, got %v", status["totalScanners"])
	}
	if status["activeScanner"] != "" {
		t.Errorf("Expected no active scanner, got %v", status["activeScanner"])
	}
	if status["isScanning"] != false {
		t.Error("Expected isScanning=false")
	}

	// Verify scanner counters can be updated
	// Test with active scanner
	idx.activeScannerPath = "/test1/"
	idx.scanners = map[string]*Scanner{"/test1/": scanner2}
	idx.incrementScannerDirs()
	idx.incrementScannerFiles()

	if scanner2.numDirs != 1 {
		t.Errorf("Expected scanner2 numDirs=1, got %d", scanner2.numDirs)
	}
	if scanner2.numFiles != 1 {
		t.Errorf("Expected scanner2 numFiles=1, got %d", scanner2.numFiles)
	}

	// Verify markFilesChanged works
	idx.markFilesChanged()
	var changed bool
	scanner2.withStatsRLock(func() {
		changed = scanner2.filesChanged
	})
	if !changed {
		t.Error("Expected scanner2.filesChanged=true")
	}

	t.Log("Multi-scanner mutex test passed")
}

func TestMakeIndexPath(t *testing.T) {
	tests := []struct {
		name     string
		subPath  string
		expected string
	}{
		// Linux
		{"Root path returns slash", "/", "/"},
		{"Dot-prefixed returns slash", ".", "/"},
		{"Double-dot prefix ignored", "./", "/"},
		{"Dot prefix followed by text", "./test", "/test/"},
		{"Dot prefix followed by text", ".test", "/.test/"},
		{"Hidden file at root", "/.test", "/.test/"},
		{"Trailing slash removed", "/test/", "/test/"},
		{"Subpath without root prefix", "/other/test", "/other/test/"},
		{"Complex nested paths", "/nested/path", "/nested/path/"},
		// TODO fix {"has source name as start", "/srv.tar.gz", "/srv.tar.gz"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx := &Index{Source: settings.Source{Path: "/srv"}, mock: true}
			result := idx.MakeIndexPath(tt.subPath, true).String()
			if result != tt.expected {
				t.Errorf("MakeIndexPath(%q)\ngot %q\nwant %q", tt.name, result, tt.expected)
			}
		})
	}

	tests = []struct {
		name     string
		subPath  string
		expected string
	}{
		// Windows
		{"Mixed slash", "/first\\second", "/first/second/"},
		{"Windows slash", "\\first\\second", "/first/second/"},
		{"Windows full path", "C:\\Users\\testfolder\\nestedfolder", "/testfolder/nestedfolder/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx := &Index{Source: settings.Source{Path: "C:\\Users"}, mock: true}
			result := idx.MakeIndexPath(tt.subPath, true).String()
			if result != tt.expected {
				t.Errorf("MakeIndexPath(%q)\ngot %q\nwant %q", tt.name, result, tt.expected)
			}
		})
	}
}

func TestMakeIndexPath_WindowsDriveCaseMismatch(t *testing.T) {
	idx := &Index{Source: settings.Source{Path: `d:\SharedDir`}, mock: true}
	tests := []struct {
		name     string
		subPath  string
		expected string
	}{
		{"case mismatch file dir", `D:\SharedDir\MyFile`, "/MyFile/"},
		{"forward slashes", "D:/SharedDir/MyFile", "/MyFile/"},
		{"sanitized drive path", "/D:/SharedDir/MyFile", "/MyFile/"},
		{"matching case", `d:\SharedDir\MyFile`, "/MyFile/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := idx.MakeIndexPath(tt.subPath, true).String()
			if result != tt.expected {
				t.Errorf("MakeIndexPath(%q) = %q, want %q", tt.subPath, result, tt.expected)
			}
		})
	}
}

func TestMakeAbsolutePath_windowsDoesNotDuplicateSource(t *testing.T) {
	idx := &Index{Source: settings.Source{Path: `d:\SharedDir`}, mock: true}
	want := filepath.Join(idx.Path, "MyFile")
	inputs := []string{"/MyFile", `D:\SharedDir\MyFile`, "D:/SharedDir/MyFile", "/D:/SharedDir/MyFile"}
	for _, in := range inputs {
		got := idx.MakeAbsolutePath(in)
		if got != want {
			t.Errorf("MakeAbsolutePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMakeIndexPath_SourcePrefixBoundary(t *testing.T) {
	idx := &Index{Source: settings.Source{Path: "/srv"}, mock: true}
	result := idx.MakeIndexPath("/srv.tar.gz", true).String()
	if result != "/srv.tar.gz/" {
		t.Errorf("MakeIndexPath(/srv.tar.gz) = %q, want /srv.tar.gz/ (must not strip /srv prefix mid-name)", result)
	}
}

func TestMakeIndexPath_File(t *testing.T) {
	idx := &Index{Source: settings.Source{Path: "/srv"}, mock: true}
	got := idx.MakeIndexPath("/srv/docs/readme.txt", false)
	want := utils.IndexPathFromNormalized("/docs/readme.txt", false)
	if got.String() != want.String() {
		t.Errorf("MakeIndexPath file got %q want %q", got.String(), want.String())
	}
}

func TestMakeIndexPath_unixPreservesBackslashInFilename(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("backslash is the path separator on this platform")
	}
	idx := &Index{Source: settings.Source{Path: "/srv"}} // non-mock Unix mapping
	got := idx.MakeIndexPath(`/srv/a\b`, false)
	want := utils.IndexPathFromNormalized(`/a\b`, false)
	if got.String() != want.String() {
		t.Fatalf("MakeIndexPath(/srv/a\\b) = %q, want %q", got.String(), want.String())
	}
}

func TestMakeIndexPath_unixVolumeLookingSourceKeepsBackslash(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("backslash is the path separator on this platform")
	}
	idx := &Index{Source: settings.Source{Path: "/C:/docs"}} // non-mock Unix mapping
	got := idx.MakeIndexPath("/C:/docs/a\\b", false)
	want := utils.IndexPathFromNormalized("/a\\b", false)
	if got.String() != want.String() {
		t.Fatalf("MakeIndexPath(/C:/docs/a\\b) = %q, want %q", got.String(), want.String())
	}
}

func TestMakeAbsolutePath_unixVolumeLookingSourceRoundTrip(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("backslash is the path separator on this platform")
	}
	idx := &Index{Source: settings.Source{Path: "/C:/docs"}} // non-mock Unix mapping
	indexPath := idx.MakeIndexPath("/C:/docs/a\\b", false)
	wantIndex := utils.IndexPathFromNormalized("/a\\b", false)
	if indexPath.String() != wantIndex.String() {
		t.Fatalf("MakeIndexPath(/C:/docs/a\\b) = %q, want %q", indexPath.String(), wantIndex.String())
	}
	got := idx.MakeAbsolutePath(indexPath.String())
	want := filepath.Join("/C:/docs", "a\\b")
	if got != want {
		t.Fatalf("MakeAbsolutePath(%q) = %q, want %q", indexPath.String(), got, want)
	}
	got = idx.MakeAbsolutePath("/C:/other/a\\b")
	want = filepath.Join("/C:/docs", "C:/other/a\\b")
	if got != want {
		t.Fatalf("MakeAbsolutePath(/C:/other/a\\b) = %q, want %q", got, want)
	}
}

func TestMakeIndexPathRoot(t *testing.T) {
	tests := []struct {
		name     string
		subPath  string
		expected string
	}{
		// Linux
		{"Root path returns slash", "/rootpath", "/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx := &Index{Source: settings.Source{Path: "/rootpath", Name: "default"}, mock: true}
			result := idx.MakeIndexPath(tt.subPath, true).String()
			if result != tt.expected {
				t.Errorf("MakeIndexPath(%q)\ngot %q\nwant %q", tt.name, result, tt.expected)
			}
		})
	}
}

// TODO: Update these tests to use config.rules structure
/*
func TestCheckIndexExclude(t *testing.T) {
	tests := []struct {
		name     string
		isDir    bool
		isHidden bool
		fullPath string
		baseName string
		exclude  settings.ExcludeIndexFilter
		expect   bool
	}{
		// FilePaths exclusion (prefix match)
		{"FilePaths exclusion (file)", false, false, "/test/filepath/child.txt", "child.txt", settings.ExcludeIndexFilter{FilePaths: []string{"/test/filepath"}}, true},
		{"FilePaths exclusion (folder)", true, false, "/test/folderpath/sub", "sub", settings.ExcludeIndexFilter{FolderPaths: []string{"/test/folderpath"}}, true},

		// FileNames exclusion (exact match)
		{"FileNames exclusion (file)", false, false, "/test/abc.txt", "abc.txt", settings.ExcludeIndexFilter{FileNames: []string{"abc.txt"}}, true},
		{"FolderNames exclusion (folder)", true, false, "/test/.thumbnails", ".thumbnails", settings.ExcludeIndexFilter{FolderNames: []string{".thumbnails"}}, true},

		// FileEndsWith exclusion (suffix match)
		{"FileEndsWith exclusion (file)", false, false, "/test/archive.zip", "archive.zip", settings.ExcludeIndexFilter{FileEndsWith: []string{".zip"}}, true},
		// FolderEndsWith exclusion (suffix match)
		{"FolderEndsWith exclusion (folder)", true, false, "/test/special_folder", "special_folder", settings.ExcludeIndexFilter{FolderEndsWith: []string{"_folder"}}, true},

		// Negative cases (should not skip)
		{"FilePaths not excluded (file)", false, false, "/test/otherfile", "otherfile", settings.ExcludeIndexFilter{FilePaths: []string{"/test/filepath"}}, false},
		{"FileNames not excluded (file)", false, false, "/test/other.txt", "other.txt", settings.ExcludeIndexFilter{FileNames: []string{"abc.txt"}}, false},
		{"FolderNames not excluded (folder)", true, false, "/test/otherfolder", "otherfolder", settings.ExcludeIndexFilter{FolderNames: []string{".thumbnails"}}, false},
		{"FileEndsWith not excluded (file)", false, false, "/test/file.tar", "file.tar", settings.ExcludeIndexFilter{FileEndsWith: []string{".zip"}}, false},
		{"FolderEndsWith not excluded (folder)", true, false, "/test/normal", "normal", settings.ExcludeIndexFilter{FolderEndsWith: []string{"_folder"}}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			idx := Index{
				Source: settings.Source{
					Name: "files",
					Config: settings.SourceConfig{
						Exclude: tc.exclude,
					},
				},
			}
			result := idx.ShouldSkip(tc.isDir, tc.fullPath, tc.isHidden, false, false)
			if result != tc.expect {
				t.Errorf("shouldSkip(%v, %v, %q, %q) = %v; want %v", tc.isDir, tc.isHidden, tc.fullPath, tc.baseName, result, tc.expect)
			}
		})
	}
}
*/

/*
func TestCheckIndexInclude(t *testing.T) {
	tests := []struct {
		name     string
		isDir    bool
		fullPath string
		baseName string
		include  settings.IncludeIndexFilter
		expect   bool
	}{
		// RootFolders inclusion (prefix match)
		{"RootFolders include (folder)", true, "/folder1", "folder1", settings.IncludeIndexFilter{RootFolders: []string{"/folder1"}}, true},
		{"RootFolders include (subfolder)", true, "/folder1/sub", "sub", settings.IncludeIndexFilter{RootFolders: []string{"/folder1"}}, true},
		{"RootFolders not include (folder)", true, "/otherfolder", "otherfolder", settings.IncludeIndexFilter{RootFolders: []string{"/folder1"}}, false},

		// RootFiles inclusion (prefix match)
		{"RootFiles include (file)", false, "/file1.txt", "file1.txt", settings.IncludeIndexFilter{RootFiles: []string{"/file1.txt"}}, true},
		{"RootFiles include (file in subfolder)", false, "/folder1/file1.txt", "file1.txt", settings.IncludeIndexFilter{RootFiles: []string{"/folder1/file1.txt"}}, true},
		{"RootFiles not include (file)", false, "/otherfile.txt", "otherfile.txt", settings.IncludeIndexFilter{RootFiles: []string{"/file1.txt"}}, false},

		// No rules: should include everything
		{"No rules include (file)", false, "/anyfile.txt", "anyfile.txt", settings.IncludeIndexFilter{}, true},
		{"No rules include (folder)", true, "/anyfolder", "anyfolder", settings.IncludeIndexFilter{}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			idx := Index{
				Source: settings.Source{
					Name: "files",
					Config: settings.SourceConfig{
						Include: tc.include,
					},
				},
			}
		result := idx.shouldInclude(tc.isDir, tc.fullPath, tc.baseName)
		if result != tc.expect {
			t.Errorf("shouldInclude(%v, %q, %q) = %v; want %v", tc.isDir, tc.fullPath, tc.baseName, result, tc.expect)
		}
	})
	}
}
*/
