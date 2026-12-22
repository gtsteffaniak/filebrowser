package web

import (
	"encoding/json"
	"html/template"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Everyone can read the page, so it carries the defaults that change how files are shown
// and none of the account settings.
func TestStaticDataAnonymousProfile(t *testing.T) {
	setupTestEnv(t)
	prevRenderer, prevAssets := templateRenderer, assetFs
	t.Cleanup(func() { templateRenderer, assetFs = prevRenderer, prevAssets })
	templateRenderer = &TemplateRenderer{templates: template.Must(template.New("index.html").Parse(
		`<script type="application/json">{{ .globalVars }}</script>`,
	))}
	assetFs = fstest.MapFS{}

	yes, no := true, false
	state.SetEffectiveUserDefaultsForTest(t, settings.UserDefaults{
		Listing: settings.UserDefaultsListing{
			SingleClick:     true,
			ViewMode:        "list",
			GallerySize:     7,
			HideFileExt:     ".secret",
			NewFileTemplate: []string{"internal.docx"},
		},
		Preview:     settings.UserDefaultsPreview{Video: &no},
		FileViewer:  settings.UserDefaultsFileViewer{DisableOnlyOfficeExt: ".txt"},
		FileLoading: users.FileLoading{UploadChunkSize: 4, DownloadChunkSize: 4},
		Account: settings.UserDefaultsAccount{
			Permissions:             settings.UserDefaultsAccountPermissions{Api: true, Admin: true, Share: true, Realtime: true},
			LockPassword:            true,
			RequirePasswordChange:   true,
			DisableSettings:         true,
			LoginMethod:             "password",
			AllowCustomShareURL:     &yes,
			MaxConcurrentTranscodes: 9,
		},
	})

	rec := httptest.NewRecorder()
	_, err := handleWithStaticData(rec, httptest.NewRequest("GET", "/", nil), &requestContext{}, "index.html", "text/html")
	require.NoError(t, err)
	body := rec.Body.String()
	var globalVars struct {
		AnonymousProfile json.RawMessage `json:"anonymousProfile"`
	}
	page := body[len(`<script type="application/json">`) : len(body)-len(`</script>`)]
	require.NoError(t, json.Unmarshal([]byte(page), &globalVars))

	var profile users.NonAdminEditable
	require.NoError(t, json.Unmarshal(globalVars.AnonymousProfile, &profile))
	assert.True(t, profile.SingleClick)
	assert.Equal(t, "list", profile.ViewMode)
	assert.Equal(t, 7, profile.GallerySize)
	assert.Equal(t, ".txt", profile.DisableOnlyOfficeExt)
	assert.False(t, profile.Preview.Video)
	assert.Equal(t, users.FileLoading{UploadChunkSize: 4}, profile.FileLoading)

	var keys map[string]any
	require.NoError(t, json.Unmarshal(globalVars.AnonymousProfile, &keys))
	for _, key := range []string{
		"permissions", "perm", "scopes", "sourcePermissions", "lockPassword", "requirePasswordChange",
		"disableSettings", "loginMethod", "allowCustomShareURL", "maxConcurrentTranscodes",
	} {
		assert.NotContains(t, keys, key)
	}
	assert.NotContains(t, body, ".secret")
	assert.NotContains(t, body, "internal.docx")
}
