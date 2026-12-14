package share

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// PrepForFrontend builds API-safe ShareFrontend copies (never exposes backend Share fields).
// publicHost and publicScheme must be set when building share/download URLs (resolved in web/proxy.go).
// ownerLookup resolves share owner usernames from stable user ids; may be nil.
func PrepForFrontend(viewer *users.User, r *http.Request, publicHost, publicScheme string, ownerLookup func(uint64) string, links ...*Share) []*ShareFrontend {
	out := make([]*ShareFrontend, 0, len(links))
	for _, link := range links {
		if link == nil {
			continue
		}
		out = append(out, prepForFrontendOne(link, viewer, r, publicHost, publicScheme, ownerLookup))
	}
	return utils.NonNilSlice(out)
}

func copyShareFrontendFromShare(link *Share) ShareFrontend {
	snap := *link
	out := ShareFrontend{
		ShareEditable: ShareEditable{
			FrontendShareInfo: snap.FrontendShareInfo,
			ShareLimits:       snap.ShareLimits,
		},
		ShareColumns: snap.ShareColumns,
	}
	// Clients only ever see the presented identifier (alias when set, otherwise hash).
	out.Hash = PresentedHash(link)
	out.CustomHash = link.Alias
	if snap.AllowedUsernames != nil {
		out.AllowedUsernames = append([]string(nil), snap.AllowedUsernames...)
	}
	if snap.SidebarLinks != nil {
		out.SidebarLinks = make([]users.SidebarLink, len(snap.SidebarLinks))
		copy(out.SidebarLinks, snap.SidebarLinks)
	}
	return out
}

func prepForFrontendOne(link *Share, viewer *users.User, r *http.Request, publicHost, publicScheme string, ownerLookup func(uint64) string) *ShareFrontend {
	snap := *link
	out := copyShareFrontendFromShare(link)
	out.HasPassword = snap.HasPassword()
	if snap.UserID != 0 && ownerLookup != nil {
		out.Username = ownerLookup(snap.UserID)
	}
	if sourceInfo, ok := resolveSource(snap.SourcePath); ok {
		out.PathExists = utils.CheckPathExists(filepath.Join(sourceInfo.Path, out.Path))
	}
	if viewer != nil {
		out.CanEditShare = snap.UserCanEdit(viewer)
		if out.CanEditShare {
			out.SourceURL = snap.SourceURL(viewer)
		}
	}
	out.SingleFileShare = snap.IsSingleFileShare()
	out.Disabled = snap.IsDisabled()
	if r != nil && publicHost != "" {
		out.DownloadURL = PublicShareURL(publicHost, publicScheme, out.Hash, true, out.HasPassword)
		out.ShareURL = PublicShareURL(publicHost, publicScheme, out.Hash, false, out.HasPassword)
	}
	return &out
}

// publicBaseURLPrefix returns the normalized ExternalUrl or scheme://host + BaseURL
// prefix ending with "/", or BaseURL alone when host and scheme are both empty.
func publicBaseURLPrefix(host, scheme string) string {
	baseURL := "/"
	if trimmedBase := strings.Trim(settings.Config.Http.BaseURL, "/"); trimmedBase != "" {
		baseURL = "/" + trimmedBase + "/"
	}
	if ext := strings.TrimRight(settings.Config.Http.ExternalUrl, "/"); ext != "" {
		return ext + baseURL
	}
	if host == "" && scheme == "" {
		return baseURL
	}
	return fmt.Sprintf("%s://%s%s", scheme, host, baseURL)
}

// PublicShareURL builds share/download URLs using pre-resolved host and scheme (see web/proxy.go).
func PublicShareURL(host, scheme, hash string, isDirectDownload bool, hasPassword bool) string {
	prefix := publicBaseURLPrefix(host, scheme)
	if isDirectDownload && hasPassword {
		return fmt.Sprintf("%spublic/share/%s?download=true", prefix, hash)
	}
	if isDirectDownload {
		return fmt.Sprintf("%spublic/api/resources/download?hash=%s", prefix, hash)
	}
	return fmt.Sprintf("%spublic/share/%s", prefix, hash)
}
