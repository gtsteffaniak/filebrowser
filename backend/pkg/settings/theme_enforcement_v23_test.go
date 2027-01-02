package settings

import (
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
)

func TestSanitizeUserDefaultsEnforcementV23_migratesLegacyFlag(t *testing.T) {
	e := UserDefaultsEnforcement{
		UI: UserDefaultsUIEnforcement{CustomTheme: true},
	}
	got := SanitizeUserDefaultsEnforcementV23(e)
	if got.UI.CustomTheme {
		t.Fatal("expected legacy customTheme flag cleared")
	}
	if !got.UI.CustomThemeID {
		t.Fatal("expected customThemeId enforcement")
	}
	paths := EnforcedPathSet(got)
	if _, ok := paths["ui.customTheme"]; ok {
		t.Fatal("ui.customTheme must not be enforced in v2.3")
	}
	if _, ok := paths["ui.customThemeId"]; !ok {
		t.Fatal("expected ui.customThemeId in enforced paths")
	}
}

func TestValidateUserAgainstEnforcedDefaults_customThemeIdOnly(t *testing.T) {
	defaults := UserDefaults{
		UI: UserDefaultsUI{
			CustomTheme:   "alternative",
			CustomThemeID: themes.BundledDefaultID,
		},
	}
	enforced := UserDefaultsEnforcement{
		UI: UserDefaultsUIEnforcement{CustomThemeID: true},
	}
	u := &users.User{
		FrontendUser: users.FrontendUser{
			Username: "demo",
			NonAdminEditable: users.NonAdminEditable{
				CustomThemeID: themes.BundledDefaultID,
			},
		},
	}
	if err := ValidateUserAgainstEnforcedDefaults(u, defaults, enforced); err != nil {
		t.Fatalf("matching customThemeId should pass: %v", err)
	}
	u.CustomThemeID = themes.BundledReduceCornersID
	if err := ValidateUserAgainstEnforcedDefaults(u, defaults, enforced); err == nil {
		t.Fatal("expected mismatch when customThemeId differs")
	}
}