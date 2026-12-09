package web

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"syscall"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestErrToStatusUnsupportedPreviewFormat(t *testing.T) {
	status := ErrToStatus(preview.ErrUnsupportedFormat)
	if status != http.StatusUnsupportedMediaType {
		t.Fatalf("ErrToStatus() = %d, want %d", status, http.StatusUnsupportedMediaType)
	}
}

func TestErrToStatusWrapsUnsupportedPreviewFormat(t *testing.T) {
	err := errors.Join(errors.New("preview failed"), preview.ErrUnsupportedFormat)
	status := ErrToStatus(err)
	if status != http.StatusUnsupportedMediaType {
		t.Fatalf("ErrToStatus() = %d, want %d", status, http.StatusUnsupportedMediaType)
	}
}

func TestErrToStatusNoSpaceLeft(t *testing.T) {
	err := &os.PathError{Op: "write", Path: "/tmp/x", Err: syscall.ENOSPC}
	if status := ErrToStatus(err); status != http.StatusInsufficientStorage {
		t.Fatalf("ErrToStatus() = %d, want %d", status, http.StatusInsufficientStorage)
	}
}

// withOfficeSettings sets the office URL and AlwaysUseOnlyOffice for one test and restores them after.
func withOfficeSettings(t *testing.T, officeURL string, alwaysOnlyOffice bool) {
	t.Helper()
	oldURL := settings.Config.Integrations.OnlyOffice.Url
	oldAlways := settings.Config.Integrations.Media.AlwaysUseOnlyOffice
	settings.Config.Integrations.OnlyOffice.Url = officeURL
	settings.Config.Integrations.Media.AlwaysUseOnlyOffice = alwaysOnlyOffice
	t.Cleanup(func() {
		settings.Config.Integrations.OnlyOffice.Url = oldURL
		settings.Config.Integrations.Media.AlwaysUseOnlyOffice = oldAlways
	})
}

func TestIsViewerOriginalPreview(t *testing.T) {
	withOfficeSettings(t, "", false)
	tests := []struct {
		name     string
		size     string
		file     string
		fileType string
		want     bool
	}{
		{"Fuji RAW viewer", "original", "DSCF0308.RAF", "image/x-fuji-raf", true},
		{"Canon RAW viewer", "original", "IMG_0001.CR3", "image/x-canon-cr3", true},
		{"Adobe DNG viewer", "original", "a.dng", "image/x-adobe-dng", true},
		{"HEIC viewer", "original", "a.heic", "image/heic", true},
		{"HEIF viewer", "original", "a.heif", "image/heif", true},
		{"rendered document viewer", "original", "a.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", true},
		{"azw3 rendered document viewer", "original", "book.azw3", "application/vnd.amazon.ebook", true},
		{"chm rendered document viewer", "original", "help.chm", "application/vnd.ms-htmlhelp", true},
		{"hwp without office converter", "original", "form.hwp", "application/x-hwp", false},
		{"xps has no document renderer", "original", "a.xps", "application/oxps", false},
		{"cbz has no document renderer", "original", "a.cbz", "application/vnd.comicbook+zip", false},
		{"RAW thumbnail stays disabled", "small", "DSCF0308.RAF", "image/x-fuji-raf", false},
		{"RAW large stays disabled", "large", "DSCF0308.RAF", "image/x-fuji-raf", false},
		{"no size stays disabled", "", "DSCF0308.RAF", "image/x-fuji-raf", false},
		{"video poster stays disabled", "original", "a.mov", "video/quicktime", false},
		{"audio cover stays disabled", "original", "a.mp3", "audio/mpeg", false},
		{"JPEG is opened directly, not through previews", "original", "a.jpg", "image/jpeg", false},
		{"PDF is opened directly, not through previews", "original", "a.pdf", "application/pdf", false},
		{"text stays disabled", "original", "a.txt", "text/plain", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isViewerOriginalPreview(tt.size, tt.file, tt.fileType); got != tt.want {
				t.Fatalf("isViewerOriginalPreview(%q, %q, %q) = %v, want %v", tt.size, tt.file, tt.fileType, got, tt.want)
			}
		})
	}
}

func TestBuildViewerDocExtensions(t *testing.T) {
	tests := []struct {
		name             string
		officeConfigured bool
		alwaysOnlyOffice bool
		want             []string
	}{
		{"default", false, false, []string{"azw3", "chm", "docx", "fb2", "mobi", "svg", "xlsx", "pptx"}},
		{"office configured adds hwp and hwpx", true, false, []string{"azw3", "chm", "docx", "fb2", "hwp", "hwpx", "mobi", "svg", "xlsx", "pptx"}},
		{"always use office renders no documents", false, true, []string{}},
		{"always use office with office configured", true, true, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildViewerDocExtensions(tt.officeConfigured, tt.alwaysOnlyOffice).spa
			if got == nil {
				t.Fatal("spa list is nil; the frontend would receive null instead of []")
			}
			sort.Strings(tt.want)
			if !slices.Equal(got, tt.want) {
				t.Errorf("buildViewerDocExtensions(%v, %v) = %v, want %v", tt.officeConfigured, tt.alwaysOnlyOffice, got, tt.want)
			}
			for _, ext := range []string{"pdf", "epub", "txt", "md", "htm", "html", "xps", "cbz"} {
				if slices.Contains(got, ext) {
					t.Errorf("%q should not be served as a viewer document: %v", ext, got)
				}
			}
		})
	}
}

// TestViewerDocExtensionsGateAgreesWithServedList checks that every extension served to the frontend
// passes the disabled-previews gate for size=original, and that the cache follows settings changes.
func TestViewerDocExtensionsGateAgreesWithServedList(t *testing.T) {
	configs := []struct {
		officeURL string
		always    bool
	}{{"", false}, {"https://office.example", false}, {"", true}, {"https://office.example", true}}
	for _, cfg := range configs {
		withOfficeSettings(t, cfg.officeURL, cfg.always)
		served := viewerDocExtensionsFor().spa
		for _, ext := range served {
			if !isViewerOriginalPreview("original", "file."+ext, "") {
				t.Errorf("office=%q always=%v: %q is served but the original-preview gate rejects it", cfg.officeURL, cfg.always, ext)
			}
		}
		for ext := range viewerDocExtensionsFor().set {
			if !slices.Contains(served, strings.TrimPrefix(ext, ".")) {
				t.Errorf("office=%q always=%v: gate allows %q but it is not served", cfg.officeURL, cfg.always, ext)
			}
		}
	}
}
