package themes

const (
	IDPrefix = "thm_"

	BundledDefaultID       = "thm_bundled_default"
	BundledReduceCornersID = "thm_bundled_reduce_corners"

	LegacyNameDefault     = "default"
	LegacyNameAlternative = "alternative"

	ScopePrivate = "private"
	ScopeSystem  = "system"

	CodecGzip = "gzip"

	SettingPrivateLimitDefault = "themes.privateLimitDefault"
	SettingAggregateBudget     = "themes.aggregateBudgetBytes"
	SettingNameMap             = "themes.legacyNameMap"
	SettingImportMarker           = "themes.importCompleted"
	SettingConfigImportFingerprints = "themes.configImportFingerprints"

	DefaultPrivateLimit   = 5
	DefaultAggregateBudget = 64 * 1024 * 1024
	CacheIdleSeconds       = 15 * 60
	CacheMaxBytes          = 16 * 1024 * 1024
)

func IsThemeID(s string) bool {
	return len(s) >= 4 && s[:4] == IDPrefix
}

func IsBundledID(id string) bool {
	return id == BundledDefaultID || id == BundledReduceCornersID
}
