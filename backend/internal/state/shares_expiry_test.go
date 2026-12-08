package state

import (
	"errors"
	"testing"
	"time"

	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
)

func keptExpiredShare(hash string) *share.Share {
	past := time.Now().Add(-time.Hour).Unix()
	return &share.Share{
		ShareSettings: share.ShareSettings{
			FrontendShareInfo: share.FrontendShareInfo{
				KeepAfterExpiration: true,
				ShareType:           "normal",
			},
		},
		ShareColumns: share.ShareColumns{
			Hash:   hash,
			Path:   "/owner/",
			Expire: past,
		},
		SourcePath: "/src",
		UserID:     1,
		Version:    1,
	}
}

func TestGetShareRejectsExpiredEvenWhenKept(t *testing.T) {
	newAuthSigningKeyTestStore(t)
	resetShareCacheForAliasTest(t)
	const hash = "kept-expired-public-lookup"
	if err := CreateShare(keptExpiredShare(hash)); err != nil {
		t.Fatal(err)
	}
	if _, err := GetShare(hash); !errors.Is(err, liberrors.ErrShareDisabled) {
		t.Fatalf("GetShare must return ErrShareDisabled for kept-expired shares, got %v", err)
	}
}

func TestGetShareForManagementReturnsKeptExpired(t *testing.T) {
	newAuthSigningKeyTestStore(t)
	resetShareCacheForAliasTest(t)
	const hash = "kept-expired-mgmt-lookup"
	link := keptExpiredShare(hash)
	wantExpire := link.Expire
	if err := CreateShare(link); err != nil {
		t.Fatal(err)
	}
	got, err := GetShareForManagement(hash)
	if err != nil {
		t.Fatalf("GetShareForManagement: %v", err)
	}
	if got.Hash != hash || got.Expire != wantExpire || !got.KeepAfterExpiration {
		t.Fatalf("unexpected share: hash=%q expire=%d keep=%v", got.Hash, got.Expire, got.KeepAfterExpiration)
	}
}

func TestListAllSharesIncludesKeptExpired(t *testing.T) {
	store := newAuthSigningKeyTestStore(t)
	link := keptExpiredShare("kept-expired-restart-load")
	if err := store.SaveShare(link); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListAllShares()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Hash == link.Hash {
			return
		}
	}
	t.Fatal("ListAllShares must include kept-expired shares for reload after restart")
}

func TestPrepShareForFrontend_DisabledWhenKeptExpired(t *testing.T) {
	newAuthSigningKeyTestStore(t)
	resetShareCacheForAliasTest(t)
	const hash = "kept-expired-frontend-flag"
	if err := CreateShare(keptExpiredShare(hash)); err != nil {
		t.Fatal(err)
	}
	got, err := GetShareForManagement(hash)
	if err != nil {
		t.Fatal(err)
	}
	prepped := PrepShareForFrontend(nil, nil, "", "", got)
	if prepped == nil || !prepped.Disabled {
		t.Fatal("owner share list must surface computed disabled for kept-expired shares")
	}
}
