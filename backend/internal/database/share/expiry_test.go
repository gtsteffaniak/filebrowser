package share

import (
	"testing"
	"time"
)

func TestIsExpired(t *testing.T) {
	t.Parallel()
	if (&Share{}).IsExpired() {
		t.Fatal("zero expire should not be expired")
	}
	past := &Share{ShareColumns: ShareColumns{Expire: time.Now().Unix() - 10}}
	if !past.IsExpired() {
		t.Fatal("past expire should be expired")
	}
	future := &Share{ShareColumns: ShareColumns{Expire: time.Now().Unix() + 3600}}
	if future.IsExpired() {
		t.Fatal("future expire should not be expired")
	}
}
