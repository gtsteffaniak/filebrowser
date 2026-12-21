package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

func TestGetShareHidesKeptExpiredFromPublic(t *testing.T) {
	owner, _, _ := setupShareAuthTestUsers(t)
	kept := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{
				ShareType:           "normal",
				KeepAfterExpiration: true,
			},
			ShareLimits: share.ShareLimits{SourceName: "srv"},
		},
		ShareColumns: share.ShareColumns{
			Hash:   "kept_expired_hash",
			Path:   "/",
			Expire: time.Now().Unix() - 60,
		},
		SourcePath: "/srv",
		UserID:     owner.ID,
		Version:    1,
	}
	if err := state.CreateShare(kept); err != nil {
		t.Fatalf("CreateShare: %v", err)
	}

	_, err := state.GetShare("kept_expired_hash")
	if !errors.Is(err, liberrors.ErrShareDisabled) {
		t.Fatalf("GetShare err = %v, want ErrShareDisabled", err)
	}

	managed, err := state.GetShareForManagement("kept_expired_hash")
	if err != nil {
		t.Fatalf("GetShareForManagement: %v", err)
	}
	if managed.Hash != "kept_expired_hash" {
		t.Fatalf("management hash = %q", managed.Hash)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/public/api/resources?hash=kept_expired_hash&path=/", http.NoBody)
	withHashFile(publicGetResourceHandler)(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("public GET kept-expired: status = %d, want 404", rec.Code)
	}

	status, err := shareDeleteHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/api/share?hash=kept_expired_hash", nil), &Context{User: owner})
	if status != http.StatusOK {
		t.Fatalf("owner delete kept-expired: status=%d err=%v", status, err)
	}
}

func TestGetShareHidesWhenOwnerLosesSharePermission(t *testing.T) {
	owner, _, _ := setupShareAuthTestUsers(t)
	createVictimShare(t, owner.ID)

	if err := state.UpdateUser(&users.User{
		ID: owner.ID,
		FrontendUser: users.FrontendUser{
			Permissions: users.Permissions{Share: false},
		},
	}, "", "permissions"); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}

	_, err := state.GetShare(victimShareHash)
	if !errors.Is(err, liberrors.ErrShareDisabled) {
		t.Fatalf("GetShare after revoked share perm: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/public/api/resources?hash="+victimShareHash+"&path=/", http.NoBody)
	withHashFile(publicGetResourceHandler)(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("public GET after revoked share perm: status = %d, want 404", rec.Code)
	}

	if _, err := state.GetShareForManagement(victimShareHash); err != nil {
		t.Fatalf("owner/admin management lookup should still work: %v", err)
	}
}

func TestPublicShareLookupErrMasksDisabled(t *testing.T) {
	if !errors.Is(state.PublicShareLookupErr(liberrors.ErrShareDisabled), liberrors.ErrShareNotFound) {
		t.Fatal("disabled shares must look like not found on public routes")
	}
}
