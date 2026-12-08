package share

import (
	"testing"
	"time"
)

func TestShareIsDisabledWhenExpired(t *testing.T) {
	past := time.Now().Add(-time.Hour).Unix()
	future := time.Now().Add(time.Hour).Unix()

	kept := &Share{
		ShareSettings: ShareSettings{
			FrontendShareInfo: FrontendShareInfo{KeepAfterExpiration: true},
		},
		ShareColumns: ShareColumns{Expire: past},
	}
	if !kept.IsDisabled() {
		t.Fatal("expired share must be disabled even when kept after expiration")
	}

	active := &Share{ShareColumns: ShareColumns{Expire: future}}
	if active.IsDisabled() {
		t.Fatal("non-expired share must not be disabled")
	}

	permanent := &Share{ShareColumns: ShareColumns{Expire: 0}}
	if permanent.IsDisabled() {
		t.Fatal("permanent share must not be disabled")
	}
}
