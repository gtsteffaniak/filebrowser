package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
)

func TestPublicUploadHandlerDeniesOverrideWhenReplacementsDisallowed(t *testing.T) {
	t.Parallel()

	d := &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType:         "upload",
					AllowCreate:       true,
					AllowReplacements: false,
				},
			},
		},
	}

	for _, query := range []string{"override=true", "action=override"} {
		req := httptest.NewRequest(http.MethodPost, "/public/api/resources?"+query, nil)
		status, err := publicUploadHandler(httptest.NewRecorder(), req, d)
		if status != http.StatusForbidden {
			t.Fatalf("query %q: expected 403, got %d", query, status)
		}
		if err == nil || err.Error() != "cannot overwrite files for this share" {
			t.Fatalf("query %q: unexpected err: %v", query, err)
		}
	}
}

func TestPublicUploadHandlerAllowsOverrideQueryWhenReplacementsAllowed(t *testing.T) {
	t.Parallel()

	d := &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType:         "upload",
					AllowCreate:       true,
					AllowReplacements: true,
				},
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources?override=true", nil)
	status, _ := publicUploadHandler(httptest.NewRecorder(), req, d)
	if status == http.StatusForbidden {
		t.Fatal("expected override guard not to forbid when AllowReplacements is true")
	}
}

func TestPublicItemsGetHandlerDeniesListingForUploadShares(t *testing.T) {
	t.Parallel()

	d := &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType: "upload",
				},
			},
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/public/api/resources/items?path=/", nil)
	status, err := publicItemsGetHandler(httptest.NewRecorder(), req, d)
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", status)
	}
	// Same message withHashFileHelper gives when it cannot fetch the file info for the share path.
	if err == nil || err.Error() != "error fetching share from server" {
		t.Fatalf("unexpected err: %v", err)
	}
}
