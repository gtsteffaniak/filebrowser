package indexing

import (
	"context"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	"github.com/gtsteffaniak/filebrowser/backend/internal/testutil"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/stretchr/testify/assert"
)

func TestMain(m *testing.M) {
	testutil.QuietLogging()
	// Ensure fileutils permissions are set (needed by NewTempDB)
	if fileutils.PermDir == 0 {
		fileutils.SetFsPermissions(0644, 0755)
	}

	// Create a temporary directory for test database files with proper permissions
	tmpDir, err := os.MkdirTemp("", "indexing_test_*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmpDir)

	// Ensure the temp directory has correct permissions
	if err := os.Chmod(tmpDir, 0755); err != nil {
		panic(err)
	}

	// Set the cache directory to the temporary directory
	originalCacheDir := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = tmpDir
	defer func() {
		settings.Config.Server.CacheDir = originalCacheDir
	}()

	// Run the tests
	code := m.Run()

	// Exit with the test result code
	os.Exit(code)
}

func BenchmarkSearchAllIndexes(b *testing.B) {
	Initialize(&settings.Source{Name: "test", Path: "/srv"}, true, false) // mock=true, isNewDb=false
	idx := GetIndex("test")

	idx.CreateMockData(50, 3) // 50 dirs, 3 files per dir

	// Generate 100 random search terms
	searchTerms := utils.GenerateRandomSearchTerms(100)

	b.ReportAllocs()
	for b.Loop() {
		// Execute the SearchAllIndexes function
		for _, term := range searchTerms {
			idx.Search(context.Background(), term, "/", false, DefaultSearchResults, 0, 0, false)
		}
	}
}

func TestParseSearch(t *testing.T) {
	tests := []struct {
		input string
		want  iteminfo.SearchOptions
	}{
		{
			input: "my test search",
			want: iteminfo.SearchOptions{
				Conditions: map[string]bool{"exact": false},
				Terms:      []string{"my test search"},
			},
		},
		{
			input: "case:exact my|test|search",
			want: iteminfo.SearchOptions{
				Conditions: map[string]bool{"exact": true},
				Terms:      []string{"my", "test", "search"},
			},
		},
		{
			input: "house | *car",
			want: iteminfo.SearchOptions{
				Conditions: map[string]bool{"exact": false},
				Terms:      []string{"house", "*car"},
			},
		},
		{
			input: "a||b",
			want: iteminfo.SearchOptions{
				Conditions: map[string]bool{"exact": false},
				Terms:      []string{"a", "b"},
			},
		},
		{
			input: "type:largerThan=100 type:smallerThan=1000 test",
			want: iteminfo.SearchOptions{
				Conditions:  map[string]bool{"exact": false, "larger": true, "smaller": true},
				Terms:       []string{"test"},
				LargerThan:  100,
				SmallerThan: 1000,
			},
		},
		{
			input: "type:audio thisfile",
			want: iteminfo.SearchOptions{
				Conditions: map[string]bool{"exact": false, "audio": true},
				Terms:      []string{"thisfile"},
			},
		},
		{
			input: `"new folder"`,
			want: iteminfo.SearchOptions{
				Conditions: map[string]bool{"exact": false},
				Terms:      []string{"new folder"},
				Quoted:     true,
			},
		},
		{
			input: "type:olderThan=2024-06-01 type:newerThan=2024-01-01 findme",
			want: iteminfo.SearchOptions{
				Conditions:        map[string]bool{"exact": false},
				Terms:             []string{"findme"},
				ModifiedOlderThan: time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC).Unix(),
				ModifiedNewerThan: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Unix(),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			value := iteminfo.ParseSearch(tt.input)
			if !reflect.DeepEqual(value, tt.want) {
				t.Fatalf("\n got:  %+v\n want: %+v", value, tt.want)
			}
		})
	}
}

func TestSearchWhileIndexing(t *testing.T) {
	// Initialize the database if not already done
	if indexDB == nil {
		var err error
		indexDB, _, err = dbsql.NewIndexDB("test_search_while", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
	}

	source := &settings.Source{Name: "test", Path: "/srv"}
	// Initialize ResolvedRules to avoid nil pointer dereference
	source.Config.ResolvedRules = settings.ResolvedRulesConfig{
		FileNames:                make(map[string]settings.ConditionalRule),
		FolderNames:              make(map[string]settings.ConditionalRule),
		FilePaths:                make(map[string]settings.ConditionalRule),
		FolderPaths:              make(map[string]settings.ConditionalRule),
		FileEndsWith:             make([]settings.ConditionalRule, 0),
		FolderEndsWith:           make([]settings.ConditionalRule, 0),
		FileStartsWith:           make([]settings.ConditionalRule, 0),
		FolderStartsWith:         make([]settings.ConditionalRule, 0),
		NeverWatchPaths:          make(map[string]struct{}),
		IncludeRootItems:         make(map[string]struct{}),
		IgnoreAllHidden:          false,
		IgnoreAllZeroSizeFolders: false,
		IgnoreAllSymlinks:        false,
		IndexingDisabled:         false,
	}

	Initialize(source, true, false) // mock=true, isNewDb=false
	idx := GetIndex("test")
	if idx == nil {
		t.Fatal("Failed to get test index")
	}

	var wg sync.WaitGroup
	searchTerms := utils.GenerateRandomSearchTerms(5)

	// Reduced load: 3 iterations × 10 dirs × 10 files = ~300 items total
	// This is enough to test concurrency without overwhelming the database
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			idx.CreateMockData(10, 10) // Reduced from 100×100 to 10×10
		}()

		for _, term := range searchTerms {
			wg.Add(1)
			go func(searchTerm string) {
				defer wg.Done()
				idx.Search(context.Background(), searchTerm, "/", false, DefaultSearchResults, 0, 0, false)
			}(term)
		}

		// Small delay to reduce contention spikes
		time.Sleep(10 * time.Millisecond)
	}

	// Wait for all goroutines to complete before test ends
	wg.Wait()
}

func TestSearchIndexes(t *testing.T) {
	// Initialize the database if not already done
	if indexDB == nil {
		var err error
		indexDB, _, err = dbsql.NewIndexDB("test_search", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
	}

	index := Index{
		Source: settings.Source{
			Name: "test_search",
			Path: "/mock/path",
		},
		db:   indexDB,
		mock: true,
	}

	// Insert test data into database
	now := time.Now()
	directories := map[string]*iteminfo.FileInfo{
		"/":           {ItemInfo: iteminfo.ItemInfo{Name: "/", Type: "directory"}, Files: []iteminfo.ExtendedItemInfo{{ItemInfo: iteminfo.ItemInfo{Name: "audio-one.wav", Type: "audio"}}}},
		"/test/":      {ItemInfo: iteminfo.ItemInfo{Name: "test", Type: "directory"}, Files: []iteminfo.ExtendedItemInfo{{ItemInfo: iteminfo.ItemInfo{Name: "audio-one.wav", Type: "audio"}}}},
		"/test/path/": {ItemInfo: iteminfo.ItemInfo{Name: "path", Type: "directory"}, Files: []iteminfo.ExtendedItemInfo{{ItemInfo: iteminfo.ItemInfo{Name: "file.txt", Type: "text"}}}},
		"/new/":       {ItemInfo: iteminfo.ItemInfo{Name: "new", Type: "directory"}},
		"/new/test/": {ItemInfo: iteminfo.ItemInfo{Name: "test", Type: "directory"}, Files: []iteminfo.ExtendedItemInfo{
			{ItemInfo: iteminfo.ItemInfo{Name: "audio.wav", Type: "audio"}},
			{ItemInfo: iteminfo.ItemInfo{Name: "video.mp4", Type: "video"}},
			{ItemInfo: iteminfo.ItemInfo{Name: "video.MP4", Type: "video"}},
		}},
		"/first Dir/": {
			ItemInfo: iteminfo.ItemInfo{Name: "first Dir", Type: "directory"},
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "space jam.zip", Size: 100, Type: "archive"}},
			},
		},
		"/new/test/path/": {ItemInfo: iteminfo.ItemInfo{Name: "path", Type: "directory"}, Files: []iteminfo.ExtendedItemInfo{{ItemInfo: iteminfo.ItemInfo{Name: "archive.zip", Type: "archive"}}}},
		"/firstDir/": {
			ItemInfo: iteminfo.ItemInfo{Name: "firstDir", Type: "directory"},
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "archive.zip", Size: 100, Type: "archive"}},
			},
			Folders: []iteminfo.ItemInfo{
				{Name: "thisIsDir", Type: "directory", Size: 2 * 1024 * 1024},
			},
		},
		"/firstDir/thisIsDir/": {
			ItemInfo: iteminfo.ItemInfo{
				Name: "thisIsDir",
				Type: "directory",
				Size: 2 * 1024 * 1024,
			},
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "hi.txt", Type: "text"}},
			},
		},
		"/new+folder/": {ItemInfo: iteminfo.ItemInfo{Name: "new+folder", Type: "directory"}},
		"/new+folder/Pictures/": {
			ItemInfo: iteminfo.ItemInfo{Name: "Pictures", Type: "directory"},
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "consoletest.mp4", Size: 196091904, Type: "video/mp4"}},
				{ItemInfo: iteminfo.ItemInfo{Name: "playwright.gif", Size: 2416640, Type: "image/gif"}},
				{ItemInfo: iteminfo.ItemInfo{Name: "toggle.gif", Size: 65536, Type: "image/gif"}},
			},
		},
		"/media/": {
			ItemInfo: iteminfo.ItemInfo{Name: "media", Type: "directory"},
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "Blade.Runner.mkv", Type: "video"}},
				{ItemInfo: iteminfo.ItemInfo{Name: "new.folder.txt", Type: "text"}},
			},
		},
	}

	// Insert all directories and files into database
	for path, dirInfo := range directories {
		dirInfo.Path = path
		if dirInfo.ModTime.IsZero() {
			dirInfo.ModTime = now
		}
		_ = index.db.InsertItem("test_search", path, dirInfo)

		// Insert folders
		for _, folder := range dirInfo.Folders {
			folderPath := strings.TrimSuffix(path, "/") + "/" + folder.Name + "/"
			folderInfo := &iteminfo.FileInfo{
				Path:     folderPath,
				ItemInfo: folder,
			}
			if folderInfo.ModTime.IsZero() {
				folderInfo.ModTime = now
			}
			// Only insert if not already in the directories map (to avoid duplicates)
			if _, exists := directories[folderPath]; !exists {
				_ = index.db.InsertItem("test_search", folderPath, folderInfo)
			}
		}

		// Insert files
		for _, file := range dirInfo.Files {
			filePath := strings.TrimSuffix(path, "/") + "/" + file.Name
			fileInfo := &iteminfo.FileInfo{
				Path:     filePath,
				ItemInfo: file.ItemInfo,
			}
			if fileInfo.ModTime.IsZero() {
				fileInfo.ModTime = now
			}
			_ = index.db.InsertItem("test_search", filePath, fileInfo)
		}
	}

	tests := []struct {
		search         string
		scope          string
		expectedResult []*SearchResult
	}{
		{
			search: "audio",
			scope:  "/new/",
			expectedResult: []*SearchResult{
				{
					Path: "/new/test/audio.wav",
					Type: "audio",
					Size: 0,
				},
			},
		},
		{
			search: "test",
			scope:  "/",
			expectedResult: []*SearchResult{
				{
					Path: "/test/",
					Type: "directory",
					Size: 0,
				},
				{
					Path: "/new/test/",
					Type: "directory",
					Size: 0,
				},
				{
					Path: "/new+folder/Pictures/consoletest.mp4",
					Type: "video/mp4",
					Size: 196091904,
				},
			},
		},
		{
			search: "archive",
			scope:  "/",
			expectedResult: []*SearchResult{
				{
					Path: "/firstDir/archive.zip",
					Type: "archive",
					Size: 100,
				},
				{
					Path: "/new/test/path/archive.zip",
					Type: "archive",
					Size: 0,
				},
			},
		},
		{
			search: "arch",
			scope:  "/firstDir/",
			expectedResult: []*SearchResult{
				{
					Path: "/firstDir/archive.zip",
					Type: "archive",
					Size: 100,
				},
			},
		},
		{
			search: "space jam",
			scope:  "/first Dir/",
			expectedResult: []*SearchResult{
				{
					Path: "/first Dir/space jam.zip",
					Type: "archive",
					Size: 100,
				},
			},
		},
		{
			search: "isdir",
			scope:  "/",
			expectedResult: []*SearchResult{
				{
					Path: "/firstDir/thisIsDir/",
					Type: "directory",
					Size: 2097152,
				},
			},
		},
		{
			search: "IsDir type:largerThan=1",
			scope:  "/",
			expectedResult: []*SearchResult{
				{
					Path: "/firstDir/thisIsDir/",
					Type: "directory",
					Size: 2097152,
				},
			},
		},
		{
			search: "video",
			scope:  "/",
			expectedResult: []*SearchResult{
				{
					Path: "/new/test/video.MP4",
					Type: "video",
					Size: 0,
				},
				{
					Path: "/new/test/video.mp4",
					Type: "video",
					Size: 0,
				},
			},
		},
		{
			search: "audio",
			scope:  "/",
			expectedResult: []*SearchResult{
				{
					Path: "/audio-one.wav",
					Type: "audio",
					Size: 0,
				},
				{
					Path: "/test/audio-one.wav",
					Type: "audio",
					Size: 0,
				},
				{
					Path: "/new/test/audio.wav",
					Type: "audio",
					Size: 0,
				},
			},
		},
		{
			search: "cons",
			scope:  "/new+folder/Pictures/",
			expectedResult: []*SearchResult{
				{
					Path: "/new+folder/Pictures/consoletest.mp4",
					Type: "video/mp4",
					Size: 196091904,
				},
			},
		},
		{
			search: "toggle",
			scope:  "/new+folder/Pictures/",
			expectedResult: []*SearchResult{
				{
					Path: "/new+folder/Pictures/toggle.gif",
					Type: "image/gif",
					Size: 65536,
				},
			},
		},
		{
			search: "Blade Runner",
			scope:  "/media/",
			expectedResult: []*SearchResult{
				{
					Path: "/media/Blade.Runner.mkv",
					Type: "video",
					Size: 0,
				},
			},
		},
		{
			search: "new folder",
			scope:  "/media/",
			expectedResult: []*SearchResult{
				{
					Path: "/media/new.folder.txt",
					Type: "text",
					Size: 0,
				},
			},
		},
		{
			search: "new folder",
			scope:  "/",
			expectedResult: []*SearchResult{
				{
					Path: "/new+folder/",
					Type: "directory",
					Size: 0,
				},
				{
					Path: "/media/new.folder.txt",
					Type: "text",
					Size: 0,
				},
			},
		},
		{
			search:         `"new folder"`,
			scope:          "/media/",
			expectedResult: []*SearchResult{},
		},
		{
			search: "VIDEO",
			scope:  "/new/test/",
			expectedResult: []*SearchResult{
				{
					Path: "/new/test/video.MP4",
					Type: "video",
					Size: 0,
				},
				{
					Path: "/new/test/video.mp4",
					Type: "video",
					Size: 0,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.search, func(t *testing.T) {
			result := index.Search(context.Background(), tt.search, tt.scope, false, DefaultSearchResults, 0, 0, false)
			// Convert results to comparable format (without Modified field)
			expected := make([]SearchResult, len(tt.expectedResult))
			for i, r := range tt.expectedResult {
				expected[i] = SearchResult{Path: r.Path, Type: r.Type, Size: r.Size}
			}
			actual := make([]SearchResult, len(result))
			for i, r := range result {
				actual[i] = SearchResult{Path: r.Path, Type: r.Type, Size: r.Size}
			}
			assert.ElementsMatch(t, expected, actual)
		})
	}
}

func TestSearchUnicodeNormalization(t *testing.T) {
	const (
		nfc = "\u30c9\u30f3\u30b1\u30c4"       // ドンケツ (NFC)
		nfd = "\u30c8\u3099\u30f3\u30b1\u30c4" // ト + combining voiced sound mark + ンケツ (NFD)
	)
	db, _, err := dbsql.NewIndexDB("test_search_unicode", "OFF", 1000, 32, false)
	if err != nil {
		t.Fatalf("Failed to create test database: %v", err)
	}
	defer db.Close()

	index := Index{
		Source: settings.Source{
			Name: "test_search_unicode",
			Path: "/mock/path",
		},
		db:   db,
		mock: true,
	}
	now := time.Now()
	dirInfo := &iteminfo.FileInfo{
		Path:     "/nfd/",
		ItemInfo: iteminfo.ItemInfo{Name: "nfd", Type: "directory", ModTime: now},
	}
	if err := db.InsertItem("test_search_unicode", "/nfd/", dirInfo); err != nil {
		t.Fatalf("InsertItem dir: %v", err)
	}
	itemInfo := &iteminfo.FileInfo{
		Path:     "/nfd/" + nfd,
		ItemInfo: iteminfo.ItemInfo{Name: nfd, Type: "directory", ModTime: now},
	}
	if err := db.InsertItem("test_search_unicode", "/nfd/"+nfd, itemInfo); err != nil {
		t.Fatalf("InsertItem item: %v", err)
	}

	for _, query := range []string{nfc, nfd} {
		result := index.Search(context.Background(), query, "/", false, DefaultSearchResults, 0, 0, false)
		if len(result) != 1 || result[0].Path != "/nfd/"+nfd {
			t.Fatalf("query %q: expected the NFD path, got %#v", query, result)
		}
	}
	if result := index.Search(context.Background(), "\u30c9\u30f3\u30b1\u30bf", "/", false, DefaultSearchResults, 0, 0, false); len(result) != 0 {
		t.Fatalf("non-matching query should return no results, got %#v", result)
	}
}

func TestSearchUserGlob(t *testing.T) {
	if indexDB == nil {
		var err error
		indexDB, _, err = dbsql.NewIndexDB("test_search_glob", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
	}

	index := Index{
		Source: settings.Source{
			Name: "test_search_glob",
			Path: "/mock/path",
		},
		db:   indexDB,
		mock: true,
	}

	now := time.Now()
	directories := map[string]*iteminfo.FileInfo{
		"/media/": {
			ItemInfo: iteminfo.ItemInfo{Name: "media", Type: "directory"},
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "NEW-folder", Type: "text"}},
			},
		},
	}

	for path, dirInfo := range directories {
		dirInfo.Path = path
		if dirInfo.ModTime.IsZero() {
			dirInfo.ModTime = now
		}
		_ = index.db.InsertItem("test_search_glob", path, dirInfo)
		for _, file := range dirInfo.Files {
			filePath := strings.TrimSuffix(path, "/") + "/" + file.Name
			fileInfo := &iteminfo.FileInfo{
				Path:     filePath,
				ItemInfo: file.ItemInfo,
			}
			if fileInfo.ModTime.IsZero() {
				fileInfo.ModTime = now
			}
			_ = index.db.InsertItem("test_search_glob", filePath, fileInfo)
		}
	}

	result := index.Search(context.Background(), "new*folder", "/media/", false, DefaultSearchResults, 0, 0, true)
	if len(result) != 1 || result[0].Path != "/media/NEW-folder" {
		t.Fatalf("expected new*folder to match NEW-folder, got %#v", result)
	}
}

func TestSearchLargestModeExcludesRoot(t *testing.T) {
	// Initialize the database if not already done
	if indexDB == nil {
		var err error
		indexDB, _, err = dbsql.NewIndexDB("test_search_largest", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
	}

	index := Index{
		Source: settings.Source{
			Name: "test_search_largest",
			Path: "/mock/path",
		},
		db:   indexDB,
		mock: true,
	}

	// Insert test data into database
	now := time.Now()
	directories := map[string]*iteminfo.FileInfo{
		"/": {
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "root-file.txt", Type: "text", Size: 100}},
			},
			ItemInfo: iteminfo.ItemInfo{
				Size: 3209322496, // Large root directory size
			},
		},
		"/subdir/": {
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "sub-file.txt", Type: "text", Size: 200}},
			},
			ItemInfo: iteminfo.ItemInfo{
				Size: 5 * 1024 * 1024, // 5MB subdirectory
			},
		},
		"/another-dir/": {
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "large-file.bin", Type: "binary", Size: 10 * 1024 * 1024}}, // 10MB file
			},
			ItemInfo: iteminfo.ItemInfo{
				Size: 10 * 1024 * 1024,
			},
		},
	}

	// Insert all directories and files into database
	for path, dirInfo := range directories {
		dirInfo.Path = path
		if dirInfo.ModTime.IsZero() {
			dirInfo.ModTime = now
		}
		if dirInfo.Type == "" {
			dirInfo.Type = "directory"
		}
		_ = index.db.InsertItem("test_search_largest", path, dirInfo)

		// Insert files
		for _, file := range dirInfo.Files {
			filePath := strings.TrimSuffix(path, "/") + "/" + file.Name
			fileInfo := &iteminfo.FileInfo{
				Path:     filePath,
				ItemInfo: file.ItemInfo,
			}
			if fileInfo.ModTime.IsZero() {
				fileInfo.ModTime = now
			}
			if fileInfo.Type == "" {
				fileInfo.Type = "file"
			}
			_ = index.db.InsertItem("test_search_largest", filePath, fileInfo)
		}
	}

	// Test that when largest=true and scope="/", the root directory "/" is NOT included
	result := index.Search(context.Background(), "", "/", true, DefaultSearchResults, 0, 0, false)

	// Verify that "/" is NOT in the results
	rootFound := false
	for _, r := range result {
		if r.Path == "/" {
			rootFound = true
			t.Errorf("Root directory '/' should not be included in results when largest=true, but found: %+v", r)
		}
	}

	if rootFound {
		t.Error("Root directory was incorrectly included in results")
	}

	// The test passes if root is excluded
	// (subdirectories and files may or may not be included depending on size filtering logic)
}

func TestSearchLargestModeExcludesScopeDirectory(t *testing.T) {
	// Initialize the database if not already done
	if indexDB == nil {
		var err error
		indexDB, _, err = dbsql.NewIndexDB("test_search_scope", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
	}

	index := Index{
		Source: settings.Source{
			Name: "test_search_scope",
			Path: "/mock/path",
		},
		db:   indexDB,
		mock: true,
	}

	// Insert test data into database
	now := time.Now()
	directories := map[string]*iteminfo.FileInfo{
		"/": {
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "root-file.txt", Type: "text", Size: 50}},
			},
			ItemInfo: iteminfo.ItemInfo{
				Size: 100,
			},
		},
		"/test/": {
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "file1.txt", Type: "text", Size: 100}},
			},
			ItemInfo: iteminfo.ItemInfo{
				Size: 2 * 1024 * 1024, // 2MB directory
			},
		},
		"/test/subdir/": {
			Files: []iteminfo.ExtendedItemInfo{
				{ItemInfo: iteminfo.ItemInfo{Name: "file2.txt", Type: "text", Size: 200}},
			},
			ItemInfo: iteminfo.ItemInfo{
				Size: 3 * 1024 * 1024, // 3MB subdirectory
			},
		},
	}

	// Insert all directories and files into database
	for path, dirInfo := range directories {
		dirInfo.Path = path
		if dirInfo.ModTime.IsZero() {
			dirInfo.ModTime = now
		}
		if dirInfo.Type == "" {
			dirInfo.Type = "directory"
		}
		_ = index.db.InsertItem("test_search_scope", path, dirInfo)

		// Insert files
		for _, file := range dirInfo.Files {
			filePath := strings.TrimSuffix(path, "/") + "/" + file.Name
			fileInfo := &iteminfo.FileInfo{
				Path:     filePath,
				ItemInfo: file.ItemInfo,
			}
			if fileInfo.ModTime.IsZero() {
				fileInfo.ModTime = now
			}
			if fileInfo.Type == "" {
				fileInfo.Type = "file"
			}
			_ = index.db.InsertItem("test_search_scope", filePath, fileInfo)
		}
	}

	// Test that when largest=true and scope="/test/", the scope directory "/test/" is NOT included
	result := index.Search(context.Background(), "", "/test/", true, DefaultSearchResults, 0, 0, false)

	// Verify that "/test/" is NOT in the results
	scopeDirFound := false
	for _, r := range result {
		if r.Path == "/test/" {
			scopeDirFound = true
			t.Errorf("Scope directory '/test/' should not be included in results when largest=true, but found: %+v", r)
		}
	}

	if scopeDirFound {
		t.Error("Scope directory was incorrectly included in results")
	}

	// The main assertion: scope directory should be excluded
	// Note: When search is empty, scope gets cleared, so we search all directories
	// but still exclude the original scope directory "/test/" from results
	// Files and subdirectories may or may not be included depending on size/type filtering
}
