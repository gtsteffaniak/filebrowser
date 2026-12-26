package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// writeTree creates files from "folder/name:content" entries, the format readTree returns.
func writeTree(t *testing.T, root, tree string) {
	t.Helper()
	for _, entry := range strings.Fields(tree) {
		name, content, _ := strings.Cut(entry, ":")
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readTree(t *testing.T, root string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(root, "*", "*"))
	for i, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		files[i] = filepath.ToSlash(file[len(root)+1:]) + ":" + string(content)
	}
	return strings.Join(files, " ")
}

func patchResources(t *testing.T, d *Context, req MoveCopyRequest) (failed []string) {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if _, err = ResourcePatchHandler(rec, httptest.NewRequest(http.MethodPatch, "/api/resources", bytes.NewReader(body)), d); err != nil {
		t.Fatal(err)
	}
	var resp MoveCopyResponse
	if err = json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	for _, item := range resp.Failed {
		failed = append(failed, item.Message)
	}
	return failed
}

func TestResourcePatch_Overwrite(t *testing.T) {
	const before = "acme/a.txt:acme dest/taken.txt:old globex/a.txt:globex"
	const untouched = " private/taken.txt:secret snapshot/a.txt:acme" // snapshot/a.txt is a hard link to acme/a.txt
	item := func(from, to string) MoveCopyItem {
		return MoveCopyItem{FromSource: "data", FromPath: from, ToSource: "data", ToPath: to}
	}
	onTaken := []MoveCopyItem{item("/acme/a.txt", "/dest/taken.txt")}
	bothOnTaken := []MoveCopyItem{onTaken[0], item("/globex/a.txt", "/dest/taken.txt")}
	sameName := []MoveCopyItem{item("/acme/a.txt", "/dest/a.txt"), item("/globex/a.txt", "/dest/a.txt")}
	denied := []MoveCopyItem{item("/acme/a.txt", "/private/taken.txt"), item("/acme/a.txt", "/private/free.txt")}
	exists, written, noAccess := errDestinationExists.Error(), errDestinationWritten.Error(), "access denied to destination path"

	tests := []struct {
		name   string
		req    MoveCopyRequest
		failed []string
		after  string
	}{
		{"move onto existing", MoveCopyRequest{Action: "move", Items: onTaken}, []string{exists}, before},
		{"rename onto existing", MoveCopyRequest{Action: "rename", Items: onTaken}, []string{exists}, before},
		{"copy onto existing", MoveCopyRequest{Action: "copy", Items: onTaken}, []string{exists}, before},
		{"move same name twice", MoveCopyRequest{Action: "move", Items: sameName}, []string{written}, "dest/a.txt:acme dest/taken.txt:old globex/a.txt:globex"},
		{"move same name twice, replace", MoveCopyRequest{Action: "move", Overwrite: true, Items: bothOnTaken}, []string{written}, "dest/taken.txt:acme globex/a.txt:globex"},
		{"copy same name twice, replace", MoveCopyRequest{Action: "copy", Overwrite: true, Items: bothOnTaken}, []string{written}, "acme/a.txt:acme dest/taken.txt:acme globex/a.txt:globex"},
		{"copy onto its hard link, replace", MoveCopyRequest{Action: "copy", Overwrite: true, Items: []MoveCopyItem{item("/acme/a.txt", "/snapshot/a.txt")}}, []string{errSameItem.Error()}, before},
		{"no access does not reveal what exists", MoveCopyRequest{Action: "move", Items: denied}, []string{noAccess, noAccess}, before},
		{"move, replace", MoveCopyRequest{Action: "move", Overwrite: true, Items: onTaken}, nil, "dest/taken.txt:acme globex/a.txt:globex"},
		{"copy, replace", MoveCopyRequest{Action: "copy", Overwrite: true, Items: onTaken}, nil, "acme/a.txt:acme dest/taken.txt:acme globex/a.txt:globex"},
		{"copy, auto-rename", MoveCopyRequest{Action: "copy", Rename: true, Items: onTaken}, nil, "acme/a.txt:acme dest/taken(1).txt:acme dest/taken.txt:old globex/a.txt:globex"},
		{"change of case, where the new name may already exist", MoveCopyRequest{Action: "move", Items: []MoveCopyItem{item("/acme/a.txt", "/acme/A.txt")}}, nil, "acme/A.txt:acme dest/taken.txt:old globex/a.txt:globex"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, root, source, username := setupExtractAccessPolicyTest(t)
			if err := preview.StartPreviewGenerator(1, t.TempDir()); err != nil {
				t.Fatal(err)
			}
			indexing.GetIndex(source).Config.ResolvedRules.IndexingDisabled = true
			if err := state.DenyUser(root, utils.IndexPathFromNormalized("/private/", true), username); err != nil {
				t.Fatal(err)
			}
			user, err := state.GetUserByUsername(username)
			if err != nil {
				t.Fatal(err)
			}
			writeTree(t, root, before+untouched)
			link := filepath.Join(root, "snapshot", "a.txt")
			if err = errors.Join(os.Remove(link), os.Link(filepath.Join(root, "acme", "a.txt"), link)); err != nil {
				t.Fatal(err)
			}
			if failed := patchResources(t, &Context{User: &user}, tt.req); !slices.Equal(failed, tt.failed) {
				t.Errorf("failed=%q, want %q", failed, tt.failed)
			}
			if after := readTree(t, root); after != tt.after+untouched {
				t.Errorf("files after:\n got %s\nwant %s", after, tt.after+untouched)
			}
		})
	}
}

func TestResourcePatch_RefusalReleasesQuotaReservation(t *testing.T) {
	root := setupDeleteQuotaTest(t)
	user, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, root, "large.txt:larger-than-what-it-would-replace limited/small.txt:x")
	limited, err := state.CreateFolderQuota(root, "/limited", user.ID, 1024, "accounted")
	if err != nil {
		t.Fatal(err)
	}
	item := MoveCopyItem{FromSource: "Downloads", FromPath: "/large.txt", ToSource: "Downloads", ToPath: "/limited/small.txt"}
	if failed := patchResources(t, &Context{User: &user}, MoveCopyRequest{Action: "copy", Items: []MoveCopyItem{item}}); !slices.Equal(failed, []string{errDestinationExists.Error()}) {
		t.Fatalf("failed=%q", failed)
	}
	if used, reserved := state.GetQuotaCounterSnapshot(limited.ID); used != 0 || reserved != 0 {
		t.Fatalf("used=%d reserved=%d after a refused copy, want 0 and 0", used, reserved)
	}
}
