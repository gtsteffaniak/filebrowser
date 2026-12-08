package quota

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

func TestNeedsCopyMoveSizing_CopyIgnoresSourceDebit(t *testing.T) {
	user := &users.User{ID: 1}
	ctx := CopyMoveContext{
		Principal:      user,
		Action:         "copy",
		ToSourcePath:   "/data",
		ToIndexPath:    "/outside/x",
		FromIndexPath:  "/box/x",
		FromSourceName: "Downloads",
	}
	if NeedsCopyMoveSizing(ctx) {
		t.Fatal("copy without destination quotas should not need sizing")
	}
}
