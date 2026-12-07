package iteminfo

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/stretchr/testify/require"
)

func TestHasDocConvertableExtension_textAndFolio(t *testing.T) {
	t.Cleanup(func() {
		settings.Config.Integrations.Media.AlwaysUseOnlyOffice = false
	})

	require.True(t, HasDocConvertableExtension("readme.txt", "text/plain"))
	require.True(t, HasDocConvertableExtension("styles.css", "text/css"))
	require.True(t, HasDocConvertableExtension("doc.pdf", "application/pdf"))
	require.False(t, HasDocConvertableExtension("video.mp4", "video/mp4"))

	settings.Config.Integrations.Media.AlwaysUseOnlyOffice = true
	require.False(t, HasDocConvertableExtension("doc.pdf", "application/pdf"))
}
