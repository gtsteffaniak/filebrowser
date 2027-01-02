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
	lockWebGlobals(t)
	configBefore := settings.Config
	isPlaywrightBefore := settings.Env.IsPlaywright
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	t.Cleanup(func() {
		settings.SwapConfigForTest(configBefore)
		settings.Env.IsPlaywright = isPlaywrightBefore
	})
	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	suppressQuickSetupAdmin(t)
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
	openStaticThemeTestDB(t)
	viewer := &users.User{FrontendUser: users.FrontendUser{
		NonAdminEditable: users.NonAdminEditable{CustomThemeID: "thm_user_private"},
		Username:         "bob",
	}}

	emptyShare := share.Share{ShareColumns: share.ShareColumns{Hash: "abc"}}
	id, _ := bootstrapSelectedTheme(&requestContext{User: viewer, ShareValid: true, Share: emptyShare})
	assert.Equal(t, themes.BundledDefaultID, id, "logged-in viewer on a share with no theme uses their theme (bundled fallback without DB)")

	setShare := share.Share{
		ShareSettings: share.ShareSettings{FrontendShareInfo: share.FrontendShareInfo{ShareThemeID: themes.BundledReduceCornersID}},
		ShareColumns:  share.ShareColumns{Hash: "abc"},
	}
	id, _ = bootstrapSelectedTheme(&requestContext{User: viewer, ShareValid: true, Share: setShare})
	assert.Equal(t, themes.BundledReduceCornersID, id, "explicit share theme wins over viewer theme")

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

	legacyOnly := share.Share{
		ShareSettings: share.ShareSettings{FrontendShareInfo: share.FrontendShareInfo{ShareTheme: "default"}},
		ShareColumns:  share.ShareColumns{Hash: "abc"},
	}
	_, ok := explicitShareTheme(&requestContext{ShareValid: true, Share: legacyOnly})
	assert.False(t, ok, "v2.2.x shareTheme alone is ignored; no forced share theme")
	_, ok = explicitShareTheme(&requestContext{ShareValid: true, Share: setShare})
	assert.True(t, ok)

	brokenShare := share.Share{
		ShareSettings: share.ShareSettings{FrontendShareInfo: share.FrontendShareInfo{ShareThemeID: "thm_missing_row"}},
		ShareColumns:  share.ShareColumns{Hash: "broken"},
	}
	_, ok = explicitShareTheme(&requestContext{ShareValid: true, Share: brokenShare})
	assert.False(t, ok, "missing theme row should not force share theme")
	id, _ = bootstrapSelectedTheme(&requestContext{
		User:       &users.User{FrontendUser: users.FrontendUser{Username: "anonymous"}},
		ShareValid: true,
		Share:      brokenShare,
	})
	assert.Equal(t, themes.BundledDefaultID, id, "broken shareThemeId falls back to bundled default")
}
