package state

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	themecss "github.com/gtsteffaniak/filebrowser/backend/internal/themes/css"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type ThemeImportReport struct {
	DryRun   bool     `json:"dryRun"`
	Imported []string `json:"imported"`
	Skipped  []string `json:"skipped"`
	Errors   []string `json:"errors"`
}

func ImportConfiguredThemes(dryRun bool) (ThemeImportReport, error) {
	report := ThemeImportReport{DryRun: dryRun}
	configured := settings.Config.Frontend.Styling.CustomThemes
	if len(configured) == 0 {
		report.Skipped = append(report.Skipped, "no frontend.styling.customThemes entries")
		return report, nil
	}
	nameMap := loadNameMap()
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	for name, theme := range configured {
		key := themes.NameKey(name)
		if name == themes.LegacyNameDefault && theme.CSS == "" {
			nameMap[name] = themes.BundledDefaultID
			nameMap[key] = themes.BundledDefaultID
			report.Skipped = append(report.Skipped, fmt.Sprintf("%s: mapped to bundled default", name))
			continue
		}
		if (name == themes.LegacyNameAlternative || strings.EqualFold(theme.CSS, "reduce-rounded-corners.css")) &&
			(theme.CSS == "" || strings.EqualFold(theme.CSS, "reduce-rounded-corners.css")) {
			nameMap[name] = themes.BundledReduceCornersID
			nameMap[key] = themes.BundledReduceCornersID
			report.Skipped = append(report.Skipped, fmt.Sprintf("%s: mapped to bundled reduce-corners", name))
			continue
		}
		if theme.CSS == "" {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: empty css path", name))
			continue
		}
		content, err := os.ReadFile(theme.CSS)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: cannot read %s: %v", name, theme.CSS, err))
			continue
		}
		if len(content) > 128*1024 {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: file too large (%d bytes)", name, len(content)))
			continue
		}
		if len(content) > themecss.MaxSourceBytes {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %d bytes is between 120 KiB subset cap and 128 KiB legacy cap; convert manually", name, len(content)))
			continue
		}
		if _, compileErr := themecss.Compile(string(content)); compileErr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: unsupported CSS: %v (file left intact)", name, compileErr))
			continue
		}
		display := name
		if theme.Description != "" {
			display = name
		}
		_, nameKey, err := themes.ValidateName(display)
		if err != nil {
			// configured names like "default" are reserved; use "Imported {name}"
			display = "Imported " + name
			_, nameKey, err = themes.ValidateName(display)
			if err != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: invalid name: %v", name, err))
				continue
			}
		}
		exists, err := sqlDb.ThemeExistsByNameKey(themes.ScopeSystem, nameKey, "", "")
		if err != nil {
			report.Errors = append(report.Errors, err.Error())
			continue
		}
		if exists {
			if id := existingSystemIDByKey(nameKey); id != "" {
				nameMap[name] = id
				nameMap[key] = id
			}
			report.Skipped = append(report.Skipped, fmt.Sprintf("%s: already imported", name))
			continue
		}
		blob, err := themes.GzipSource(content)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: compress: %v", name, err))
			continue
		}
		if dryRun {
			report.Imported = append(report.Imported, fmt.Sprintf("%s -> new system theme %q (%d bytes)", name, display, len(content)))
			continue
		}
		if chargeErr := chargeBudget(int64(len(blob))); chargeErr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: budget: %v", name, chargeErr))
			continue
		}
		now := time.Now().Unix()
		id := newThemeID()
		tx, err := sqlDb.BeginTx()
		if err != nil {
			_ = addBudget(-int64(len(blob)))
			report.Errors = append(report.Errors, err.Error())
			continue
		}
		row := &sqldb.ThemeRow{
			ID: id, Scope: themes.ScopeSystem, Name: display, NameKey: nameKey,
			Revision: 1, Codec: themes.CodecGzip, RawBytes: int64(len(content)),
			CSSBlob: blob, PolicyVersion: themecss.PolicyVersion, CreatedAt: now, UpdatedAt: now,
		}
		if err := sqlDb.InsertThemeTx(tx, row); err != nil {
			_ = tx.Rollback()
			_ = addBudget(-int64(len(blob)))
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		if err := tx.Commit(); err != nil {
			_ = addBudget(-int64(len(blob)))
			report.Errors = append(report.Errors, err.Error())
			continue
		}
		nameMap[name] = id
		nameMap[key] = id
		report.Imported = append(report.Imported, fmt.Sprintf("%s -> %s", name, id))
	}
	if !dryRun {
		if err := sqlDb.SaveSetting(themes.SettingNameMap, nameMap); err != nil {
			return report, err
		}
		if err := migrateStoredThemeRefs(nameMap); err != nil {
			return report, err
		}
		_ = sqlDb.SaveSetting(themes.SettingImportMarker, true)
	}
	return report, nil
}

func loadNameMap() map[string]string {
	out := map[string]string{
		themes.LegacyNameDefault:     themes.BundledDefaultID,
		themes.LegacyNameAlternative: themes.BundledReduceCornersID,
	}
	raw, err := sqlDb.GetSetting(themes.SettingNameMap)
	if err != nil {
		return out
	}
	var m map[string]string
	if json.Unmarshal(raw, &m) == nil {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func existingSystemIDByKey(nameKey string) string {
	rows, err := sqlDb.ListThemeMeta(themes.ScopeSystem, "", "", 200, 0)
	if err != nil {
		return ""
	}
	for _, r := range rows {
		if r.NameKey == nameKey {
			return r.ID
		}
	}
	return ""
}

func migrateStoredThemeRefs(nameMap map[string]string) error {
	usersList, err := GetAllUsers()
	if err != nil {
		return err
	}
	for i := range usersList {
		u := &usersList[i]
		mapped := mapRef(u.CustomTheme, nameMap)
		if mapped == u.CustomTheme {
			continue
		}
		u.CustomTheme = mapped
		if err := UpdateUser(u, "", "customTheme"); err != nil {
			return fmt.Errorf("migrate user %s theme: %w", u.Username, err)
		}
	}
	defaults := GetUserDefaults()
	mapped := mapRef(defaults.UI.CustomTheme, nameMap)
	if mapped != defaults.UI.CustomTheme {
		patch, err := json.Marshal(map[string]any{"ui": map[string]string{"customTheme": mapped}})
		if err != nil {
			return err
		}
		if err := PatchUserDefaults(patch); err != nil {
			return err
		}
	}
	sharesMux.RLock()
	hashes := make([]string, 0, len(sharesByHash))
	for h := range sharesByHash {
		hashes = append(hashes, h)
	}
	sharesMux.RUnlock()
	for _, hash := range hashes {
		if err := UpdateShare(hash, func(link *share.Share) error {
			mapped := mapRef(link.ShareTheme, nameMap)
			if mapped != link.ShareTheme {
				link.ShareTheme = mapped
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func mapRef(ref string, nameMap map[string]string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || themes.IsThemeID(ref) {
		return ref
	}
	if id, ok := nameMap[ref]; ok {
		return id
	}
	if id, ok := nameMap[themes.NameKey(ref)]; ok {
		return id
	}
	return ""
}
