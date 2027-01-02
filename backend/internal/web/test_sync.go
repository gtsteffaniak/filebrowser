package web

import (
	"sync"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// webGlobalTestMu serializes tests that mutate process-wide settings.Config or state.
var webGlobalTestMu sync.Mutex

func lockWebGlobals(t testing.TB) {
	t.Helper()
	webGlobalTestMu.Lock()
	t.Cleanup(webGlobalTestMu.Unlock)
}

// suppressQuickSetupAdmin disables password/noauth bootstrap so empty test DBs stay
// without a pre-created admin user (tests create their own). Restores prior flags on cleanup.
func suppressQuickSetupAdmin(t testing.TB) {
	t.Helper()
	savedPassword := settings.Config.Auth.Methods.PasswordAuth.Enabled
	savedNoAuth := settings.Config.Auth.Methods.NoAuth
	settings.Config.Auth.Methods.PasswordAuth.Enabled = false
	settings.Config.Auth.Methods.NoAuth = false
	t.Cleanup(func() {
		settings.Config.Auth.Methods.PasswordAuth.Enabled = savedPassword
		settings.Config.Auth.Methods.NoAuth = savedNoAuth
	})
}
