package state

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	themecss "github.com/gtsteffaniak/filebrowser/backend/internal/themes/css"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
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
	if dryRun {
		nameMap := copyNameMap()
		fingerprints := loadThemeImportFingerprints()
		return importConfiguredThemes(configured, nameMap, fingerprints, true)
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	nameMap := copyNameMap()
	fingerprints := loadThemeImportFingerprints()
	report, err := importConfiguredThemes(configured, nameMap, fingerprints, false)
	if err != nil {
		return report, err
	}
	if err := sqlDb.SaveSetting(themes.SettingNameMap, nameMap); err != nil {
		return report, err
	}
	if err := saveThemeImportFingerprints(fingerprints); err != nil {
		return report, err
	}
	publishNameMap(nameMap)
	_ = sqlDb.SaveSetting(themes.SettingImportMarker, true)
	return report, nil
}

func autoImportConfiguredThemesAtStartup() error {
	configured := settings.Config.Frontend.Styling.CustomThemes
	if len(configured) == 0 {
		return nil
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	nameMap := copyNameMap()
	fingerprints := loadThemeImportFingerprints()
	report, err := importConfiguredThemes(configured, nameMap, fingerprints, false)
	for _, msg := range report.Errors {
		logger.Warning(msg)
	}
	for _, msg := range report.Imported {
		logger.Infof("theme import: %s", msg)
	}
	if err != nil {
		return err
	}
	if err := sqlDb.SaveSetting(themes.SettingNameMap, nameMap); err != nil {
		return err
	}
	if err := saveThemeImportFingerprints(fingerprints); err != nil {
		return err
	}
	publishNameMap(nameMap)
	_ = sqlDb.SaveSetting(themes.SettingImportMarker, true)
	return nil
}

func importConfiguredThemes(configured map[string]settings.CustomTheme, nameMap map[string]string, fingerprints map[string]string, dryRun bool) (ThemeImportReport, error) {
	report := ThemeImportReport{DryRun: dryRun}
	if nameMap == nil {
		nameMap = map[string]string{}
	}
	if fingerprints == nil {
		fingerprints = map[string]string{}
	}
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
			msg := fmt.Sprintf("configured theme %q skipped: empty css path", name)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		content, err := os.ReadFile(theme.CSS)
		if err != nil {
			msg := fmt.Sprintf("configured theme %q skipped: cannot read %s: %v", name, theme.CSS, err)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		fp := themeSourceFingerprint(content)
		if prev := fingerprints[name]; prev != "" && prev == fp {
			if id := existingSystemIDByKey(themes.NameKey(name)); id != "" {
				nameMap[name] = id
				nameMap[key] = id
			} else if id := nameMap[name]; id != "" {
				nameMap[key] = id
			}
			report.Skipped = append(report.Skipped, fmt.Sprintf("%s: unchanged", name))
			continue
		}
		if len(content) > 128*1024 {
			msg := fmt.Sprintf("configured theme %q skipped: file too large (%d bytes)", name, len(content))
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		if len(content) > themecss.MaxSourceBytes {
			msg := fmt.Sprintf("configured theme %q skipped: %d bytes exceeds subset cap", name, len(content))
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		if _, compileErr := themecss.Compile(string(content), themecss.Options{AllowURLs: true}); compileErr != nil {
			msg := fmt.Sprintf("configured theme %q skipped: unsupported CSS: %v", name, compileErr)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		display := name
		_, nameKey, err := themes.ValidateName(display)
		if err != nil {
			display = "Imported " + name
			_, nameKey, err = themes.ValidateName(display)
			if err != nil {
				msg := fmt.Sprintf("configured theme %q skipped: invalid name: %v", name, err)
				logger.Warning(msg)
				report.Errors = append(report.Errors, msg)
				continue
			}
		}
		existingID := existingSystemIDByKey(nameKey)
		if existingID != "" {
			if dryRun {
				if prev := fingerprints[name]; prev != "" && prev != fp {
					report.Imported = append(report.Imported, fmt.Sprintf("%s: would update %s", name, existingID))
				} else {
					report.Skipped = append(report.Skipped, fmt.Sprintf("%s: already imported", name))
				}
				nameMap[name] = existingID
				nameMap[key] = existingID
				fingerprints[name] = fp
				continue
			}
			if err := updateImportedSystemTheme(existingID, display, name, nameKey, content); err != nil {
				msg := fmt.Sprintf("configured theme %q skipped: update %s: %v", name, existingID, err)
				logger.Warning(msg)
				report.Errors = append(report.Errors, msg)
				continue
			}
			nameMap[name] = existingID
			nameMap[key] = existingID
			fingerprints[name] = fp
			report.Imported = append(report.Imported, fmt.Sprintf("%s: updated %s", name, existingID))
			continue
		}
		blob, err := themes.GzipSource(content)
		if err != nil {
			msg := fmt.Sprintf("configured theme %q skipped: compress: %v", name, err)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		if dryRun {
			report.Imported = append(report.Imported, fmt.Sprintf("%s -> new system theme %q (%d bytes)", name, display, len(content)))
			fingerprints[name] = fp
			continue
		}
		now := time.Now().Unix()
		id := newThemeID()
		tx, err := sqlDb.BeginTx()
		if err != nil {
			msg := fmt.Sprintf("configured theme %q skipped: %v", name, err)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		if chargeErr := checkBudgetTx(tx, int64(len(blob))); chargeErr != nil {
			_ = tx.Rollback()
			msg := fmt.Sprintf("configured theme %q skipped: budget: %v", name, chargeErr)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		row := &sqldb.ThemeRow{
			ID: id, Scope: themes.ScopeSystem, Name: display, NameKey: nameKey,
			LegacyConfigName: sql.NullString{String: name, Valid: true},
			Revision: 1, Codec: themes.CodecGzip, RawBytes: int64(len(content)),
			CSSBlob: blob, PolicyVersion: themecss.PolicyVersion, CreatedAt: now, UpdatedAt: now,
		}
		if err := sqlDb.InsertThemeTx(tx, row); err != nil {
			_ = tx.Rollback()
			msg := fmt.Sprintf("configured theme %q skipped: %v", name, err)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		if err := tx.Commit(); err != nil {
			msg := fmt.Sprintf("configured theme %q skipped: %v", name, err)
			logger.Warning(msg)
			report.Errors = append(report.Errors, msg)
			continue
		}
		nameMap[name] = id
		nameMap[key] = id
		fingerprints[name] = fp
		report.Imported = append(report.Imported, fmt.Sprintf("%s -> %s", name, id))
	}
	return report, nil
}

func updateImportedSystemTheme(id, display, configName, nameKey string, content []byte) error {
	blob, err := themes.GzipSource(content)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	tx, err := sqlDb.BeginTx()
	if err != nil {
		return err
	}
	existing, err := sqlDb.GetThemeTx(tx, id)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	oldSize := int64(len(existing.CSSBlob))
	delta := int64(len(blob)) - oldSize
	if delta > 0 {
		if chargeErr := checkBudgetTx(tx, delta); chargeErr != nil {
			_ = tx.Rollback()
			return chargeErr
		}
	}
	existing.Name = display
	existing.NameKey = nameKey
	existing.LegacyConfigName = sql.NullString{String: configName, Valid: true}
	existing.Revision++
	existing.RawBytes = int64(len(content))
	existing.CSSBlob = blob
	existing.PolicyVersion = themecss.PolicyVersion
	existing.UpdatedAt = now
	if err := sqlDb.UpdateThemeTx(tx, existing, existing.Revision-1); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func themeSourceFingerprint(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func loadThemeImportFingerprints() map[string]string {
	out := map[string]string{}
	raw, err := sqlDb.GetSetting(themes.SettingConfigImportFingerprints)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func saveThemeImportFingerprints(m map[string]string) error {
	if m == nil {
		m = map[string]string{}
	}
	return sqlDb.SaveSetting(themes.SettingConfigImportFingerprints, m)
}

func existingSystemIDByKey(nameKey string) string {
	id, err := sqlDb.GetSystemThemeIDByNameKey(nameKey)
	if err != nil {
		return ""
	}
	return id
}