package web

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInspectDirectoryMerge(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	for name, body := range map[string]string{
		"src/nested/conflict.txt": "new version",
		"src/new/deep/file.txt":   "new file",
		"dst/nested/conflict.txt": "old",
		"dst/nested/keep.txt":     "destination only",
	} {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	indexed := func(indexPath string) int64 {
		if indexPath != "/dst/nested/conflict.txt" {
			t.Errorf("unexpected overwrite credit lookup for %q", indexPath)
		}
		return 9 // stale indexed size cannot grant more credit than the live file
	}
	t.Run("only replaced bytes", func(t *testing.T) {
		checked := map[string]bool{}
		got, err := inspectDirectoryMerge(t.Context(), src, dst, "/dst/", func(indexPath, _ string, isDir bool) bool {
			checked[indexPath] = isDir
			return true
		}, indexed)
		if err != nil || got != 3 {
			t.Fatalf("overwrite credit = %d, err = %v; want 3, nil", got, err)
		}
		want := map[string]bool{"/dst/nested": true, "/dst/nested/conflict.txt": false, "/dst/new": true, "/dst/new/deep": true, "/dst/new/deep/file.txt": false}
		if !reflect.DeepEqual(checked, want) {
			t.Errorf("checked paths = %v, want %v", checked, want)
		}
	})

	t.Run("write guard fails closed", func(t *testing.T) {
		got, err := inspectDirectoryMerge(t.Context(), src, dst, "/dst/", func(_ string, _ string, _ bool) bool {
			return false
		}, indexed)
		if err != errMergeDestinationDenied || got != 0 {
			t.Fatalf("overwrite credit = %d, err = %v; want 0 and access denied", got, err)
		}
	})
}
