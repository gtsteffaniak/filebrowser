package settings

// retiredUserDefaultsEnforcementPaths are legacy v2.2.x paths that v2.3 must not enforce.
var retiredUserDefaultsEnforcementPaths = map[string]struct{}{
	"ui.customTheme": {},
}

// SanitizeUserDefaultsThemeV23 clears legacy theme name fields from the effective defaults template.
// v2.3 uses ui.customThemeId only; legacy names in stored JSON are ignored at runtime.
func SanitizeUserDefaultsThemeV23(d UserDefaults) UserDefaults {
	d.UI.CustomTheme = ""
	return d
}

// SanitizeUserDefaultsEnforcementV23 maps legacy ui.customTheme enforcement to ui.customThemeId.
func SanitizeUserDefaultsEnforcementV23(e UserDefaultsEnforcement) UserDefaultsEnforcement {
	if e.UI.CustomTheme {
		e.UI.CustomThemeID = true
		e.UI.CustomTheme = false
	}
	return e
}

func isRetiredEnforcementPath(path string) bool {
	_, ok := retiredUserDefaultsEnforcementPaths[path]
	return ok
}