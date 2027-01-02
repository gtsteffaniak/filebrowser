package state

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestThemeLimitDefaultChangeExplicitZeroAndRemoval(t *testing.T) {
	openThemeTestDB(t)
	if got := EffectiveThemeLimit(0); got != themes.DefaultPrivateLimit {
		t.Fatalf("default %d", got)
	}
	user := createThemeTestUser(t, "limit-user", false)
	if got := EffectiveThemeLimit(user.ID); got != themes.DefaultPrivateLimit {
		t.Fatalf("fallback %d", got)
	}
	if err := SetThemeLimit(user.ID, sql.NullInt64{Int64: 0, Valid: true}); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveThemeLimit(user.ID); got != 0 {
		t.Fatalf("explicit zero %d", got)
	}
	if err := setDefaultPrivateThemeLimit(7); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveThemeLimit(0); got != 7 {
		t.Fatalf("changed default %d", got)
	}
	if got := EffectiveThemeLimit(user.ID); got != 0 {
		t.Fatalf("override still zero, got %d", got)
	}
	if err := SetThemeLimit(user.ID, sql.NullInt64{}); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveThemeLimit(user.ID); got != 7 {
		t.Fatalf("after removal want default 7 got %d", got)
	}
}

func TestThemeLimitFailedWriteLeavesMemoryUnchanged(t *testing.T) {
	openThemeTestDB(t)
	user := createThemeTestUser(t, "limit-fail", false)
	if _, err := sqlDb.DB().Exec(`DROP TABLE theme_limits`); err != nil {
		t.Fatal(err)
	}
	before := EffectiveThemeLimit(user.ID)
	if err := SetThemeLimit(user.ID, sql.NullInt64{Int64: 1, Valid: true}); err == nil {
		t.Fatal("expected failed write")
	}
	if got := EffectiveThemeLimit(user.ID); got != before {
		t.Fatalf("memory changed after failed write: %d -> %d", before, got)
	}
}

func TestThemeSettingsMalformedValueFailsInit(t *testing.T) {
	t.Helper()
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	dbPath := filepath.Join(t.TempDir(), "filebrowser.sqlite")
	if _, err := Initialize(dbPath); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDb.DB().Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`, themes.SettingPrivateLimitDefault, `"nope"`); err != nil {
		t.Fatal(err)
	}
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Initialize(dbPath); err == nil {
		t.Fatal("expected malformed setting to fail init")
	}
	_ = Close()
}

func TestThemeSettingsCloseReopenDifferentDB(t *testing.T) {
	settings.Initialize("../../../_docker/src/noauth/backend/config.yaml")
	settings.Env.IsPlaywright = true
	db1 := filepath.Join(t.TempDir(), "one.sqlite")
	if _, err := Initialize(db1); err != nil {
		t.Fatal(err)
	}
	user := createThemeTestUser(t, "db-one", false)
	if err := SetThemeLimit(user.ID, sql.NullInt64{Int64: 2, Valid: true}); err != nil {
		t.Fatal(err)
	}
	uid := user.ID
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	db2 := filepath.Join(t.TempDir(), "two.sqlite")
	if _, err := Initialize(db2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })
	if got := EffectiveThemeLimit(uid); got != themes.DefaultPrivateLimit {
		t.Fatalf("second db should not keep first db override, got %d", got)
	}
}

func TestThemeResolutionDoesNotQuerySettings(t *testing.T) {
	openThemeTestDB(t)
	if _, err := sqlDb.DB().Exec(`DELETE FROM settings WHERE key IN (?, ?)`, themes.SettingNameMap, themes.SettingPrivateLimitDefault); err != nil {
		t.Fatal(err)
	}
	if got := NormalizeThemeRef("default"); got != themes.BundledDefaultID {
		t.Fatalf("name map from memory: %s", got)
	}
	if got := NormalizeThemeRef("alternative"); got != themes.BundledReduceCornersID {
		t.Fatalf("legacy alternative: %s", got)
	}
	if got := EffectiveThemeLimit(0); got != themes.DefaultPrivateLimit {
		t.Fatalf("quota from memory: %d", got)
	}
	for i := 0; i < 20; i++ {
		_ = NormalizeThemeRef("default")
		_ = EffectiveThemeLimit(0)
	}
}

func TestCreatePrivateThemeVsQuotaChange(t *testing.T) {
	openThemeTestDB(t)
	user := createThemeTestUser(t, "quota-race", false)
	if err := SetThemeLimit(user.ID, sql.NullInt64{Int64: 1, Valid: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := CreatePrivateTheme(&user, ThemeWriteInput{Name: "Only One", Source: `body { color: red; }`}); err != nil {
		t.Fatal(err)
	}
	var createErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, createErr = CreatePrivateTheme(&user, ThemeWriteInput{Name: "Second", Source: `body { color: blue; }`})
	}()
	go func() {
		defer wg.Done()
		_ = SetThemeLimit(user.ID, sql.NullInt64{Int64: 0, Valid: true})
	}()
	wg.Wait()
	used, err := sqlDb.CountPrivateThemes(strconv.FormatUint(user.ID, 10))
	if err != nil {
		t.Fatal(err)
	}
	limit := EffectiveThemeLimit(user.ID)
	if createErr == nil && used == 2 && limit == 0 {
		return
	}
	if createErr != nil && used == 1 {
		return
	}
	t.Fatalf("inconsistent quota race: createErr=%v used=%d limit=%d", createErr, used, limit)
}

func TestImportConfiguredThemesDoesNotDeadlock(t *testing.T) {
	openThemeTestDB(t)
	user := createThemeTestUser(t, "import-user", false)
	user.CustomTheme = "default"
	if err := UpdateUser(&user, "", "customTheme"); err != nil {
		t.Fatal(err)
	}
	cssPath := filepath.Join(t.TempDir(), "import.css")
	if err := os.WriteFile(cssPath, []byte("body { color: green; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := settings.Config.Frontend.Styling.CustomThemes
	settings.Config.Frontend.Styling.CustomThemes = map[string]settings.CustomTheme{
		"imported-green": {Description: "green", CSS: cssPath},
	}
	t.Cleanup(func() { settings.Config.Frontend.Styling.CustomThemes = prev })

	done := make(chan error, 1)
	go func() {
		_, err := ImportConfiguredThemes(false)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("import: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("themes import deadlocked")
	}
	got, err := GetUserByUsername(user.Username)
	if err != nil {
		t.Fatal(err)
	}
	if NormalizeThemeRef(got.CustomTheme) != themes.BundledDefaultID {
		t.Fatalf("migrated selection %q", got.CustomTheme)
	}
}

func TestImportDryRunHasNoSideEffects(t *testing.T) {
	openThemeTestDB(t)
	cssPath := filepath.Join(t.TempDir(), "import.css")
	if err := os.WriteFile(cssPath, []byte("body { color: green; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := settings.Config.Frontend.Styling.CustomThemes
	settings.Config.Frontend.Styling.CustomThemes = map[string]settings.CustomTheme{
		"dry-green": {CSS: cssPath},
	}
	t.Cleanup(func() { settings.Config.Frontend.Styling.CustomThemes = prev })
	before := CountStoredThemes()
	report, err := ImportConfiguredThemes(true)
	if err != nil {
		t.Fatal(err)
	}
	if !report.DryRun || len(report.Imported) == 0 {
		t.Fatalf("report %+v", report)
	}
	if CountStoredThemes() != before {
		t.Fatal("dry run persisted themes")
	}
}

func TestSelectionAndDeletionAreConsistent(t *testing.T) {
	openThemeTestDB(t)
	admin := createThemeTestUser(t, "sel-admin", true)
	priv, err := CreatePrivateTheme(&admin, ThemeWriteInput{Name: "Selectable", Source: `body { color: red; }`})
	if err != nil {
		t.Fatal(err)
	}
	sys, err := CopyThemeToSystem(&admin, priv.ID, "Shared system", priv.Revision)
	if err != nil {
		t.Fatal(err)
	}
	user := createThemeTestUser(t, "sel-user", false)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var updateErr, deleteErr error
	go func() {
		defer wg.Done()
		<-start
		user.CustomThemeID = sys.ID
		user.CustomTheme = ""
		updateErr = UpdateUser(&user, "", "customTheme")
	}()
	go func() {
		defer wg.Done()
		<-start
		deleteErr = DeleteTheme(&admin, sys.ID, sys.Revision)
	}()
	close(start)
	wg.Wait()

	_, getErr := sqlDb.GetTheme(sys.ID)
	stored, err := GetUserByUsername(user.Username)
	if err != nil {
		t.Fatal(err)
	}
	themeExists := getErr == nil
	if updateErr == nil && deleteErr == nil && !themeExists && stored.CustomThemeID == sys.ID {
		t.Fatal("dangling selection after successful pair")
	}
	if updateErr == nil && themeExists && stored.CustomThemeID != sys.ID {
		t.Fatalf("selection succeeded but stored customThemeId=%q", stored.CustomThemeID)
	}
	if deleteErr == nil && themeExists {
		t.Fatal("delete reported success but row remains")
	}
}

func TestCreateShareAcceptsOwnerPrivateTheme(t *testing.T) {
	openThemeTestDB(t)
	admin := createThemeTestUser(t, "share-admin", true)
	priv, err := CreatePrivateTheme(&admin, ThemeWriteInput{Name: "User private", Source: `body { color: red; }`})
	if err != nil {
		t.Fatal(err)
	}
	link := &share.Share{
		ShareColumns: share.ShareColumns{Hash: "sharepriv"},
		UserID:       admin.ID,
	}
	link.ShareThemeID = priv.ID
	if err := CreateShare(link); err != nil {
		t.Fatal(err)
	}
	got, err := GetShareForManagement("sharepriv")
	if err != nil {
		t.Fatal(err)
	}
	if got.ShareThemeID != priv.ID {
		t.Fatalf("shareThemeId=%q want %q", got.ShareThemeID, priv.ID)
	}
}

func TestCreateShareRejectsOtherUsersPrivateTheme(t *testing.T) {
	openThemeTestDB(t)
	owner := createThemeTestUser(t, "share-owner", true)
	other := createThemeTestUser(t, "share-other", true)
	priv, err := CreatePrivateTheme(&owner, ThemeWriteInput{Name: "Owner private", Source: `body { color: blue; }`})
	if err != nil {
		t.Fatal(err)
	}
	link := &share.Share{
		ShareColumns: share.ShareColumns{Hash: "shareother"},
		UserID:       other.ID,
	}
	link.ShareThemeID = priv.ID
	if err := CreateShare(link); err == nil {
		t.Fatal("expected other user's private theme rejected")
	}
}

func TestDeleteUserRemovesOwnedShare(t *testing.T) {
	openThemeTestDB(t)
	admin := createThemeTestUser(t, "share-owner", true)
	const hash = "share-owned-del"
	link := &share.Share{
		ShareColumns: share.ShareColumns{Hash: hash},
		UserID:       admin.ID,
		SourcePath:   "/src",
	}
	if err := CreateShare(link); err != nil {
		t.Fatal(err)
	}
	if err := DeleteUser(admin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := GetShareForManagement(hash); err == nil {
		t.Fatal("share should be deleted with owner")
	}
}

func TestCompiledCSSDoesNotPublishAfterOwnerDemotion(t *testing.T) {
	openThemeTestDB(t)
	owner := createThemeTestUser(t, "css-admin", true)
	theme, err := CreatePrivateTheme(&owner, ThemeWriteInput{Name: "Remote", Source: `.a { background: url("https://example.com/a.png") }`})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	resume := make(chan struct{})
	var once sync.Once
	compiledCSSTestHookAfterOwnerLookup = func() {
		once.Do(func() {
			close(started)
			<-resume
		})
	}
	t.Cleanup(func() { compiledCSSTestHookAfterOwnerLookup = nil })

	errCh := make(chan error, 1)
	var css string
	go func() {
		var compileErr error
		css, _, compileErr = compiledCSS(theme.ID)
		errCh <- compileErr
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("compile did not reach owner lookup")
	}
	owner.Permissions.Admin = false
	if err := UpdateUser(&owner, "", "permissions"); err != nil {
		t.Fatal(err)
	}
	close(resume)
	if compileErr := <-errCh; compileErr == nil {
		t.Fatalf("stale URL CSS served: %s", css)
	}
	if cached := themeRuntimeCache.get(theme.ID); cached != nil && cached.AllowURLs {
		t.Fatal("URL-enabled CSS remained cached after demotion")
	}
}

func TestCompiledCSSDoesNotPublishAfterDelete(t *testing.T) {
	openThemeTestDB(t)
	admin := createThemeTestUser(t, "css-del", true)
	priv, err := CreatePrivateTheme(&admin, ThemeWriteInput{Name: "Doomed", Source: `body { color: red; }`})
	if err != nil {
		t.Fatal(err)
	}
	sys, err := CopyThemeToSystem(&admin, priv.ID, "Doomed system", priv.Revision)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	resume := make(chan struct{})
	var once sync.Once
	compiledCSSTestHookAfterOwnerLookup = func() {
		once.Do(func() {
			close(started)
			<-resume
		})
	}
	t.Cleanup(func() { compiledCSSTestHookAfterOwnerLookup = nil })
	errCh := make(chan error, 1)
	go func() {
		_, _, e := compiledCSS(sys.ID)
		errCh <- e
	}()
	<-started
	if err := DeleteTheme(&admin, sys.ID, sys.Revision); err != nil {
		t.Fatal(err)
	}
	close(resume)
	if err := <-errCh; err == nil {
		if cached := themeRuntimeCache.get(sys.ID); cached != nil {
			t.Fatal("deleted theme CSS was cached")
		}
	}
}

func TestOverlappingUserDefaultsPatchesBothSurvive(t *testing.T) {
	openThemeTestDB(t)
	var err1, err2 error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		err1 = PatchUserDefaults([]byte(`{"listing":{"dateFormat":true}}`))
	}()
	go func() {
		defer wg.Done()
		err2 = PatchUserDefaults([]byte(`{"ui":{"locale":"de"}}`))
	}()
	wg.Wait()
	if err1 != nil || err2 != nil {
		t.Fatalf("patch errors %v %v", err1, err2)
	}
	got := GetUserDefaults()
	if !got.Listing.DateFormat || got.UI.Locale != "de" {
		t.Fatalf("lost disjoint patch: dateFormat=%v locale=%q", got.Listing.DateFormat, got.UI.Locale)
	}
}

func TestOverlappingShareDefaultsPatchesBothSurvive(t *testing.T) {
	openThemeTestDB(t)
	if err := PatchShareDefaults([]byte(`{"shareType":"view","allowCreate":false}`)); err != nil {
		t.Fatal(err)
	}
	var err1, err2 error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		err1 = PatchShareDefaults([]byte(`{"shareType":"upload"}`))
	}()
	go func() {
		defer wg.Done()
		err2 = PatchShareDefaults([]byte(`{"allowCreate":true}`))
	}()
	wg.Wait()
	if err1 != nil || err2 != nil {
		t.Fatalf("patch errors %v %v", err1, err2)
	}
	got := GetShareDefaults()
	if got.ShareType != "upload" || !got.AllowCreate {
		t.Fatalf("lost disjoint patch: shareType=%q allowCreate=%v", got.ShareType, got.AllowCreate)
	}
}

func TestCreateUserNormalizesLegacyTheme(t *testing.T) {
	openThemeTestDB(t)
	user := &users.User{FrontendUser: users.FrontendUser{Username: "legacy-theme"}}
	user.CustomTheme = "alternative"
	if err := CreateUserKeepingProfile(user, ""); err != nil {
		t.Fatal(err)
	}
	got, err := GetUserByUsername("legacy-theme")
	if err != nil {
		t.Fatal(err)
	}
	if got.CustomTheme != "alternative" || got.CustomThemeID != themes.BundledReduceCornersID {
		t.Fatalf("legacy alternative stored as customTheme=%q id=%q", got.CustomTheme, got.CustomThemeID)
	}
}

func TestUpdateUserNormalizesLegacyTheme(t *testing.T) {
	openThemeTestDB(t)
	user := createThemeTestUser(t, "legacy-update", false)
	user.CustomTheme = "alternative"
	if err := UpdateUser(&user, "", "customTheme"); err != nil {
		t.Fatal(err)
	}
	got, err := GetUserByUsername(user.Username)
	if err != nil {
		t.Fatal(err)
	}
	if got.CustomTheme != "alternative" || got.CustomThemeID != themes.BundledReduceCornersID {
		t.Fatalf("legacy alternative stored as customTheme=%q id=%q", got.CustomTheme, got.CustomThemeID)
	}
}

func TestUserDeleteClearsThemeLimitOverride(t *testing.T) {
	openThemeTestDB(t)
	user := createThemeTestUser(t, "limit-del", false)
	if err := SetThemeLimit(user.ID, sql.NullInt64{Int64: 3, Valid: true}); err != nil {
		t.Fatal(err)
	}
	uid := user.ID
	if err := DeleteUser(uid); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveThemeLimit(uid); got != themes.DefaultPrivateLimit {
		t.Fatalf("override survived delete: %d", got)
	}
}

func createThemeTestUser(t *testing.T, name string, admin bool) users.User {
	t.Helper()
	u := &users.User{FrontendUser: users.FrontendUser{Username: name}}
	u.Permissions.Admin = admin
	if err := CreateUser(u, ""); err != nil {
		t.Fatal(err)
	}
	got, err := GetUserByUsername(name)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
