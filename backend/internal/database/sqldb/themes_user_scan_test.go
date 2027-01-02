package sqldb

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
)

func TestCustomThemeIDFromUserDataJSON_readsProfile(t *testing.T) {
	profile, err := json.Marshal(map[string]any{
		"ui": map[string]any{"customThemeId": themes.BundledReduceCornersID},
	})
	if err != nil {
		t.Fatal(err)
	}
	userData, err := json.Marshal(UserData{Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	got := customThemeIDFromUserDataJSON(userData)
	if got != themes.BundledReduceCornersID {
		t.Fatalf("got %q want %q", got, themes.BundledReduceCornersID)
	}
}

func TestCustomThemeIDFromUserDataJSON_ignoresLegacyTopLevel(t *testing.T) {
	raw, err := json.Marshal(map[string]string{"customThemeId": themes.BundledDefaultID})
	if err != nil {
		t.Fatal(err)
	}
	if id := customThemeIDFromUserDataJSON(raw); id != "" {
		t.Fatalf("top-level customThemeId should be ignored, got %q", id)
	}
}

func TestListUserCustomThemeIDs_fromProfile(t *testing.T) {
	store, _, err := NewSQLStore(filepath.Join(t.TempDir(), "theme-scan.db"))
	if err != nil {
		t.Fatal(err)
	}
	profile, _ := json.Marshal(map[string]any{
		"ui": map[string]any{"customThemeId": "thm_private_abc"},
	})
	userData, _ := json.Marshal(UserData{
		Profile: profile,
	})
	_, err = store.DB().Exec(
		`INSERT INTO users (username, user_id, user_data) VALUES (?, ?, ?)`,
		"theme-scan", "42", userData,
	)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := store.ListUserCustomThemeIDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "thm_private_abc" {
		t.Fatalf("ListUserCustomThemeIDs = %v", ids)
	}
}