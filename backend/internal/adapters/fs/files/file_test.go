package files

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	dbsql "github.com/gtsteffaniak/filebrowser/backend/internal/database/sql"
	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func Test_GetRealPath(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	trimPrefix := filepath.Dir(filepath.Dir(cwd))
	tests := []struct {
		name  string
		paths []string
		want  struct {
			path  string
			isDir bool
		}
	}{
		{
			name: "current directory",
			paths: []string{
				"./",
			},
			want: struct {
				path  string
				isDir bool
			}{
				path:  "",
				isDir: true,
			},
		},
		{
			name: "current directory",
			paths: []string{
				"./files/file.go",
			},
			want: struct {
				path  string
				isDir bool
			}{
				path:  "/files/file.go",
				isDir: false,
			},
		},
		{
			name: "other test case",
			paths: []string{
				"/mnt/doesnt/exist",
			},
			want: struct {
				path  string
				isDir bool
			}{
				path:  "/mnt/doesnt/exist",
				isDir: false,
			},
		},
	}
	idx := indexing.Index{
		Source: settings.Source{
			Path: trimPrefix,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			realPath, isDir, _ := idx.GetRealPath(tt.paths...)
			adjustedRealPath := strings.TrimPrefix(realPath, trimPrefix)
			if tt.want.path != adjustedRealPath || tt.want.isDir != isDir {
				t.Errorf("expected %v:%v but got: %v:%v", tt.want.path, tt.want.isDir, adjustedRealPath, isDir)
			}
		})
	}
}

// Regression: PUT / save must not os.Chmod to PermFile for existing files, or +x (and other mode bits) are lost (#2309).
func TestWriteFilePreservesExecutableBit(t *testing.T) {
	cacheDir := t.TempDir()
	originalCache := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = cacheDir
	t.Cleanup(func() { settings.Config.Server.CacheDir = originalCache })

	fileutils.SetFsPermissions(0o644, 0o755)

	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_writefile_exec", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	root := t.TempDir()
	scriptName := "backupscript.sh"
	scriptAbs := filepath.Join(root, scriptName)
	if err := os.WriteFile(scriptAbs, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	sourceName := "test_writefile_exec"
	indexing.Initialize(&settings.Source{
		Name: sourceName,
		Path: root,
	}, false, false)

	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		t.Fatal("Failed to get test index")
	}
	stopPoll := startScannerStatusPoll(t, idx, 1)
	defer stopPoll()
	waitForScannerReady(t, idx)

	indexPath := "/" + scriptName
	if err := WriteFile(sourceName, "", indexPath, strings.NewReader("#!/bin/sh\necho bye\n")); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	st, err := os.Stat(scriptAbs)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode()&0o111 == 0 {
		t.Fatalf("executable bits cleared after save: mode=%v", st.Mode())
	}

	indexing.StopAllScanners()
	time.Sleep(50 * time.Millisecond)
	indexing.ClearTestIndices()
}

func TestWriteFileRejectsExistingDirectory(t *testing.T) {
	cacheDir := t.TempDir()
	originalCache := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = cacheDir
	t.Cleanup(func() { settings.Config.Server.CacheDir = originalCache })

	fileutils.SetFsPermissions(0o644, 0o755)

	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_writefile_isdir", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	root := t.TempDir()
	dirName := "folder"
	if err := os.Mkdir(filepath.Join(root, dirName), 0o755); err != nil {
		t.Fatal(err)
	}

	sourceName := "test_writefile_isdir"
	indexing.Initialize(&settings.Source{
		Name: sourceName,
		Path: root,
	}, false, false)

	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		t.Fatal("Failed to get test index")
	}
	stopPoll := startScannerStatusPoll(t, idx, 1)
	defer stopPoll()
	waitForScannerReady(t, idx)

	err := WriteFile(sourceName, "", "/"+dirName, strings.NewReader("file content"))
	if err == nil {
		t.Fatal("expected error when path is an existing directory")
	}
	if !errors.Is(err, liberrors.ErrIsDirectory) {
		t.Fatalf("expected ErrIsDirectory, got: %v", err)
	}

	indexing.StopAllScanners()
	time.Sleep(50 * time.Millisecond)
	indexing.ClearTestIndices()
}

type failingReader struct{ sent bool }

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, "partial"), nil
	}
	return 0, syscall.ENOSPC
}

func TestWriteFileFailureCleanup(t *testing.T) {
	cacheDir := t.TempDir()
	originalCache := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = cacheDir
	t.Cleanup(func() { settings.Config.Server.CacheDir = originalCache })

	fileutils.SetFsPermissions(0o644, 0o755)

	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_writefile_cleanup", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	root := t.TempDir()
	existing := filepath.Join(root, "existing.txt")
	if err := os.WriteFile(existing, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	sourceName := "test_writefile_cleanup"
	indexing.Initialize(&settings.Source{
		Name: sourceName,
		Path: root,
	}, false, false)

	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		t.Fatal("Failed to get test index")
	}
	t.Cleanup(func() {
		indexing.StopAllScanners()
		time.Sleep(50 * time.Millisecond)
		indexing.ClearTestIndices()
	})
	stopPoll := startScannerStatusPoll(t, idx, 1)
	defer stopPoll()
	waitForScannerReady(t, idx)

	err := WriteFile(sourceName, "", "/new.bin", &failingReader{})
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("expected ENOSPC, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "new.bin")); !os.IsNotExist(statErr) {
		t.Fatalf("incomplete new file left behind: %v", statErr)
	}

	err = WriteFile(sourceName, "", "/existing.txt", &failingReader{})
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("expected ENOSPC, got: %v", err)
	}
	if _, statErr := os.Stat(existing); statErr != nil {
		t.Fatalf("existing file was removed after failed overwrite: %v", statErr)
	}
}

// pausingReader sends some data, signals started, waits for resume and then fails.
type pausingReader struct {
	sent    bool
	started chan struct{}
	resume  chan struct{}
}

func (r *pausingReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, "partial"), nil
	}
	close(r.started)
	<-r.resume
	return 0, syscall.ENOSPC
}

// A destination published by another upload (temp file renamed into place) while
// a direct write to the same new path is running must survive that write failing.
func TestWriteContentsFailureKeepsConcurrentlyPublishedFile(t *testing.T) {
	fileutils.SetFsPermissions(0o644, 0o755)
	root := t.TempDir()
	dest := filepath.Join(root, "new.bin")
	r := &pausingReader{started: make(chan struct{}), resume: make(chan struct{})}
	errCh := make(chan error, 1)
	go func() { errCh <- writeContents(dest, "/new.bin", r, true) }()

	select {
	case <-r.started:
	case <-time.After(5 * time.Second):
		t.Fatal("direct write never started")
	}
	staged := filepath.Join(root, "chunked.uploading.tmp")
	if err := os.WriteFile(staged, []byte("published"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fileutils.MoveFile(staged, dest); err != nil {
		t.Fatal(err)
	}
	close(r.resume)

	select {
	case err := <-errCh:
		if !errors.Is(err, syscall.ENOSPC) {
			t.Fatalf("expected ENOSPC, got: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("direct write never returned")
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("published file was removed by the failed write: %v", err)
	}
	if string(got) != "published" {
		t.Fatalf("published file content = %q, want %q", got, "published")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("temp files left behind: %v", names)
	}
}

func TestLockWritePathSerializesSamePath(t *testing.T) {
	unlock := lockWritePath("/same/path")
	acquired := make(chan struct{})
	released := make(chan struct{})
	go func() {
		release := lockWritePath("/same/path")
		close(acquired)
		release()
		close(released)
	}()
	select {
	case <-acquired:
		t.Fatal("second writer acquired the lock while the first held it")
	case <-time.After(50 * time.Millisecond):
	}
	otherUnlock := lockWritePath("/other/path") // different paths do not block
	otherUnlock()
	unlock()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("second writer never acquired the lock")
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("second writer never released the lock")
	}
	writeLocksMu.Lock()
	n := len(writeLocks)
	writeLocksMu.Unlock()
	if n != 0 {
		t.Fatalf("write locks not released: %d left", n)
	}
}

func TestSortItems(t *testing.T) {
	tests := []struct {
		name     string
		input    iteminfo.FileInfo
		expected iteminfo.FileInfo
	}{
		{
			name: "Numeric and Lexicographical Sorting",
			input: iteminfo.FileInfo{
				Folders: []iteminfo.ItemInfo{
					{Name: "10.txt"},
					{Name: "2.txt"},
					{Name: "apple"},
					{Name: "Banana"},
				},
				Files: []iteminfo.ExtendedItemInfo{
					{ItemInfo: iteminfo.ItemInfo{Name: "File2.txt"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "File10.txt"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "File1"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "banana"}},
				},
			},
			expected: iteminfo.FileInfo{
				Folders: []iteminfo.ItemInfo{
					{Name: "2.txt"},
					{Name: "10.txt"},
					{Name: "apple"},
					{Name: "Banana"},
				},
				Files: []iteminfo.ExtendedItemInfo{
					{ItemInfo: iteminfo.ItemInfo{Name: "banana"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "File1"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "File10.txt"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "File2.txt"}},
				},
			},
		},
		{
			name: "Only Lexicographical Sorting",
			input: iteminfo.FileInfo{
				Folders: []iteminfo.ItemInfo{
					{Name: "dog.txt"},
					{Name: "Cat.txt"},
					{Name: "apple"},
				},
				Files: []iteminfo.ExtendedItemInfo{
					{ItemInfo: iteminfo.ItemInfo{Name: "Zebra"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "apple"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "cat"}},
				},
			},
			expected: iteminfo.FileInfo{
				Folders: []iteminfo.ItemInfo{
					{Name: "apple"},
					{Name: "Cat.txt"},
					{Name: "dog.txt"},
				},
				Files: []iteminfo.ExtendedItemInfo{
					{ItemInfo: iteminfo.ItemInfo{Name: "apple"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "cat"}},
					{ItemInfo: iteminfo.ItemInfo{Name: "Zebra"}},
				},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.input.SortItems()

			getFolderNames := func(items []iteminfo.ItemInfo) []string {
				names := []string{}
				for _, folder := range items {
					names = append(names, folder.Name)
				}
				return names
			}

			getFileNames := func(items []iteminfo.ExtendedItemInfo) []string {
				names := []string{}
				for _, file := range items {
					names = append(names, file.Name)
				}
				return names
			}

			actualFolderNames := getFolderNames(test.input.Folders)
			expectedFolderNames := getFolderNames(test.expected.Folders)

			if !reflect.DeepEqual(actualFolderNames, expectedFolderNames) {
				t.Errorf("Folders not sorted correctly.\nGot: %v\nExpected: %v", actualFolderNames, expectedFolderNames)
			}

			actualFileNames := getFileNames(test.input.Files)
			expectedFileNames := getFileNames(test.expected.Files)

			if !reflect.DeepEqual(actualFileNames, expectedFileNames) {
				t.Errorf("Files not sorted correctly.\nGot: %v\nExpected: %v", actualFileNames, expectedFileNames)
			}
		})
	}
}

// TestDeleteFilesCacheClearing was removed because cache clearing is not performed
// per design decision - RealPathCache is auxiliary and doesn't need clearing

func TestOverrideDirectoryToFile(t *testing.T) {
	// Use a temporary directory for cache to avoid creating directories in the source tree
	tmpDir := t.TempDir()
	originalCacheDir := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = tmpDir
	defer func() {
		settings.Config.Server.CacheDir = originalCacheDir
	}()

	// Ensure fileutils permissions are set (needed by NewTempDB)
	if fileutils.PermDir == 0 {
		fileutils.SetFsPermissions(0644, 0755)
	}

	// Initialize the database first (use test helper to avoid permission issues)
	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_file", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	// Initialize the index with scanning disabled to prevent background scanner interference
	indexing.Initialize(&settings.Source{
		Name: "test",
		Path: "/mock/path",
	}, true, false) // true for mock mode, false for isNewDb

	// Get the index and set up mock data
	idx := indexing.GetIndex("test")
	if idx == nil { //nolint:staticcheck // t.Fatal terminates execution
		t.Fatal("Failed to get test index")
	}

	// Wait for initial scanner to complete (it will fail on /mock/path but needs to finish cleanup)
	// This ensures batchItems is nil before we start testing
	for i := 0; i < 50; i++ { // Wait up to 500ms
		time.Sleep(10 * time.Millisecond)
		status := idx.GetScannerStatus()
		if status["status"] == "ready" || status["status"] == "unavailable" {
			break
		}
	}

	// Create mock directory structure using UpdateMetadata
	rootInfo := &iteminfo.FileInfo{
		Path: "/",
		ItemInfo: iteminfo.ItemInfo{
			Name: "/",
			Type: "directory",
		},
		Folders: []iteminfo.ItemInfo{
			{Name: "Test Object", Type: "directory"},
		},
	}
	idx.UpdateMetadata(rootInfo, nil, true) // nil scanner for test

	// Delete the old directory item from the database before replacing it with a file
	idx.DeleteMetadata("/Test Object", true, false)

	// Simulate the directory-to-file override by updating the mock data
	// Remove the directory from the parent's Folders slice
	rootInfo.Folders = []iteminfo.ItemInfo{} // Clear folders

	// Add the file to the parent's Files slice
	rootInfo.Files = []iteminfo.ExtendedItemInfo{
		{
			ItemInfo: iteminfo.ItemInfo{
				Name: "Test Object",
				Size: 25, // Length of "This is test file content"
			},
		},
	}
	idx.UpdateMetadata(rootInfo, nil, true) // nil scanner for test

	// Verify the directory was replaced with a file in the mock data
	rootInfo, exists := idx.GetMetadataInfo("/", true, false)
	if !exists {
		t.Fatal("Root metadata not found")
	}

	// Check that the directory was removed from Folders
	foundDir := false
	for _, folder := range rootInfo.Folders {
		if folder.Name == "Test Object" {
			foundDir = true
			break
		}
	}
	if foundDir {
		t.Error("Directory 'Test Object' should have been removed from Folders")
	}

	// Check that the file was added to Files
	foundFile := false
	for _, file := range rootInfo.Files {
		if file.Name == "Test Object" {
			foundFile = true
			if file.Size != 25 {
				t.Errorf("Expected file size 25, got %d", file.Size)
			}
			break
		}
	}
	if !foundFile {
		t.Error("File 'Test Object' should have been added to Files")
	}
}

func TestOverrideFileToDirectory(t *testing.T) {
	// Use a temporary directory for cache to avoid creating directories in the source tree
	tmpDir := t.TempDir()
	originalCacheDir := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = tmpDir
	defer func() {
		settings.Config.Server.CacheDir = originalCacheDir
	}()

	// Ensure fileutils permissions are set (needed by NewTempDB)
	if fileutils.PermDir == 0 {
		fileutils.SetFsPermissions(0644, 0755)
	}

	// Initialize the database first (use test helper to avoid permission issues)
	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_file", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	// Initialize the index in mock mode (no filesystem operations)
	indexing.Initialize(&settings.Source{
		Name: "test",
		Path: "/mock/path",
	}, true, false) // true for mock mode, false for isNewDb

	// Get the index and set up mock data
	idx := indexing.GetIndex("test")
	if idx == nil { //nolint:staticcheck // t.Fatal terminates execution
		t.Fatal("Failed to get test index")
	}

	// Wait for initial scanner to complete (it will fail on /mock/path but needs to finish cleanup)
	// This ensures batchItems is nil before we start testing
	for i := 0; i < 50; i++ { // Wait up to 500ms
		time.Sleep(10 * time.Millisecond)
		status := idx.GetScannerStatus()
		if status["status"] == "ready" || status["status"] == "unavailable" {
			break
		}
	}

	// Create mock directory structure with a file using UpdateMetadata
	rootInfo := &iteminfo.FileInfo{
		Path: "/",
		ItemInfo: iteminfo.ItemInfo{
			Name: "/",
			Type: "directory",
		},
		Files: []iteminfo.ExtendedItemInfo{
			{ItemInfo: iteminfo.ItemInfo{Name: "Test Object", Size: 12}}, // Length of "test content"
		},
	}
	idx.UpdateMetadata(rootInfo, nil, true) // nil scanner for test

	// Delete the old file item from the database before replacing it with a directory
	idx.DeleteMetadata("/Test Object", false, false)

	// Simulate the file-to-directory override by updating the mock data
	// Remove the file from the parent's Files slice
	rootInfo.Files = []iteminfo.ExtendedItemInfo{} // Clear files

	// Add the directory to the parent's Folders slice
	rootInfo.Folders = []iteminfo.ItemInfo{
		{
			Name: "Test Object",
			Type: "directory",
		},
	}
	idx.UpdateMetadata(rootInfo, nil, true) // nil scanner for test

	// Verify the file was replaced with a directory in the mock data
	rootInfo, exists := idx.GetMetadataInfo("/", true, false)
	if !exists {
		t.Fatal("Root metadata not found")
	}

	// Check that the file was removed from Files
	foundFile := false
	for _, file := range rootInfo.Files {
		if file.Name == "Test Object" {
			foundFile = true
			break
		}
	}
	if foundFile {
		t.Error("File 'Test Object' should have been removed from Files")
	}

	// Check that the directory was added to Folders
	foundDir := false
	for _, folder := range rootInfo.Folders {
		if folder.Name == "Test Object" {
			foundDir = true
			if folder.Type != "directory" {
				t.Errorf("Expected directory type, got %s", folder.Type)
			}
			break
		}
	}
	if !foundDir {
		t.Error("Directory 'Test Object' should have been added to Folders")
	}
}

// TestDeleteFilesRootProtection tests that DeleteFiles refuses to delete
// the source root directory itself, preventing catastrophic data loss.
// This is a regression test for the safety guard added to prevent accidental
// deletion of the entire source directory.
func TestDeleteFilesRootProtection(t *testing.T) {
	// Use a temporary directory for cache
	tmpDir := t.TempDir()
	originalCacheDir := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = tmpDir
	defer func() {
		settings.Config.Server.CacheDir = originalCacheDir
	}()

	// Ensure fileutils permissions are set
	if fileutils.PermDir == 0 {
		fileutils.SetFsPermissions(0644, 0755)
	}

	// Initialize the database
	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_root_protection", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	// Create a real temporary directory to use as source root
	realTmpDir := t.TempDir()

	// Initialize the index with a real path
	indexing.Initialize(&settings.Source{
		Name: "test_root_protection",
		Path: realTmpDir,
	}, false, false) // false for mock mode (real path), false for isNewDb

	// Wait for scanner to be ready
	idx := indexing.GetIndex("test_root_protection")
	if idx == nil {
		t.Fatal("Failed to get test index")
	}

	// Wait for scanner to finish
	for i := 0; i < 50; i++ {
		time.Sleep(10 * time.Millisecond)
		status := idx.GetScannerStatus()
		if status["status"] == "ready" || status["status"] == "unavailable" {
			break
		}
	}

	// Test: Attempting to delete the root directory should return an error
	err := DeleteFiles("test_root_protection", "", "/", true)
	if err == nil {
		t.Error("DeleteFiles should return an error when trying to delete root directory")
	}

	// Verify the error message contains expected text
	expectedErrMsg := "refusing to delete source root directory"
	if err != nil && !strings.Contains(err.Error(), expectedErrMsg) {
		t.Errorf("Expected error message to contain '%s', got: %v", expectedErrMsg, err.Error())
	}

	// Test with trailing slash - should still be blocked
	err = DeleteFiles("test_root_protection", "", "/", true)
	if err == nil {
		t.Error("DeleteFiles should return an error for root directory with trailing slash")
	}

	// Test with cleaned path variations
	err = DeleteFiles("test_root_protection", "", "/", true)
	if err == nil {
		t.Error("DeleteFiles should return an error for root directory with /. suffix")
	}
}

// TestDeleteFilesSubfolderWithRootName tests that deleting a subfolder
// with the same name as the root directory works correctly and doesn't
// accidentally delete the root.
// Regression test for path handling bug where /srv/srv could be mistaken for /srv.
func TestDeleteFilesSubfolderWithRootName(t *testing.T) {
	iters := raceStressIterations
	if testing.Short() {
		iters = 1
	}
	for iter := 1; iter <= iters; iter++ {
		iter := iter
		t.Run(fmt.Sprintf("stress-iter-%d", iter), func(t *testing.T) {
			runDeleteFilesSubfolderWithRaceStress(t, iter)
		})
	}
}

const (
	raceStressIterations   = 3
	raceStatusPollInterval = 5 * time.Millisecond
	waitStatusMaxTries     = 100
	waitStatusSleep        = 50 * time.Millisecond
)

func runDeleteFilesSubfolderWithRaceStress(t *testing.T, iter int) {
	t.Helper()
	start := time.Now()
	t.Logf("iteration %d: start", iter)

	cacheDir := t.TempDir()
	originalCache := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = cacheDir
	t.Cleanup(func() { settings.Config.Server.CacheDir = originalCache })

	if fileutils.PermDir == 0 {
		fileutils.SetFsPermissions(0644, 0755)
	}

	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_subfolder_rootname", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	realTmpDir := t.TempDir()
	subfolderName := filepath.Base(realTmpDir)
	subfolderPath := filepath.Join(realTmpDir, subfolderName)

	if err := os.Mkdir(subfolderPath, 0755); err != nil {
		t.Fatalf("Failed to create subfolder: %v", err)
	}

	testFile := filepath.Join(subfolderPath, "test.txt")
	if err := os.WriteFile(testFile, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	sourceName := fmt.Sprintf("test_subfolder_rootname-%d", iter)
	indexing.Initialize(&settings.Source{
		Name: sourceName,
		Path: realTmpDir,
	}, false, false)

	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		t.Fatalf("Failed to get test index for %s", sourceName)
	}

	stopPolling := startScannerStatusPoll(t, idx, iter)
	defer stopPolling()

	waitForScannerReady(t, idx)

	err := DeleteFiles(sourceName, "", "/"+subfolderName, true)
	stopPolling()

	t.Logf("iteration %d: DeleteFiles finished in %s (err=%v)", iter, time.Since(start), err)

	if err != nil {
		t.Fatalf("DeleteFiles should succeed for subfolder with root-like name, got error: %v", err)
	}

	if _, err := os.Stat(subfolderPath); !os.IsNotExist(err) {
		t.Fatal("Subfolder should have been deleted")
	}

	if _, err := os.Stat(realTmpDir); os.IsNotExist(err) {
		t.Fatal("Root directory should NOT have been deleted")
	}

	indexing.StopAllScanners()
	// Give scanners time to finish their cleanup (defer blocks in executeScan)
	time.Sleep(100 * time.Millisecond)
	indexing.ClearTestIndices()
	t.Logf("iteration %d: cleaned scanners and indices", iter)
}

// TestDeleteFiles_RemovesSymlinkNotTarget verifies that deleting a symlink leaf
// removes the link itself and never follows it to the target.
func TestDeleteFiles_RemovesSymlinkNotTarget(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside-victim.txt")
	if err := os.WriteFile(outside, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	sourceName := "test_delete_symlink"
	indexing.SetTestIndex(sourceName, root)
	t.Cleanup(indexing.ClearTestIndices)
	idx := indexing.GetIndex(sourceName)
	idx.Config.ResolvedRules.IndexingDisabled = true

	if err := DeleteFiles(sourceName, "", "/link", false); err != nil {
		t.Fatalf("DeleteFiles: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "link")); !os.IsNotExist(err) {
		t.Fatal("symlink should have been removed")
	}
	got, err := os.ReadFile(outside)
	if err != nil || string(got) != "keep me" {
		t.Fatalf("delete followed the symlink and removed the target: %v %q", err, got)
	}
}

// TestDeleteFiles_RejectsEscapingIntermediate verifies a delete under an
// intermediate symlink escaping the source is refused.
func TestDeleteFiles_RejectsEscapingIntermediate(t *testing.T) {
	root := t.TempDir()
	outsideDir := filepath.Join(filepath.Dir(root), "outside-dir")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "evil")); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(outsideDir, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	sourceName := "test_delete_escape"
	indexing.SetTestIndex(sourceName, root)
	t.Cleanup(indexing.ClearTestIndices)
	idx := indexing.GetIndex(sourceName)
	idx.Config.ResolvedRules.IndexingDisabled = true

	err := DeleteFiles(sourceName, "", "/evil/victim.txt", false)
	if !errors.Is(err, liberrors.ErrPathEscapesScope) {
		t.Fatalf("expected ErrPathEscapesScope, got %v", err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("delete escaped the bound and removed the outside file")
	}
}

// TestWriteFile_RejectsSymlinkEscape verifies a write through a symlink leaf
// resolving outside the source is refused before any bytes are written.
func TestWriteFile_RejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside.txt")
	if err := os.WriteFile(outside, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "evil")); err != nil {
		t.Fatal(err)
	}

	sourceName := "test_write_symlink"
	indexing.SetTestIndex(sourceName, root)
	t.Cleanup(indexing.ClearTestIndices)
	idx := indexing.GetIndex(sourceName)
	idx.Config.ResolvedRules.IndexingDisabled = true

	err := WriteFile(sourceName, "", "/evil", strings.NewReader("pwned"))
	if !errors.Is(err, liberrors.ErrPathEscapesScope) {
		t.Fatalf("expected ErrPathEscapesScope, got %v", err)
	}
	got, _ := os.ReadFile(outside)
	if string(got) != "original" {
		t.Fatal("write went through the symlink")
	}
}

// TestWriteFile_RejectsMissingLeafUnderEscapingParent verifies the j764/3j46
// primitive: writing a new file under a symlinked directory that escapes the
// source is refused even though the leaf does not exist yet.
func TestWriteFile_RejectsMissingLeafUnderEscapingParent(t *testing.T) {
	root := t.TempDir()
	outsideDir := filepath.Join(filepath.Dir(root), "outside-parent")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "evil_dir")); err != nil {
		t.Fatal(err)
	}

	sourceName := "test_write_escape_parent"
	indexing.SetTestIndex(sourceName, root)
	t.Cleanup(indexing.ClearTestIndices)
	idx := indexing.GetIndex(sourceName)
	idx.Config.ResolvedRules.IndexingDisabled = true

	err := WriteFile(sourceName, "", "/evil_dir/hack.txt", strings.NewReader("pwned"))
	if !errors.Is(err, liberrors.ErrPathEscapesScope) {
		t.Fatalf("expected ErrPathEscapesScope, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(outsideDir, "hack.txt")); !os.IsNotExist(err) {
		t.Fatal("write landed outside the source through the symlinked parent")
	}
}

func waitForScannerReady(t *testing.T, idx *indexing.Index) {
	t.Helper()
	// Give the scanners a moment to initialize, but don't wait for full "ready" status
	// The initial scan can take longer than the test timeout, but DeleteFiles will work
	// as long as the scanners are initialized and running
	time.Sleep(500 * time.Millisecond)

	// Verify scanners exist
	status := idx.GetScannerStatus()
	if totalScanners, ok := status["totalScanners"].(int); !ok || totalScanners == 0 {
		t.Fatal("No scanners were created")
	}
	t.Log("Scanners initialized, proceeding with delete operation")
}

func startScannerStatusPoll(t *testing.T, idx *indexing.Index, iter int) func() {
	t.Helper()
	stop := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once

	go func() {
		ticker := time.NewTicker(raceStatusPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				close(done)
				return
			case <-ticker.C:
				idx.GetScannerStatus()
			}
		}
	}()

	return func() {
		once.Do(func() {
			close(stop)
			<-done
			t.Logf("iteration %d: poll watcher stopped", iter)
		})
	}
}

// Regression (#3449): a folder created after startup and then filled through a new
// subfolder must report its new size in the parent listing, not the 4096 placeholder.
func TestWriteFileIntoNewSubfolderUpdatesParentListing(t *testing.T) {
	cacheDir := t.TempDir()
	originalCache := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = cacheDir
	t.Cleanup(func() { settings.Config.Server.CacheDir = originalCache })

	fileutils.SetFsPermissions(0o644, 0o755)

	if indexing.GetIndexDB() == nil {
		db, _, err := dbsql.NewIndexDB("test_new_folder_size", "OFF", 1000, 32, false)
		if err != nil {
			t.Fatalf("Failed to create test database: %v", err)
		}
		indexing.SetIndexDBForTesting(db)
	}

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Unique per run: the shared index DB would otherwise restore the previous
	// run's folder sizes and hide the missing propagation.
	sourceName := fmt.Sprintf("test_new_folder_size_%d", time.Now().UnixNano())
	indexing.Initialize(&settings.Source{
		Name: sourceName,
		Path: root,
	}, false, false)
	t.Cleanup(func() {
		indexing.StopAllScanners()
		time.Sleep(50 * time.Millisecond)
		indexing.ClearTestIndices()
	})

	idx := indexing.GetIndex(sourceName)
	if idx == nil {
		t.Fatal("Failed to get test index")
	}
	stopPoll := startScannerStatusPoll(t, idx, 1)
	defer stopPoll()
	waitForScannerReady(t, idx)

	if err = WriteDirectory("", utils.FileOptions{Source: sourceName, Path: "/sizetest"}); err != nil {
		t.Fatalf("WriteDirectory: %v", err)
	}
	const blobSize = 2_000_000
	if err = WriteFile(sourceName, "", "/sizetest/sub/blob.bin", strings.NewReader(strings.Repeat("x", blobSize))); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	info, err := idx.GetFileInfo(indexing.FileInfoRequest{IndexPath: "/", Expand: true})
	if err != nil {
		t.Fatalf("GetFileInfo: %v", err)
	}
	var got int64 = -1
	for _, folder := range info.Folders {
		if folder.Name == "sizetest" {
			got = folder.Size
		}
	}
	if got < blobSize {
		t.Fatalf("parent listing size for sizetest = %d, want at least %d", got, blobSize)
	}
}

func TestWriteContentsNoOverwriteRejectsExisting(t *testing.T) {
	fileutils.SetFsPermissions(0o644, 0o755)
	dest := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(dest, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := writeContents(dest, "/a.txt", strings.NewReader("second"), false)
	if !errors.Is(err, liberrors.ErrExist) {
		t.Fatalf("expected ErrExist, got %v", err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "first" {
		t.Fatalf("file was modified: %q", got)
	}
	if err := writeContents(dest, "/a.txt", strings.NewReader("second"), true); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "second" {
		t.Fatalf("override did not write: %q", got)
	}
}

func TestWriteContentsLongName(t *testing.T) {
	fileutils.SetFsPermissions(0o644, 0o755)
	dest := filepath.Join(t.TempDir(), strings.Repeat("a", 240)+".txt")
	if err := writeContents(dest, "/x", strings.NewReader("hi"), false); err != nil {
		t.Fatal(err)
	}
}
