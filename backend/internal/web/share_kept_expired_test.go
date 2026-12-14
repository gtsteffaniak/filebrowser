package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

const keptExpiredShareHash = "kept_expired_web_test01"

func createKeptExpiredShare(t *testing.T, ownerID uint64) {
	t.Helper()
	past := time.Now().Add(-time.Hour).Unix()
	link := &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{
				KeepAfterExpiration: true,
				ShareType:           "normal",
			},
			ShareLimits: share.ShareLimits{SourceName: "srv"},
		},
		ShareColumns: share.ShareColumns{
			Hash:   keptExpiredShareHash,
			Path:   "/",
			Expire: past,
		},
		SourcePath: "/srv",
		UserID:     ownerID,
		Version:    1,
	}
	if err := state.CreateShare(link); err != nil {
		t.Fatalf("CreateShare: %v", err)
	}
}

func TestShareInfoHandler_RejectsKeptExpiredShare(t *testing.T) {
	owner, _, _ := setupShareAuthTestUsers(t)
	createKeptExpiredShare(t, owner.ID)

	req := httptest.NewRequest(http.MethodGet, "/public/api/share/info?hash="+keptExpiredShareHash, nil)
	rec := httptest.NewRecorder()
	status, err := shareInfoHandler(rec, req, &Context{User: &users.User{
		FrontendUser: users.FrontendUser{Username: users.AnonymousUserName},
	}})
	if status != http.StatusNotFound {
		t.Fatalf("expected 404, got status=%d err=%v", status, err)
	}
}

func TestSharePostUpdate_OwnerCanExtendKeptExpiredShare(t *testing.T) {
	owner, _, _ := setupShareAuthTestUsers(t)
	createKeptExpiredShare(t, owner.ID)

	const hour = int64(time.Hour / time.Second)
	before := time.Now().Unix()
	raw, err := json.Marshal(map[string]interface{}{
		"hash":    keptExpiredShareHash,
		"expires": "2",
		"unit":    "hours",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/share", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	status, err := sharePostHandler(rec, req, &Context{User: owner})
	after := time.Now().Unix()
	if status != http.StatusOK {
		t.Fatalf("owner extend: expected 200, got status=%d err=%v", status, err)
	}

	got, err := state.GetShare(keptExpiredShareHash)
	if err != nil {
		t.Fatalf("GetShare after extend: %v", err)
	}
	if got.Expire < before+2*hour || got.Expire > after+2*hour {
		t.Fatalf("Expire=%d want within [%d, %d]", got.Expire, before+2*hour, after+2*hour)
	}

	infoReq := httptest.NewRequest(http.MethodGet, "/public/api/share/info?hash="+keptExpiredShareHash, nil)
	infoRec := httptest.NewRecorder()
	infoStatus, infoErr := shareInfoHandler(infoRec, infoReq, &Context{User: &users.User{
		FrontendUser: users.FrontendUser{Username: users.AnonymousUserName},
	}})
	if infoStatus != http.StatusOK {
		t.Fatalf("public info after extend: expected 200, got status=%d err=%v", infoStatus, infoErr)
	}
}
