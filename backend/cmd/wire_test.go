package cmd

import (
	"context"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/app"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/transcoding"
)

func mustWireServices(t *testing.T, store *state.Store) {
	t.Helper()
	if store == nil {
		store = state.Default()
	}
	app.MustWireServices(store)
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = transcoding.CloseDefault(closeCtx)
	})
}
