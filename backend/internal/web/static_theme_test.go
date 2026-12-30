package web

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/stretchr/testify/assert"
)

// New users are created with an empty theme name, so the "default" theme from
// the config has to apply to them without anyone picking it first.
func TestUserThemeCSSEmptyNameUsesDefaultTheme(t *testing.T) {
	old := settings.Config.Frontend.Styling.CustomThemeOptions
	t.Cleanup(func() { settings.Config.Frontend.Styling.CustomThemeOptions = old })
	settings.Config.Frontend.Styling.CustomThemeOptions = map[string]settings.CustomTheme{
		"default": {CssRaw: "body{color:red}"},
		"other":   {CssRaw: "body{color:blue}"},
	}

	assert.Equal(t, "body{color:red}", userThemeCSS(""))
	assert.Equal(t, "body{color:red}", userThemeCSS("default"))
	assert.Equal(t, "body{color:blue}", userThemeCSS("other"))
	assert.Equal(t, "", userThemeCSS("missing"))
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
