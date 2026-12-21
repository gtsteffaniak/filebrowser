package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
)

func TestPublicItemsGetHandlerHidesUploadShareContents(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/public/api/resources/items?hash=upload_hash&path=/", nil)
	status, err := publicItemsGetHandler(httptest.NewRecorder(), req, &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{ShareType: "upload"},
			},
		},
	})
	if status != http.StatusNotImplemented {
		t.Fatalf("upload share items: status = %d, want 501", status)
	}
	if err == nil || err.Error() != "browsing is disabled for upload shares" {
		t.Fatalf("upload share items: err = %v, want browsing disabled", err)
	}
}

func TestPublicItemsGetHandlerDoesNotRefuseNormalShare(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/public/api/resources/items?hash=normal_hash&path=/", nil)
	status, err := publicItemsGetHandler(httptest.NewRecorder(), req, &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{ShareType: "normal"},
			},
			ShareColumns: share.ShareColumns{Hash: "normal_hash"},
			SourcePath:   "/missing-source",
		},
	})
	if status != http.StatusNotFound {
		t.Fatalf("normal share with missing source: status = %d, want 404 (not upload-share 501)", status)
	}
	if err == nil || err.Error() != "source not found" {
		t.Fatalf("normal share: err = %v, want source not found", err)
	}
}
