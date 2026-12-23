package web

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/app"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func setupPutQuotaTest(t *testing.T) string {
	t.Helper()
	return setupPutQuotaTestAt(t, filepath.Join(t.TempDir(), "downloads"))
}

func setupPutQuotaTestAt(t *testing.T, downloadsPath string) string {
	t.Helper()
	lockWebGlobals(t)
	if err := os.MkdirAll(downloadsPath, 0755); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "quota-http-test.sqlite")
	if _, err := state.Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	app.MustWireServices(state.Default())
	stopTranscodeManagerOnCleanup(t)
	t.Cleanup(func() {
		state.Close()
	})

	settings.Config.Server.SourceMap = map[string]*settings.Source{
		downloadsPath: {
			Path: downloadsPath,
			Name: "Downloads",
		},
	}
	settings.Config.Server.NameToSource = map[string]*settings.Source{
		"Downloads": settings.Config.Server.SourceMap[downloadsPath],
	}
	settings.InitializeUserResolvers()

	adminUser := &users.User{
		ID: 1,
		FrontendUser: users.FrontendUser{
			Username:    "admin",
			Permissions: users.Permissions{Admin: true},
		},
		BackendScopes: []users.BackendScope{
			{Path: downloadsPath, Scope: "/"},
		},
		BackendSourcePermissions: map[string]users.SourceFilePermissions{
			downloadsPath: {
				View:     true,
				Download: true,
				Modify:   true,
				Create:   true,
				Delete:   true,
			},
		},
		Version: users.SourcePermissionsMigrationVersion,
	}
	if err := state.CreateUser(adminUser, ""); err != nil {
		t.Fatal(err)
	}
	adminUser.Permissions = users.Permissions{Admin: true}
	if err := state.UpdateUser(adminUser, "", "permissions"); err != nil {
		t.Fatal(err)
	}
	if err := state.UpdateUser(adminUser, "", "backendScopes"); err != nil {
		t.Fatal(err)
	}
	if err := state.UpdateUser(adminUser, "", "backendSourcePermissions"); err != nil {
		t.Fatal(err)
	}

	indexing.SetTestIndex("Downloads", downloadsPath)
	t.Cleanup(func() {
		indexing.ClearTestIndices()
	})

	admin, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.CreateFolderQuota(downloadsPath, "/projects", admin.ID, 5*1024*1024, "accounted"); err != nil {
		t.Fatal(err)
	}

	filePath := filepath.Join(downloadsPath, "projects", "edit.txt")
	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		t.Fatal(err)
	}
	oneMB := strings.Repeat("a", 1024*1024)
	if err := os.WriteFile(filePath, []byte(oneMB), 0644); err != nil {
		t.Fatal(err)
	}

	return downloadsPath
}

func TestResourcePutHandler_RejectsGrowthOverQuota(t *testing.T) {
	downloadsPath := setupPutQuotaTest(t)

	adminUser, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	ctx := &requestContext{User: &adminUser}

	sevenMB := strings.Repeat("b", 7*1024*1024)
	req := httptest.NewRequest(http.MethodPut, "/api/resources?source=Downloads&path=/projects/edit.txt", strings.NewReader(sevenMB))
	req.ContentLength = int64(len(sevenMB))
	rec := httptest.NewRecorder()

	status, handlerErr := resourcePutHandler(rec, req, ctx)
	if status != http.StatusInsufficientStorage {
		t.Fatalf("expected 507, got status=%d err=%v body=%s", status, handlerErr, rec.Body.String())
	}

	onDisk, err := os.ReadFile(filepath.Join(downloadsPath, "projects", "edit.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk) != 1024*1024 {
		t.Fatalf("file size changed after rejected put: got %d want %d", len(onDisk), 1024*1024)
	}
}

func TestResourcePutHandler_AllowsGrowthWithinQuota(t *testing.T) {
	setupPutQuotaTest(t)

	adminUser, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	ctx := &requestContext{User: &adminUser}

	twoMB := strings.Repeat("c", 2*1024*1024)
	req := httptest.NewRequest(http.MethodPut, "/api/resources?source=Downloads&path=/projects/edit.txt", strings.NewReader(twoMB))
	req.ContentLength = int64(len(twoMB))
	rec := httptest.NewRecorder()

	status, handlerErr := resourcePutHandler(rec, req, ctx)
	if status != http.StatusOK || handlerErr != nil {
		t.Fatalf("put failed: status=%d err=%v body=%s", status, handlerErr, rec.Body.String())
	}
}

// A failed in place write still changes the file, so quota has to count what was left there.
func TestResourcePutHandler_CountsPartialInPlaceWriteInQuota(t *testing.T) {
	downloadsPath := setupPutQuotaTest(t)
	originalChmod, originalCopy := chmodStagedPut, copyStagedPut
	chmodStagedPut = func(path string, _ os.FileMode) error {
		return &os.PathError{Op: "chmod", Path: path, Err: os.ErrPermission}
	}
	copyStagedPut = func(dst io.Writer, src io.Reader) (int64, error) {
		n, err := io.CopyN(dst, src, 3*1024*1024)
		if err != nil {
			return n, err
		}
		return n, errors.New("disk full")
	}
	t.Cleanup(func() { chmodStagedPut, copyStagedPut = originalChmod, originalCopy })
	admin, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	rows := state.ListFolderQuotasForSource(downloadsPath)
	if len(rows) != 1 {
		t.Fatalf("want one folder quota, got %d", len(rows))
	}
	before := state.FolderQuotaSnapshot(rows[0], "Downloads").UsedBytes

	body := strings.Repeat("c", 4*1024*1024)
	req := httptest.NewRequest(http.MethodPut, "/api/resources?source=Downloads&path=/projects/edit.txt", strings.NewReader(body))
	req.ContentLength = int64(len(body))
	status, _ := resourcePutHandler(httptest.NewRecorder(), req, &requestContext{User: &admin})
	if status != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", status)
	}
	info, err := os.Stat(filepath.Join(downloadsPath, "projects", "edit.txt"))
	if err != nil || info.Size() != 3*1024*1024 {
		t.Fatalf("unexpected partial file: %v err=%v", info, err)
	}
	after := state.FolderQuotaSnapshot(rows[0], "Downloads").UsedBytes
	if after-before != 2*1024*1024 {
		t.Fatalf("quota moved by %d, want %d", after-before, 2*1024*1024)
	}
}

// A successful in place save charges the size change once, whether the file grew or shrank.
func TestResourcePutHandler_CountsInPlaceSaveInQuota(t *testing.T) {
	downloadsPath := setupPutQuotaTest(t)
	original := chmodStagedPut
	chmodStagedPut = func(path string, _ os.FileMode) error {
		return &os.PathError{Op: "chmod", Path: path, Err: os.ErrPermission}
	}
	t.Cleanup(func() { chmodStagedPut = original })
	admin, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	rows := state.ListFolderQuotasForSource(downloadsPath)
	if len(rows) != 1 {
		t.Fatalf("want one folder quota, got %d", len(rows))
	}
	used := func() (int64, int64) {
		snapshot := state.FolderQuotaSnapshot(rows[0], "Downloads")
		return snapshot.UsedBytes, snapshot.ReservedBytes
	}
	size := int64(1024 * 1024)
	for _, next := range []int64{3 * 1024 * 1024, 2 * 1024 * 1024} {
		before, _ := used()
		body := strings.Repeat("c", int(next))
		req := httptest.NewRequest(http.MethodPut, "/api/resources?source=Downloads&path=/projects/edit.txt", strings.NewReader(body))
		req.ContentLength = next
		status, err := resourcePutHandler(httptest.NewRecorder(), req, &requestContext{User: &admin})
		if err != nil || status != http.StatusOK {
			t.Fatalf("put failed: status=%d err=%v", status, err)
		}
		after, reserved := used()
		if after-before != next-size || reserved != 0 {
			t.Fatalf("quota moved by %d (want %d), reserved=%d", after-before, next-size, reserved)
		}
		size = next
	}
}

func TestWebDAVPut_RejectsGrowthOverQuota(t *testing.T) {
	downloadsPath := setupPutQuotaTest(t)

	adminUser, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	settings.Config.Http.BaseURL = "/"

	sevenMB := strings.Repeat("d", 7*1024*1024)
	req := httptest.NewRequest(http.MethodPut, "/dav/Downloads/projects/edit.txt", strings.NewReader(sevenMB))
	req.ContentLength = int64(len(sevenMB))
	req.SetPathValue("source", "Downloads")
	req.SetPathValue("path", "/projects/edit.txt")

	rec := httptest.NewRecorder()
	status, handlerErr := webDAVHandler(rec, req, &requestContext{User: &adminUser})
	if handlerErr != nil {
		t.Fatalf("webdav handler error: %v", handlerErr)
	}
	if status == http.StatusOK && rec.Code == http.StatusCreated {
		t.Fatalf("expected put to fail, got status=%d code=%d", status, rec.Code)
	}

	onDisk, err := os.ReadFile(filepath.Join(downloadsPath, "projects", "edit.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk) != 1024*1024 {
		t.Fatalf("file size changed after rejected webdav put: got %d want %d", len(onDisk), 1024*1024)
	}
}

// A save that waited for another one has to be checked against the limit with the size the file has now.
func TestResourcePutHandler_InPlaceSaveRechecksQuotaUnderLock(t *testing.T) {
	downloadsPath := setupPutQuotaTest(t)
	admin, err := state.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(downloadsPath, "projects", "edit.txt")
	// Leaves 512 KiB of the 5 MiB quota once the other upload is reserved.
	rows := state.ListFolderQuotasForSource(downloadsPath)
	other := int64(5*1024*1024-512*1024) - state.FolderQuotaSnapshot(rows[0], "Downloads").UsedBytes
	original := chmodStagedPut
	chmodStagedPut = func(path string, _ os.FileMode) error {
		// Meanwhile the file shrinks and someone else takes most of the room that is left.
		if err := os.Truncate(dest, 0); err != nil {
			t.Error(err)
		}
		checks := state.BuildReserveChecks(&admin, "Downloads", downloadsPath, "/projects/other.bin", "", 0, other)
		if err := state.ReserveQuota("other", checks); err != nil {
			t.Error(err)
		}
		return &os.PathError{Op: "chmod", Path: path, Err: os.ErrPermission}
	}
	t.Cleanup(func() { chmodStagedPut = original; state.ReleaseQuota("other") })

	body := strings.Repeat("c", 1024*1024)
	req := httptest.NewRequest(http.MethodPut, "/api/resources?source=Downloads&path=/projects/edit.txt", strings.NewReader(body))
	req.ContentLength = int64(len(body))
	rec := httptest.NewRecorder()
	status, _ := resourcePutHandler(rec, req, &requestContext{User: &admin})
	if status != http.StatusInsufficientStorage && rec.Code != http.StatusInsufficientStorage {
		t.Fatalf("want 507, got status=%d code=%d", status, rec.Code)
	}
	if info, err := os.Stat(dest); err != nil || info.Size() != 0 {
		t.Fatalf("refused save must not write: %v err=%v", info, err)
	}
	if reserved := state.FolderQuotaSnapshot(rows[0], "Downloads").ReservedBytes; reserved != other {
		t.Fatalf("reserved=%d, want only the other upload", reserved)
	}
}
