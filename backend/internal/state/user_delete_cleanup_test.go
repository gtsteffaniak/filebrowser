package state

import (
	"database/sql"
	"strconv"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
)

func TestDeleteUserRemovesRelatedSQLAndCaches(t *testing.T) {
	openThemeTestDB(t)
	wireShareOwnerResolverForTest(t)

	user := createThemeTestUser(t, "delete-cleanup", false)
	if err := SetThemeLimit(user.ID, sql.NullInt64{Int64: 2, Valid: true}); err != nil {
		t.Fatal(err)
	}
	priv, err := CreatePrivateTheme(&user, ThemeWriteInput{Name: "Owned", Source: `body { color: red; }`})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := compiledCSS(priv.ID); err != nil {
		t.Fatal(err)
	}
	if err := sqlDb.SaveHashedToken("cleanup-token-hash", user.ID, false, 0); err != nil {
		t.Fatal(err)
	}
	gid, err := sqlDb.EnsureAccessGroup(access.AccessGroup{
		Name:        "cleanup-group",
		Origin:      access.OriginSystem,
		ExternalKey: "cleanup-group",
	})
	if err != nil {
		t.Fatal(err)
	}
	uid := access.PolicyUserID(user.ID)
	if err := sqlDb.UpsertAccessMembership(uid, gid, access.OriginSystem); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDb.DB().Exec(`INSERT INTO activity_log (created_at, user_id, event_type, status, success, details)
		VALUES (1, ?, 'login', 200, 1, '{}')`, uid); err != nil {
		t.Fatal(err)
	}
	const shareHash = "user-del-share-01"
	if err := CreateShare(&share.Share{
		ShareColumns: share.ShareColumns{Hash: shareHash},
		UserID:       user.ID,
		SourcePath:   "/src",
	}); err != nil {
		t.Fatal(err)
	}

	ownerID := user.ID
	themeID := priv.ID
	if err := DeleteUser(ownerID); err != nil {
		t.Fatal(err)
	}

	if _, err := GetUserByID(ownerID); err == nil {
		t.Fatal("user still in cache/DB")
	}
	if _, err := sqlDb.GetTheme(themeID); err == nil {
		t.Fatal("private theme row survived user delete")
	}
	if ov, err := sqlDb.GetThemeLimit(strconv.FormatUint(ownerID, 10)); err != nil || ov.Valid {
		t.Fatalf("theme limit override survived: err=%v valid=%v", err, ov.Valid)
	}
	if n, err := countHashedTokensForUser(ownerID); err != nil || n != 0 {
		t.Fatalf("hashed_tokens rows=%d err=%v", n, err)
	}
	if n, err := countAccessMemberships(uid); err != nil || n != 0 {
		t.Fatalf("access_memberships rows=%d err=%v", n, err)
	}
	if n, err := countActivityForUser(uid); err != nil || n != 0 {
		t.Fatalf("activity_log rows=%d err=%v", n, err)
	}
	if cached := themeRuntimeCache.get(themeID); cached != nil {
		t.Fatal("compiled theme cache entry survived delete")
	}
	if got := EffectiveThemeLimit(ownerID); got != themes.DefaultPrivateLimit {
		t.Fatalf("resident theme limit cache: %d", got)
	}
	if _, err := GetShareForManagement(shareHash); err != nil {
		t.Fatalf("share row should remain for disabled lookup: %v", err)
	}
}

func countHashedTokensForUser(userID uint64) (int, error) {
	var n int
	err := sqlDb.DB().QueryRow(`SELECT COUNT(*) FROM hashed_tokens WHERE user_id = ?`, strconv.FormatUint(userID, 10)).Scan(&n)
	return n, err
}

func countAccessMemberships(userID string) (int, error) {
	var n int
	err := sqlDb.DB().QueryRow(`SELECT COUNT(*) FROM access_memberships WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

func countActivityForUser(userID string) (int, error) {
	var n int
	err := sqlDb.DB().QueryRow(`SELECT COUNT(*) FROM activity_log WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}