package share

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestPublicShareURLPasswordProtectedDirectLink(t *testing.T) {
	orig := settings.Config.Http
	t.Cleanup(func() { settings.Config.Http = orig })
	settings.Config.Http.BaseURL = "/files/"

	got := PublicShareURL("example.com", "https", "abc123", true, true)
	want := "https://example.com/files/public/share/abc123?download=true"
	if got != want {
		t.Fatalf("PublicShareURL() = %q, want %q", got, want)
	}
}

func TestPublicShareURLDirectDownloadWithoutPassword(t *testing.T) {
	orig := settings.Config.Http
	t.Cleanup(func() { settings.Config.Http = orig })
	settings.Config.Http.BaseURL = "/files/"

	got := PublicShareURL("example.com", "https", "abc123", true, false)
	want := "https://example.com/files/public/api/resources/download?hash=abc123"
	if got != want {
		t.Fatalf("PublicShareURL() = %q, want %q", got, want)
	}
}

func TestPublicShareURLExternalURLWithSubpathNoDoubleSlash(t *testing.T) {
	orig := settings.Config.Http
	t.Cleanup(func() { settings.Config.Http = orig })

	tests := []struct {
		name             string
		externalURL      string
		baseURL          string
		isDirectDownload bool
		hasPassword      bool
		want             string
	}{
		{
			name:        "share page with trailing slash on externalUrl and subpath",
			externalURL: "https://example.com/",
			baseURL:     "/files/",
			want:        "https://example.com/files/public/share/abc123",
		},
		{
			name:        "share page without trailing slash on externalUrl and subpath",
			externalURL: "https://example.com",
			baseURL:     "/files/",
			want:        "https://example.com/files/public/share/abc123",
		},
		{
			name:             "direct download with externalUrl and subpath",
			externalURL:      "https://example.com/",
			baseURL:          "/files/",
			isDirectDownload: true,
			want:             "https://example.com/files/public/api/resources/download?hash=abc123",
		},
		{
			name:             "password protected direct download with externalUrl and subpath",
			externalURL:      "https://example.com/",
			baseURL:          "/files/",
			isDirectDownload: true,
			hasPassword:      true,
			want:             "https://example.com/files/public/share/abc123?download=true",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			settings.Config.Http.ExternalUrl = tc.externalURL
			settings.Config.Http.BaseURL = tc.baseURL

			got := PublicShareURL("localhost", "http", "abc123", tc.isDirectDownload, tc.hasPassword)
			if got != tc.want {
				t.Fatalf("PublicShareURL() = %q, want %q", got, tc.want)
			}
		})
	}
}
