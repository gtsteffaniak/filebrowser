package state

import (
	"database/sql"
	"errors"
	"strconv"
	"testing"

	liberrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
)

func TestDeleteUserRemovesRelatedSQLAndCaches(t *testing.T) {
	openThemeTestDB(t)
	wireShareOwnerResolverForTest(t)

	user := createThemeTestUser(t, "delete-cleanup", false)
	other := createThemeTestUser(t, "delete-keeper", false)
	if err := SetThemeLimit(user.ID, sql.NullInt64{Int64: 2, Valid: true}); err != nil {
		t.Fatal(err)
	}
	priv, err := CreatePrivateTheme(&user, ThemeWriteInput{Name: "Owned", Source: `body { color: red; }`})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, cssErr := compiledCSS(priv.ID); cssErr != nil {
		t.Fatal(cssErr)
	}
	if tokenErr := sqlDb.SaveHashedToken("cleanup-token-hash", user.ID, false, 0); tokenErr != nil {
		t.Fatal(tokenErr)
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
	if _, err := sqlDb.DB().Exec(`INSERT INTO access_policy_audit (created_at, revision, actor_user_id, action, details)
		VALUES (1, 1, ?, 'policy_patch', '{}')`, uid); err != nil {
		t.Fatal(err)
	}
	const shareHash = "user-del-share-01"
	const otherShareHash = "other-user-share-01"
	if err := CreateShare(&share.Share{
		ShareColumns:  share.ShareColumns{Hash: shareHash},
		UserID:        user.ID,
		SourcePath:    "/src",
		ShareSettings: share.ShareSettings{QuotaLimitBytes: 1000},
	}); err != nil {
		t.Fatal(err)
	}
	if err := CreateShare(&share.Share{
		ShareColumns: share.ShareColumns{Hash: otherShareHash},
		UserID:       other.ID,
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
	if n, err := countActivityForUser(uid); err != nil || n != 1 {
		t.Fatalf("activity_log should keep audit row, rows=%d err=%v", n, err)
	}
	if n, err := countPolicyAuditForActor(uid); err != nil || n != 1 {
		t.Fatalf("access_policy_audit should keep audit row, rows=%d err=%v", n, err)
	}
	if cached := themeRuntimeCache.get(themeID); cached != nil {
		t.Fatal("compiled theme cache entry survived delete")
	}
	if got := EffectiveThemeLimit(ownerID); got != themes.DefaultPrivateLimit {
		t.Fatalf("resident theme limit cache: %d", got)
	}
	if _, err := GetShareForManagement(shareHash); err == nil {
		t.Fatal("owned share row should be deleted")
	}
	if _, err := GetShare(shareHash); err == nil || (!errors.Is(err, liberrors.ErrShareNotFound) && err.Error() != "share not found") {
		t.Fatalf("owned share cache: %v", err)
	}
	if n, err := countShareRows(shareHash); err != nil || n != 0 {
		t.Fatalf("shares row for deleted owner: %d err=%v", n, err)
	}
	if n, err := countQuotaCounter(quota.ShareQuotaID(shareHash)); err != nil || n != 0 {
		t.Fatalf("share quota counter: %d err=%v", n, err)
	}
	if _, err := GetShareForManagement(otherShareHash); err != nil {
		t.Fatalf("other user's share should remain: %v", err)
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

func countPolicyAuditForActor(actorUserID string) (int, error) {
	var n int
	err := sqlDb.DB().QueryRow(`SELECT COUNT(*) FROM access_policy_audit WHERE actor_user_id = ?`, actorUserID).Scan(&n)
	return n, err
}

func countShareRows(hash string) (int, error) {
	var n int
	err := sqlDb.DB().QueryRow(`SELECT COUNT(*) FROM shares WHERE hash = ?`, hash).Scan(&n)
	return n, err
}

func countQuotaCounter(quotaID string) (int, error) {
	var n int
	err := sqlDb.DB().QueryRow(`SELECT COUNT(*) FROM quota_counters WHERE quota_id = ?`, quotaID).Scan(&n)
	return n, err
}