package state

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
	"github.com/gtsteffaniak/filebrowser/backend/internal/themes/bundled"
	themecss "github.com/gtsteffaniak/filebrowser/backend/internal/themes/css"
	"github.com/gtsteffaniak/go-logger/logger"
)

type compiledTheme struct {
	ID            string
	Revision      int64
	PolicyVersion int
	Scope         string
	OwnerID       string
	Bundled       bool
	Name          string
	CSS           string
	AllowURLs     bool
	loadedAt      time.Time
	bytes         int
}

type themeCache struct {
	mu      sync.Mutex
	gen     uint64
	entries map[string]*compiledTheme
	bytes   int
}

var (
	themeRuntimeCache = &themeCache{entries: map[string]*compiledTheme{}}
	// themeWriteMu serializes theme mutations and reference-changing operations
	// (create/update/delete themes, quota writes, user/share/default theme
	// selections). Acquire it before usersMux, sharesMux, userDefaultsMu, or
	// shareDefaultsMu. Go mutexes are not reentrant: public methods that take
	// this lock must not call other public lock-taking methods.
	themeWriteMu sync.Mutex

	// compiledCSSTestHookAfterOwnerLookup is a test hook run after owner
	// permission lookup and before compile/publish.
	compiledCSSTestHookAfterOwnerLookup func()
)

func InitThemes() error {
	if sqlDb == nil {
		return fmt.Errorf("sqlDb not initialized")
	}
	defaultLimit, budget, nameMap, err := seedThemeSettings()
	if err != nil {
		return err
	}
	if err = seedBundledThemes(); err != nil {
		return err
	}
	if err = autoImportConfiguredThemesAtStartup(); err != nil {
		return err
	}
	nameMap, err = seedNameMapSetting()
	if err != nil {
		return err
	}
	var overrides map[uint64]int
	overrides, err = loadUserThemeLimitOverrides()
	if err != nil {
		return err
	}
	publishThemeSettings(defaultLimit, budget, nameMap, overrides)
	themeRuntimeCache.clear()
	return nil
}

func seedThemeSettings() (int, int64, map[string]string, error) {
	defaultLimit, err := seedIntSetting(themes.SettingPrivateLimitDefault, themes.DefaultPrivateLimit)
	if err != nil {
		return 0, 0, nil, err
	}
	budget, err := seedInt64Setting(themes.SettingAggregateBudget, int64(themes.DefaultAggregateBudget))
	if err != nil {
		return 0, 0, nil, err
	}
	nameMap, err := seedNameMapSetting()
	if err != nil {
		return 0, 0, nil, err
	}
	return defaultLimit, budget, nameMap, nil
}

func seedIntSetting(key string, seed int) (int, error) {
	raw, err := sqlDb.GetSetting(key)
	if errors.Is(err, sqldb.ErrSettingNotFound) {
		if saveErr := sqlDb.SaveSetting(key, seed); saveErr != nil {
			return 0, saveErr
		}
		return seed, nil
	}
	if err != nil {
		return 0, err
	}
	return unmarshalIntSetting(raw, key)
}

func seedInt64Setting(key string, seed int64) (int64, error) {
	raw, err := sqlDb.GetSetting(key)
	if errors.Is(err, sqldb.ErrSettingNotFound) {
		if saveErr := sqlDb.SaveSetting(key, seed); saveErr != nil {
			return 0, saveErr
		}
		return seed, nil
	}
	if err != nil {
		return 0, err
	}
	return unmarshalInt64Setting(raw, key)
}

func seedNameMapSetting() (map[string]string, error) {
	raw, err := sqlDb.GetSetting(themes.SettingNameMap)
	if errors.Is(err, sqldb.ErrSettingNotFound) {
		seed := defaultNameMap()
		if saveErr := sqlDb.SaveSetting(themes.SettingNameMap, seed); saveErr != nil {
			return nil, saveErr
		}
		return copyStringMap(seed), nil
	}
	if err != nil {
		return nil, err
	}
	return unmarshalNameMapSetting(raw)
}

func seedBundledThemes() error {
	now := time.Now().Unix()
	if err := upsertBundled(themes.BundledDefaultID, "Default", bundled.DefaultSource, now); err != nil {
		return err
	}
	return upsertBundled(themes.BundledReduceCornersID, "Reduce rounded corners", bundled.ReduceRoundedCornersCSS, now)
}

func upsertBundled(id, name, source string, now int64) error {
	blob, err := themes.GzipSource([]byte(source))
	if err != nil {
		return err
	}
	existing, err := sqlDb.GetTheme(id)
	if err == nil {
		old, decErr := themes.GunzipSource(existing.CSSBlob)
		if decErr == nil && string(old) == source {
			return nil
		}
		tx, txErr := sqlDb.BeginTx()
		if txErr != nil {
			return txErr
		}
		defer func() { _ = tx.Rollback() }()
		existing.Name = name
		existing.NameKey = themes.NameKey(name)
		existing.Revision++
		existing.RawBytes = int64(len(source))
		existing.CSSBlob = blob
		existing.PolicyVersion = themecss.PolicyVersion
		existing.UpdatedAt = now
		if updateErr := sqlDb.UpdateThemeTx(tx, existing, existing.Revision-1); updateErr != nil {
			return updateErr
		}
		return tx.Commit()
	}
	if err != themes.ErrNotFound {
		return err
	}
	tx, txErr := sqlDb.BeginTx()
	if txErr != nil {
		return txErr
	}
	defer func() { _ = tx.Rollback() }()
	row := &sqldb.ThemeRow{
		ID:            id,
		Scope:         themes.ScopeSystem,
		Bundled:       true,
		Name:          name,
		NameKey:       themes.NameKey(name),
		Revision:      1,
		Codec:         themes.CodecGzip,
		RawBytes:      int64(len(source)),
		CSSBlob:       blob,
		PolicyVersion: themecss.PolicyVersion,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := sqlDb.InsertThemeTx(tx, row); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *themeCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.entries = map[string]*compiledTheme{}
	c.bytes = 0
}

func (c *themeCache) get(id string) *compiledTheme {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[id]
	if !ok {
		return nil
	}
	if time.Since(e.loadedAt) > time.Duration(themes.CacheIdleSeconds)*time.Second {
		c.bytes -= e.bytes
		delete(c.entries, id)
		return nil
	}
	e.loadedAt = time.Now()
	return e
}

func (c *themeCache) generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

func (c *themeCache) putIfGeneration(gen uint64, e *compiledTheme) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen {
		return false
	}
	if old, ok := c.entries[e.ID]; ok {
		c.bytes -= old.bytes
	}
	for c.bytes+e.bytes > themes.CacheMaxBytes && len(c.entries) > 0 {
		var oldestID string
		var oldest time.Time
		for id, ent := range c.entries {
			if oldestID == "" || ent.loadedAt.Before(oldest) {
				oldestID = id
				oldest = ent.loadedAt
			}
		}
		if oldestID == "" {
			break
		}
		c.bytes -= c.entries[oldestID].bytes
		delete(c.entries, oldestID)
	}
	e.loadedAt = time.Now()
	c.entries[e.ID] = e
	c.bytes += e.bytes
	return true
}

func (c *themeCache) invalidate(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	if e, ok := c.entries[id]; ok {
		c.bytes -= e.bytes
		delete(c.entries, id)
	}
}

func (c *themeCache) invalidateByOwner(ownerID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	if ownerID == "" {
		return
	}
	for id, ent := range c.entries {
		if ent.Scope == themes.ScopePrivate && ent.OwnerID == ownerID {
			c.bytes -= ent.bytes
			delete(c.entries, id)
		}
	}
}

type ThemeListItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	Bundled   bool   `json:"bundled"`
	OwnerID   string `json:"ownerId,omitempty"`
	Revision  int64  `json:"revision"`
	RawBytes  int64  `json:"rawBytes"`
	UpdatedAt int64  `json:"updatedAt"`
}

type ThemeDetail struct {
	ThemeListItem
	Source        string `json:"source"`
	PolicyVersion int    `json:"policyVersion"`
	ReadOnly      bool   `json:"readOnly"`
}

type ThemeQuotaInfo struct {
	Limit     int  `json:"limit"`
	Used      int  `json:"used"`
	Disabled  bool `json:"disabled"`
	CanCreate bool `json:"canCreate"`
}

type SelectableThemes struct {
	System []ThemeListItem `json:"system"`
	Mine   []ThemeListItem `json:"mine"`
	Quota  ThemeQuotaInfo  `json:"quota"`
}

func ListSelectableThemes(user *users.User) (SelectableThemes, error) {
	out := SelectableThemes{System: []ThemeListItem{}, Mine: []ThemeListItem{}}
	if user == nil || user.Username == "anonymous" || user.ID == 0 {
		sys, err := listMeta(themes.ScopeSystem, "", "", 200, 0)
		out.System = sys
		out.Quota.Disabled = true
		return out, err
	}
	limit := EffectiveThemeLimit(user.ID)
	out.Quota.Limit = limit
	out.Quota.Disabled = limit == 0
	sys, err := listMeta(themes.ScopeSystem, "", "", 200, 0)
	if err != nil {
		return out, err
	}
	out.System = sys
	if limit == 0 {
		return out, nil
	}
	mine, err := listMeta(themes.ScopePrivate, strconv.FormatUint(user.ID, 10), "", 200, 0)
	if err != nil {
		return out, err
	}
	out.Mine = mine
	out.Quota.Used = len(mine)
	out.Quota.CanCreate = limit < 0 || len(mine) < limit
	return out, nil
}

func AdminListThemes(query, scope string, limit, offset int) ([]ThemeListItem, error) {
	return listMeta(scope, "", query, limit, offset)
}

func listMeta(scope, owner, q string, limit, offset int) ([]ThemeListItem, error) {
	rows, err := sqlDb.ListThemeMeta(scope, owner, q, limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]ThemeListItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, ThemeListItem{
			ID: r.ID, Name: r.Name, Scope: r.Scope, Bundled: r.Bundled,
			OwnerID: r.OwnerID, Revision: r.Revision, RawBytes: r.RawBytes, UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}

func GetThemeDetail(actor *users.User, id string) (*ThemeDetail, error) {
	row, err := sqlDb.GetTheme(id)
	if err != nil {
		return nil, themes.ErrNotFound
	}
	if !canReadTheme(actor, row) {
		return nil, themes.ErrNotFound
	}
	src, err := themes.GunzipSource(row.CSSBlob)
	if err != nil {
		return nil, themes.ErrCorrupt
	}
	owner := ""
	if row.OwnerID.Valid {
		owner = row.OwnerID.String
	}
	readOnly := row.Bundled || (row.Scope == themes.ScopeSystem && (actor == nil || !actor.Permissions.Admin)) ||
		(row.Scope == themes.ScopePrivate && actor != nil && !actor.Permissions.Admin && strconv.FormatUint(actor.ID, 10) != owner)
	return &ThemeDetail{
		ThemeListItem: ThemeListItem{
			ID: row.ID, Name: row.Name, Scope: row.Scope, Bundled: row.Bundled,
			OwnerID: owner, Revision: row.Revision, RawBytes: row.RawBytes, UpdatedAt: row.UpdatedAt,
		},
		Source:        string(src),
		PolicyVersion: row.PolicyVersion,
		ReadOnly:      readOnly,
	}, nil
}

func canReadTheme(actor *users.User, row *sqldb.ThemeRow) bool {
	if row.Scope == themes.ScopeSystem {
		return true
	}
	if actor == nil || actor.ID == 0 || actor.Username == "anonymous" {
		return false
	}
	if actor.Permissions.Admin {
		return true
	}
	return row.OwnerID.Valid && row.OwnerID.String == strconv.FormatUint(actor.ID, 10)
}

func canWriteTheme(actor *users.User, row *sqldb.ThemeRow) bool {
	if actor == nil || actor.ID == 0 {
		return false
	}
	if row.Bundled {
		return false
	}
	if row.Scope == themes.ScopeSystem {
		return actor.Permissions.Admin
	}
	if actor.Permissions.Admin {
		return true
	}
	return row.OwnerID.Valid && row.OwnerID.String == strconv.FormatUint(actor.ID, 10)
}

type ThemeWriteInput struct {
	Name             string
	Source           string
	ExpectedRevision int64
}

func themeCompileOptions(scope string, ownerAdmin bool) themecss.Options {
	if scope == themes.ScopeSystem {
		return themecss.Options{AllowURLs: true}
	}
	if ownerAdmin {
		return themecss.Options{AllowURLs: true}
	}
	return themecss.Options{}
}

func ownerAdminForThemeRow(row *sqldb.ThemeRow) bool {
	if row == nil || row.Scope != themes.ScopePrivate || !row.OwnerID.Valid {
		return false
	}
	ownerID, err := strconv.ParseUint(row.OwnerID.String, 10, 64)
	if err != nil || ownerID == 0 {
		return false
	}
	owner, err := GetUserByID(ownerID)
	if err != nil {
		logger.Warningf("theme owner %s: %v", row.OwnerID.String, err)
		return false
	}
	return owner.Permissions.Admin
}

func CreatePrivateTheme(actor *users.User, in ThemeWriteInput) (*ThemeDetail, error) {
	if actor == nil || actor.ID == 0 || actor.Username == "anonymous" {
		return nil, themes.ErrForbidden
	}
	limit := EffectiveThemeLimit(actor.ID)
	if limit == 0 {
		return nil, themes.ErrDisabled
	}
	name, key, err := themes.ValidateName(in.Name)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", themes.ErrInvalidName, err.Error())
	}
	if _, err = themecss.Compile(in.Source, themecss.Options{AllowURLs: actor.Permissions.Admin}); err != nil {
		return nil, fmt.Errorf("%w: %s", themes.ErrInvalidCSS, err.Error())
	}
	blob, err := themes.GzipSource([]byte(in.Source))
	if err != nil {
		return nil, themes.ErrTooLarge
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	limit = EffectiveThemeLimit(actor.ID)
	if limit == 0 {
		return nil, themes.ErrDisabled
	}
	owner := strconv.FormatUint(actor.ID, 10)
	used, err := sqlDb.CountPrivateThemes(owner)
	if err != nil {
		return nil, err
	}
	if limit > 0 && used >= limit {
		return nil, themes.ErrQuota
	}
	now := time.Now().Unix()
	row := &sqldb.ThemeRow{
		ID:            newThemeID(),
		Scope:         themes.ScopePrivate,
		OwnerID:       sql.NullString{String: owner, Valid: true},
		Name:          name,
		NameKey:       key,
		Revision:      1,
		Codec:         themes.CodecGzip,
		RawBytes:      int64(len(in.Source)),
		CSSBlob:       blob,
		PolicyVersion: themecss.PolicyVersion,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	tx, err := sqlDb.BeginTx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if chargeErr := checkBudgetTx(tx, int64(len(blob))); chargeErr != nil {
		return nil, chargeErr
	}
	if err := sqlDb.InsertThemeTx(tx, row); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return GetThemeDetail(actor, row.ID)
}

func UpdateTheme(actor *users.User, id string, in ThemeWriteInput) (*ThemeDetail, error) {
	if actor == nil || actor.ID == 0 {
		return nil, themes.ErrForbidden
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	tx, err := sqlDb.BeginTx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	row, err := sqlDb.GetThemeTx(tx, id)
	if err != nil {
		return nil, themes.ErrNotFound
	}
	if !canWriteTheme(actor, row) {
		return nil, themes.ErrNotFound
	}
	if row.Revision != in.ExpectedRevision {
		return nil, themes.ErrStaleRevision
	}
	name, key, err := themes.ValidateName(in.Name)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", themes.ErrInvalidName, err.Error())
	}
	if _, compileErr := themecss.Compile(in.Source, themeCompileOptions(row.Scope, ownerAdminForThemeRow(row))); compileErr != nil {
		return nil, fmt.Errorf("%w: %s", themes.ErrInvalidCSS, compileErr.Error())
	}
	blob, err := themes.GzipSource([]byte(in.Source))
	if err != nil {
		return nil, themes.ErrTooLarge
	}
	delta := int64(len(blob)) - int64(len(row.CSSBlob))
	if delta > 0 {
		if err := checkBudgetTx(tx, delta); err != nil {
			return nil, err
		}
	}
	row.Name = name
	row.NameKey = key
	row.Revision++
	row.RawBytes = int64(len(in.Source))
	row.CSSBlob = blob
	row.PolicyVersion = themecss.PolicyVersion
	row.UpdatedAt = time.Now().Unix()
	if err := sqlDb.UpdateThemeTx(tx, row, in.ExpectedRevision); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	themeRuntimeCache.invalidate(id)
	return GetThemeDetail(actor, id)
}

func DeleteTheme(actor *users.User, id string, expectedRevision int64) error {
	if actor == nil || actor.ID == 0 {
		return themes.ErrForbidden
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	tx, err := sqlDb.BeginTx()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	row, err := sqlDb.GetThemeTx(tx, id)
	if err != nil {
		return themes.ErrNotFound
	}
	if !canWriteTheme(actor, row) {
		return themes.ErrNotFound
	}
	if row.Bundled {
		return themes.ErrForbidden
	}
	if row.Scope == themes.ScopeSystem {
		if used, uerr := themeIDInUse(id, tx); uerr != nil {
			return uerr
		} else if used {
			return themes.ErrSystemInUse
		}
	}
	if err := sqlDb.DeleteThemeTx(tx, id, expectedRevision); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	themeRuntimeCache.invalidate(id)
	return nil
}

func CopyThemeToPrivate(actor *users.User, sourceID, newName string) (*ThemeDetail, error) {
	detail, err := GetThemeDetail(actor, sourceID)
	if err != nil {
		return nil, err
	}
	src := detail.Source
	if detail.Bundled {
		switch sourceID {
		case themes.BundledDefaultID:
			src = bundled.DefaultCompatible
		case themes.BundledReduceCornersID:
			src = bundled.ReduceCornersCompatible
		}
	}
	if actor != nil && !actor.Permissions.Admin && needsAdminURLs(src) {
		return nil, fmt.Errorf("%w: this theme uses url(), so only admins can copy it", themes.ErrInvalidCSS)
	}
	return CreatePrivateTheme(actor, ThemeWriteInput{Name: newName, Source: src})
}

// needsAdminURLs reports whether source is valid only for an admin author
func needsAdminURLs(source string) bool {
	if _, err := themecss.Compile(source, themecss.Options{}); err == nil {
		return false
	}
	_, err := themecss.Compile(source, themecss.Options{AllowURLs: true})
	return err == nil
}

func CopyThemeToSystem(actor *users.User, sourceID, destName string, expectedSourceRevision int64) (*ThemeDetail, error) {
	if actor == nil || !actor.Permissions.Admin {
		return nil, themes.ErrForbidden
	}
	name, key, err := themes.ValidateName(destName)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", themes.ErrInvalidName, err.Error())
	}
	themeWriteMu.Lock()
	defer themeWriteMu.Unlock()
	tx, err := sqlDb.BeginTx()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	src, err := sqlDb.GetThemeTx(tx, sourceID)
	if err != nil {
		return nil, themes.ErrNotFound
	}
	if src.Revision != expectedSourceRevision {
		return nil, themes.ErrStaleRevision
	}
	raw, err := themes.GunzipSource(src.CSSBlob)
	if err != nil {
		return nil, themes.ErrCorrupt
	}
	stripped := stripPrivateComments(string(raw))
	if src.Bundled && sourceID == themes.BundledReduceCornersID {
		stripped = bundled.ReduceCornersCompatible
	}
	if _, compileErr := themecss.Compile(stripped, themecss.Options{AllowURLs: true}); compileErr != nil {
		return nil, fmt.Errorf("%w: %s", themes.ErrInvalidCSS, compileErr.Error())
	}
	blob, err := themes.GzipSource([]byte(stripped))
	if err != nil {
		return nil, themes.ErrTooLarge
	}
	if err := checkBudgetTx(tx, int64(len(blob))); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	row := &sqldb.ThemeRow{
		ID:            newThemeID(),
		Scope:         themes.ScopeSystem,
		Name:          name,
		NameKey:       key,
		Revision:      1,
		Codec:         themes.CodecGzip,
		RawBytes:      int64(len(stripped)),
		CSSBlob:       blob,
		PolicyVersion: themecss.PolicyVersion,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := sqlDb.InsertThemeTx(tx, row); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return GetThemeDetail(actor, row.ID)
}

func stripPrivateComments(src string) string {
	// Compile already strips comments; keep a source without comment blocks for the copy.
	return strings.TrimSpace(themecss.StripComments(src)) + "\n"
}

func checkBudgetTx(tx *sql.Tx, delta int64) error {
	if delta <= 0 {
		return nil
	}
	used, err := sqlDb.TotalThemeBlobBytesTx(tx)
	if err != nil {
		return err
	}
	budget := residentAggregateBudget()
	if used+delta > budget {
		return themes.ErrBudget
	}
	return nil
}

func newThemeID() string {
	return themes.IDPrefix + strings.ReplaceAll(uuid.NewString(), "-", "")
}

func ResolvedThemeCSS(selection string, viewer *users.User, shareTheme string, forShare bool) (id string, css string) {
	if sqlDb == nil {
		return themes.BundledDefaultID, ""
	}
	if forShare {
		return resolveShareThemeSelection(strings.TrimSpace(shareTheme))
	}
	if viewer != nil && viewer.Username != "anonymous" {
		selection = effectiveUserThemeRef(viewer)
	}
	if viewer == nil || viewer.Username == "anonymous" {
		return resolveSystemSelection("")
	}
	if EffectiveThemeLimit(viewer.ID) == 0 {
		id := NormalizeThemeRef(selection)
		if id != "" {
			css, meta, err := compiledCSS(id)
			if err == nil && meta != nil && meta.Scope == themes.ScopeSystem {
				return meta.ID, css
			}
		}
		return resolveSystemSelection(GetUserDefaults().UI.CustomTheme)
	}
	return resolveSelectionForUser(viewer, selection)
}

func resolveSelectionForUser(user *users.User, selection string) (string, string) {
	if user != nil {
		selection = effectiveUserThemeRef(user)
	}
	id := NormalizeThemeRef(selection)
	if id == "" {
		logger.Warningf("user theme selection %q did not resolve; using default", selection)
	}
	if id == "" {
		id = NormalizeThemeRef(GetUserDefaults().UI.CustomTheme)
	}
	if id == "" {
		id = themes.BundledDefaultID
	}
	css, meta, err := compiledCSS(id)
	if err != nil || meta == nil {
		css, meta, err = compiledCSS(themes.BundledDefaultID)
		if err != nil {
			return themes.BundledDefaultID, ""
		}
		return meta.ID, css
	}
	if meta.Scope == themes.ScopePrivate {
		if user == nil || strconv.FormatUint(user.ID, 10) != meta.OwnerID {
			if user == nil || !user.Permissions.Admin {
				return resolveSystemSelection("")
			}
		}
	}
	return meta.ID, css
}

func resolveSystemSelection(selection string) (string, string) {
	id := NormalizeThemeRef(selection)
	if id == "" {
		if strings.TrimSpace(selection) != "" {
			logger.Warningf("share or system theme selection %q did not resolve; using default", selection)
		}
		id = themes.BundledDefaultID
	}
	css, meta, err := compiledCSS(id)
	if err != nil || meta == nil || meta.Scope != themes.ScopeSystem {
		css, _, err = compiledCSS(themes.BundledDefaultID)
		if err != nil {
			return themes.BundledDefaultID, ""
		}
		return themes.BundledDefaultID, css
	}
	return meta.ID, css
}

func resolveShareThemeSelection(themeID string) (string, string) {
	id := NormalizeThemeRef(themeID)
	if id == "" {
		return "", ""
	}
	css, meta, err := compiledCSS(id)
	if err != nil || meta == nil {
		return "", ""
	}
	return meta.ID, css
}

func NormalizeThemeRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if themes.IsThemeID(ref) {
		return ref
	}
	themeSettingsState.mu.RLock()
	m := themeSettingsState.nameMap
	if id, ok := m[ref]; ok {
		themeSettingsState.mu.RUnlock()
		return id
	}
	if id, ok := m[themes.NameKey(ref)]; ok {
		themeSettingsState.mu.RUnlock()
		return id
	}
	themeSettingsState.mu.RUnlock()
	return mapLegacyName(ref)
}

func mapLegacyName(name string) string {
	switch themes.NameKey(name) {
	case themes.LegacyNameDefault:
		return themes.BundledDefaultID
	case themes.LegacyNameAlternative:
		return themes.BundledReduceCornersID
	default:
		return ""
	}
}

func compiledCSS(id string) (string, *compiledTheme, error) {
	if sqlDb == nil {
		return "", nil, themes.ErrNotFound
	}
	if cached := themeRuntimeCache.get(id); cached != nil {
		if cached.Bundled || cached.PolicyVersion == themecss.PolicyVersion {
			return cached.CSS, cached, nil
		}
	}
	const maxAttempts = 8
	for attempt := 0; attempt < maxAttempts; attempt++ {
		gen := themeRuntimeCache.generation()
		row, err := sqlDb.GetTheme(id)
		if err != nil {
			return "", nil, err
		}
		src, err := themes.GunzipSource(row.CSSBlob)
		if err != nil {
			logger.Warningf("theme %s corrupt: %v", id, err)
			return "", nil, themes.ErrCorrupt
		}
		ownerAdmin := ownerAdminForThemeRow(row)
		if compiledCSSTestHookAfterOwnerLookup != nil {
			compiledCSSTestHookAfterOwnerLookup()
		}
		opts := themeCompileOptions(row.Scope, ownerAdmin)
		cssText := ""
		if row.Bundled {
			cssText = string(src)
			if id == themes.BundledDefaultID {
				cssText = ""
			}
		} else {
			res, compileErr := themecss.Compile(string(src), opts)
			if compileErr != nil {
				logger.Warningf("theme %s failed policy: %v", id, compileErr)
				return "", nil, themes.ErrInvalidCSS
			}
			cssText = res.CSS
		}
		owner := ""
		if row.OwnerID.Valid {
			owner = row.OwnerID.String
		}
		ent := &compiledTheme{
			ID: row.ID, Revision: row.Revision, PolicyVersion: themecss.PolicyVersion,
			Scope: row.Scope, OwnerID: owner, Bundled: row.Bundled, Name: row.Name,
			CSS: cssText, AllowURLs: opts.AllowURLs, bytes: len(cssText),
		}
		if themeRuntimeCache.putIfGeneration(gen, ent) {
			return cssText, ent, nil
		}
	}
	return "", nil, themes.ErrNotFound
}

func ValidateThemeSelection(target *users.User, ref string, share bool) (string, error) {
	return validateThemeSelectionLocked(target, ref, share)
}

func validateThemeSelectionLocked(target *users.User, ref string, share bool) (string, error) {
	if strings.TrimSpace(ref) == "" {
		return "", nil
	}
	mode := themeResolveProfile
	if share {
		if target == nil {
			mode = themeResolveShareDefaults
		} else {
			mode = themeResolveForShareOwner
		}
	}
	_, themeID, err := resolveThemeStorage(ref, target, mode)
	return themeID, err
}

func themeIDInUse(id string, tx *sql.Tx) (bool, error) {
	if GetUserDefaults().UI.CustomTheme != "" {
		if NormalizeThemeRef(GetUserDefaults().UI.CustomTheme) == id {
			return true, nil
		}
	}
	if strings.TrimSpace(GetShareDefaults().ShareThemeID) == id {
		return true, nil
	}
	refs, err := sqlDb.ListUserCustomThemesTx(tx)
	if err != nil {
		return false, fmt.Errorf("list users for theme in-use: %w", err)
	}
	for _, ref := range refs {
		if NormalizeThemeRef(ref) == id {
			return true, nil
		}
	}
	sharesMux.RLock()
	defer sharesMux.RUnlock()
	for _, sh := range sharesByHash {
		if sh != nil && strings.TrimSpace(sh.ShareThemeID) == id {
			return true, nil
		}
	}
	return false, nil
}

func CurrentThemePayload(viewer *users.User, shareTheme string, forShare bool) map[string]string {
	id, css := ResolvedThemeCSS("", viewer, shareTheme, forShare)
	return map[string]string{"id": id, "css": css}
}

func CountStoredThemes() int {
	if sqlDb == nil {
		return 0
	}
	n, err := sqlDb.CountThemes()
	if err != nil {
		return 0
	}
	return n
}
