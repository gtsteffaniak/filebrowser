package web

import (
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/stretchr/testify/assert"
)

func openStaticThemeTestDB(t *testing.T) {
	t.Helper()
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := state.Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
}

func TestResolvedThemeCSSEmptyNameUsesBundledDefault(t *testing.T) {
	openStaticThemeTestDB(t)
	id, css := state.ResolvedThemeCSS("", nil, "", false)
	assert.Equal(t, themes.BundledDefaultID, id)
	assert.Equal(t, "", css)
}

func TestBootstrapSelectedTheme(t *testing.T) {
	viewer := &users.User{FrontendUser: users.FrontendUser{
		NonAdminEditable: users.NonAdminEditable{CustomTheme: "thm_user_private"},
		Username:         "bob",
	}}

	emptyShare := share.Share{ShareColumns: share.ShareColumns{Hash: "abc"}}
	id, _ := bootstrapSelectedTheme(&requestContext{User: viewer, ShareValid: true, Share: emptyShare})
	assert.Equal(t, themes.BundledDefaultID, id, "logged-in viewer on a share with no theme uses their theme (bundled fallback without DB)")

	setShare := share.Share{
		ShareSettings: share.ShareSettings{FrontendShareInfo: share.FrontendShareInfo{ShareTheme: "thm_share"}},
		ShareColumns:  share.ShareColumns{Hash: "abc"},
	}
	id, _ = bootstrapSelectedTheme(&requestContext{User: viewer, ShareValid: true, Share: setShare})
	assert.Equal(t, themes.BundledDefaultID, id, "set share theme still resolves as a system selection")

	id, css := bootstrapSelectedTheme(&requestContext{
		User:       &users.User{FrontendUser: users.FrontendUser{Username: "anonymous"}},
		ShareValid: true,
		Share:      emptyShare,
	})
	assert.Equal(t, themes.BundledDefaultID, id)
	assert.Equal(t, "", css)

	id, css = bootstrapSelectedTheme(&requestContext{
		User: &users.User{FrontendUser: users.FrontendUser{Username: "anonymous"}},
	})
	assert.Equal(t, "", id)
	assert.Equal(t, "", css)

	legacyDefault := share.Share{
		ShareSettings: share.ShareSettings{FrontendShareInfo: share.FrontendShareInfo{ShareTheme: "default"}},
		ShareColumns:  share.ShareColumns{Hash: "abc"},
	}
	_, ok := explicitShareTheme(&requestContext{ShareValid: true, Share: legacyDefault})
	assert.False(t, ok, "legacy form sentinel default is inherit, not a forced share theme")
	_, ok = explicitShareTheme(&requestContext{ShareValid: true, Share: setShare})
	assert.True(t, ok)
}