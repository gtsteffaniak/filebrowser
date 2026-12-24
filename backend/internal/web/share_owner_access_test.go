package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

const ownerAccessShareHash = "owner_access_web_test1"

func createActiveShareForOwner(t *testing.T, ownerID uint64) {
	t.Helper()
	link := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{ShareType: "normal"},
			ShareLimits:       share.ShareLimits{SourceName: "srv"},
		},
		ShareColumns: share.ShareColumns{
			Hash:   ownerAccessShareHash,
			Path:   "/",
			Expire: 0,
		},
		SourcePath: "/srv",
		UserID:     ownerID,
		Version:    1,
	}
	if err := state.CreateShare(link); err != nil {
		t.Fatalf("CreateShare: %v", err)
	}
}

func TestShareInfoHandler_RejectsWhenOwnerLacksSharePermission(t *testing.T) {
	owner, _, _ := setupShareAuthTestUsers(t)
	createActiveShareForOwner(t, owner.ID)

	owner.Permissions.Share = false
	if err := state.UpdateUser(owner, "", "permissions"); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/public/api/share/info?hash="+ownerAccessShareHash, nil)
	rec := httptest.NewRecorder()
	status, err := shareInfoHandler(rec, req, &Context{User: &users.User{
		FrontendUser: users.FrontendUser{Username: users.AnonymousUserName},
	}})
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got status=%d err=%v", status, err)
	}
}

func TestShareInfoHandler_RejectsWhenOwnerDeleted(t *testing.T) {
	owner, _, _ := setupShareAuthTestUsers(t)
	createActiveShareForOwner(t, owner.ID)

	if err := state.DeleteUser(owner.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/public/api/share/info?hash="+ownerAccessShareHash, nil)
	rec := httptest.NewRecorder()
	status, err := shareInfoHandler(rec, req, &Context{User: &users.User{
		FrontendUser: users.FrontendUser{Username: users.AnonymousUserName},
	}})
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got status=%d err=%v", status, err)
	}
}

func TestShareInfoHandler_ReportsDownloadLimit(t *testing.T) {
	owner, _, _ := setupShareAuthTestUsers(t)
	createActiveShareForOwner(t, owner.ID)
	for _, limit := range []int{0, 1} {
		if err := state.UpdateShare(ownerAccessShareHash, func(s *share.Share) error {
			s.DownloadsLimit = limit
			return nil
		}); err != nil {
			t.Fatalf("UpdateShare: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/public/api/share/info?hash="+ownerAccessShareHash, nil)
		rec := httptest.NewRecorder()
		if _, err := shareInfoHandler(rec, req, &Context{User: &users.User{
			FrontendUser: users.FrontendUser{Username: users.AnonymousUserName},
		}}); err != nil {
			t.Fatalf("limit %d: %v", limit, err)
		}
		var info struct {
			DownloadsLimited *bool `json:"downloadsLimited"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
			t.Fatal(err)
		}
		if info.DownloadsLimited == nil || *info.DownloadsLimited != (limit > 0) {
			t.Errorf("limit %d: %s", limit, rec.Body.String())
		}
	}
}
