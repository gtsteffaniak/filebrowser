package sqldb

import (
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
)

type ThemeRow struct {
	ID               string
	Scope            string
	OwnerID          sql.NullString
	Bundled          bool
	Name             string
	NameKey          string
	LegacyConfigName sql.NullString
	Revision         int64
	Codec            string
	RawBytes         int64
	CSSBlob          []byte
	PolicyVersion    int
	CreatedAt        int64
	UpdatedAt        int64
}

type ThemeMeta struct {
	ID            string
	Scope         string
	OwnerID       string
	Bundled       bool
	Name          string
	NameKey       string
	Revision      int64
	RawBytes      int64
	PolicyVersion int
	CreatedAt     int64
	UpdatedAt     int64
}

const themeSelectColumns = `id, scope, owner_id, bundled, name, name_key, COALESCE(legacy_config_name, ''), revision, codec, raw_bytes, css_blob, policy_version, created_at, updated_at`

func (s *SQLStore) GetTheme(id string) (*ThemeRow, error) {
	row := s.db.QueryRow(`SELECT `+themeSelectColumns+` FROM themes WHERE id = ?`, id)
	return scanThemeRow(row)
}

func scanThemeRow(row *sql.Row) (*ThemeRow, error) {
	var t ThemeRow
	var bundled int
	var legacy string
	err := row.Scan(&t.ID, &t.Scope, &t.OwnerID, &bundled, &t.Name, &t.NameKey, &legacy, &t.Revision, &t.Codec, &t.RawBytes, &t.CSSBlob, &t.PolicyVersion, &t.CreatedAt, &t.UpdatedAt)
	if legacy != "" {
		t.LegacyConfigName = sql.NullString{String: legacy, Valid: true}
	}
	if err == sql.ErrNoRows {
		return nil, themes.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Bundled = bundled == 1
	return &t, nil
}

func (s *SQLStore) ListThemeMeta(scope string, ownerID string, q string, limit, offset int) ([]ThemeMeta, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT id, scope, owner_id, bundled, name, name_key, revision, raw_bytes, policy_version, created_at, updated_at FROM themes`
	var where []string
	var args []any
	if scope != "" {
		where = append(where, "scope = ?")
		args = append(args, scope)
	}
	if ownerID != "" {
		where = append(where, "owner_id = ?")
		args = append(args, ownerID)
	}
	if q != "" {
		where = append(where, "(name LIKE ? OR name_key LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += ` ORDER BY scope DESC, name COLLATE NOCASE LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ThemeMeta
	for rows.Next() {
		var m ThemeMeta
		var bundled int
		var owner sql.NullString
		if err := rows.Scan(&m.ID, &m.Scope, &owner, &bundled, &m.Name, &m.NameKey, &m.Revision, &m.RawBytes, &m.PolicyVersion, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		if owner.Valid {
			m.OwnerID = owner.String
		}
		m.Bundled = bundled == 1
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *SQLStore) CountThemes() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM themes`).Scan(&n)
	return n, err
}

func (s *SQLStore) CountPrivateThemes(ownerID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM themes WHERE scope = 'private' AND owner_id = ?`, ownerID).Scan(&n)
	return n, err
}

func (s *SQLStore) InsertThemeTx(tx *sql.Tx, t *ThemeRow) error {
	bundled := 0
	if t.Bundled {
		bundled = 1
	}
	var owner any
	if t.OwnerID.Valid {
		owner = t.OwnerID.String
	}
	var legacy any
	if t.LegacyConfigName.Valid {
		legacy = t.LegacyConfigName.String
	}
	_, err := tx.Exec(`
		INSERT INTO themes (id, scope, owner_id, bundled, name, name_key, legacy_config_name, revision, codec, raw_bytes, css_blob, policy_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Scope, owner, bundled, t.Name, t.NameKey, legacy, t.Revision, t.Codec, t.RawBytes, t.CSSBlob, t.PolicyVersion, t.CreatedAt, t.UpdatedAt)
	if err != nil {
		if isUniqueConstraint(err) {
			return themes.ErrNameConflict
		}
		return err
	}
	return nil
}

func (s *SQLStore) UpdateThemeTx(tx *sql.Tx, t *ThemeRow, expectedRevision int64) error {
	var legacy any
	if t.LegacyConfigName.Valid {
		legacy = t.LegacyConfigName.String
	}
	res, err := tx.Exec(`
		UPDATE themes SET name = ?, name_key = ?, legacy_config_name = ?, revision = ?, codec = ?, raw_bytes = ?, css_blob = ?, policy_version = ?, updated_at = ?
		WHERE id = ? AND revision = ?`,
		t.Name, t.NameKey, legacy, t.Revision, t.Codec, t.RawBytes, t.CSSBlob, t.PolicyVersion, t.UpdatedAt, t.ID, expectedRevision)
	if err != nil {
		if isUniqueConstraint(err) {
			return themes.ErrNameConflict
		}
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return themes.ErrStaleRevision
	}
	return nil
}

func (s *SQLStore) DeleteThemeTx(tx *sql.Tx, id string, expectedRevision int64) error {
	res, err := tx.Exec(`DELETE FROM themes WHERE id = ? AND revision = ?`, id, expectedRevision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return themes.ErrStaleRevision
	}
	return nil
}

func (s *SQLStore) GetThemeTx(tx *sql.Tx, id string) (*ThemeRow, error) {
	row := tx.QueryRow(`SELECT `+themeSelectColumns+` FROM themes WHERE id = ?`, id)
	return scanThemeRow(row)
}

func (s *SQLStore) GetSystemThemeIDByNameKey(nameKey string) (string, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM themes WHERE scope = 'system' AND name_key = ? LIMIT 1`, nameKey).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

func (s *SQLStore) ThemeExistsByNameKey(scope, nameKey, ownerID, excludeID string) (bool, error) {
	var n int
	var err error
	if scope == themes.ScopePrivate {
		err = s.db.QueryRow(`SELECT COUNT(*) FROM themes WHERE scope = 'private' AND owner_id = ? AND name_key = ? AND id != ?`, ownerID, nameKey, excludeID).Scan(&n)
	} else {
		err = s.db.QueryRow(`SELECT COUNT(*) FROM themes WHERE scope = 'system' AND name_key = ? AND id != ?`, nameKey, excludeID).Scan(&n)
	}
	return n > 0, err
}

func (s *SQLStore) GetThemeLimit(userID string) (sql.NullInt64, error) {
	var v sql.NullInt64
	err := s.db.QueryRow(`SELECT max_private FROM theme_limits WHERE user_id = ?`, userID).Scan(&v)
	if err == sql.ErrNoRows {
		return sql.NullInt64{}, nil
	}
	return v, err
}

func (s *SQLStore) SetThemeLimit(userID string, max sql.NullInt64) error {
	if !max.Valid {
		_, err := s.db.Exec(`DELETE FROM theme_limits WHERE user_id = ?`, userID)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO theme_limits (user_id, max_private) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET max_private = excluded.max_private`, userID, max.Int64)
	return err
}

func (s *SQLStore) ListThemeLimits() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT user_id, max_private FROM theme_limits`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var userID string
		var max int64
		if err := rows.Scan(&userID, &max); err != nil {
			return nil, err
		}
		out[userID] = max
	}
	return out, rows.Err()
}

func (s *SQLStore) ListUserCustomThemeIDs() ([]string, error) {
	rows, err := s.db.Query(`SELECT user_data FROM users`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanUserCustomThemeIDs(rows)
}

func (s *SQLStore) ListUserCustomThemeIDsTx(tx *sql.Tx) ([]string, error) {
	if tx == nil {
		return s.ListUserCustomThemeIDs()
	}
	rows, err := tx.Query(`SELECT user_data FROM users`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanUserCustomThemeIDs(rows)
}

func scanUserCustomThemeIDs(rows *sql.Rows) ([]string, error) {
	var out []string
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if id := customThemeIDFromUserDataJSON(raw); id != "" {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

func customThemeIDFromUserDataJSON(raw []byte) string {
	var userData UserData
	if err := json.Unmarshal(raw, &userData); err != nil || len(userData.Profile) == 0 {
		return ""
	}
	var profile struct {
		UI struct {
			CustomThemeID string `json:"customThemeId"`
		} `json:"ui"`
	}
	if err := json.Unmarshal(userData.Profile, &profile); err != nil {
		return ""
	}
	return strings.TrimSpace(profile.UI.CustomThemeID)
}

func (s *SQLStore) TotalThemeBlobBytes() (int64, error) {
	var n int64
	err := s.db.QueryRow(`SELECT COALESCE(SUM(length(css_blob)), 0) FROM themes`).Scan(&n)
	return n, err
}

func (s *SQLStore) TotalThemeBlobBytesTx(tx *sql.Tx) (int64, error) {
	var n int64
	err := tx.QueryRow(`SELECT COALESCE(SUM(length(css_blob)), 0) FROM themes`).Scan(&n)
	return n, err
}

func isUniqueConstraint(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique")
}
