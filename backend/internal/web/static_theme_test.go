package web

import (
	"testing"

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
