package sqldb

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/themes"
)

const themesSchema = `
	CREATE TABLE IF NOT EXISTS themes (
		id TEXT PRIMARY KEY NOT NULL,
		scope TEXT NOT NULL CHECK (scope IN ('private', 'system')),
		owner_id TEXT,
		bundled INTEGER NOT NULL DEFAULT 0 CHECK (bundled IN (0, 1)),
		name TEXT NOT NULL,
		name_key TEXT NOT NULL,
		revision INTEGER NOT NULL DEFAULT 1,
		codec TEXT NOT NULL DEFAULT 'gzip',
		raw_bytes INTEGER NOT NULL,
		css_blob BLOB NOT NULL,
		policy_version INTEGER NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		CHECK (
			(scope = 'private' AND owner_id IS NOT NULL AND bundled = 0)
			OR (scope = 'system' AND owner_id IS NULL)
		),
		CHECK (raw_bytes >= 0 AND raw_bytes <= 122880),
		CHECK (length(css_blob) > 0 AND length(css_blob) <= 131072),
		FOREIGN KEY (owner_id) REFERENCES users(user_id) ON DELETE CASCADE
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_themes_private_name ON themes(owner_id, name_key) WHERE scope = 'private';
	CREATE UNIQUE INDEX IF NOT EXISTS idx_themes_system_name ON themes(name_key) WHERE scope = 'system';
	CREATE INDEX IF NOT EXISTS idx_themes_owner ON themes(owner_id);
	CREATE INDEX IF NOT EXISTS idx_themes_scope ON themes(scope);

	CREATE TABLE IF NOT EXISTS theme_limits (
		user_id TEXT PRIMARY KEY NOT NULL,
		max_private INTEGER,
		FOREIGN KEY (user_id) REFERENCES users(user_id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS theme_audit (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at INTEGER NOT NULL,
		actor_user_id TEXT,
		action TEXT NOT NULL,
		source_id TEXT,
		dest_id TEXT,
		revision INTEGER,
		details TEXT NOT NULL DEFAULT ''
	);
`

func ensureThemesSchema(db *sql.DB) error {
	if _, err := db.Exec(themesSchema); err != nil {
		return fmt.Errorf("themes schema: %w", err)
	}
	return nil
}

func migrateV7(db *sql.DB) error {
	return ensureThemesSchema(db)
}

type ThemeRow struct {
	ID             string
	Scope          string
	OwnerID        sql.NullString
	Bundled        bool
	Name           string
	NameKey        string
	Revision       int64
	Codec          string
	RawBytes       int64
	CSSBlob        []byte
	PolicyVersion  int
	CreatedAt      int64
	UpdatedAt      int64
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

func (s *SQLStore) GetTheme(id string) (*ThemeRow, error) {
	row := s.db.QueryRow(`
		SELECT id, scope, owner_id, bundled, name, name_key, revision, codec, raw_bytes, css_blob, policy_version, created_at, updated_at
		FROM themes WHERE id = ?`, id)
	return scanThemeRow(row)
}

func scanThemeRow(row *sql.Row) (*ThemeRow, error) {
	var t ThemeRow
	var bundled int
	err := row.Scan(&t.ID, &t.Scope, &t.OwnerID, &bundled, &t.Name, &t.NameKey, &t.Revision, &t.Codec, &t.RawBytes, &t.CSSBlob, &t.PolicyVersion, &t.CreatedAt, &t.UpdatedAt)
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
	args := []interface{}{}
	var b strings.Builder
	b.WriteString(`SELECT id, scope, COALESCE(owner_id,''), bundled, name, name_key, revision, raw_bytes, policy_version, created_at, updated_at FROM themes WHERE 1=1`)
	if scope != "" {
		b.WriteString(` AND scope = ?`)
		args = append(args, scope)
	}
	if ownerID != "" {
		b.WriteString(` AND owner_id = ?`)
		args = append(args, ownerID)
	}
	if q != "" {
		b.WriteString(` AND (name LIKE ? OR name_key LIKE ?)`)
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	b.WriteString(` ORDER BY scope DESC, name COLLATE NOCASE LIMIT ? OFFSET ?`)
	args = append(args, limit, offset)
	rows, err := s.db.Query(b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ThemeMeta
	for rows.Next() {
		var m ThemeMeta
		var bundled int
		if err := rows.Scan(&m.ID, &m.Scope, &m.OwnerID, &bundled, &m.Name, &m.NameKey, &m.Revision, &m.RawBytes, &m.PolicyVersion, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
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
	_, err := tx.Exec(`
		INSERT INTO themes (id, scope, owner_id, bundled, name, name_key, revision, codec, raw_bytes, css_blob, policy_version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Scope, owner, bundled, t.Name, t.NameKey, t.Revision, t.Codec, t.RawBytes, t.CSSBlob, t.PolicyVersion, t.CreatedAt, t.UpdatedAt)
	if err != nil {
		if isUniqueConstraint(err) {
			return themes.ErrNameConflict
		}
		return err
	}
	return nil
}

func (s *SQLStore) UpdateThemeTx(tx *sql.Tx, t *ThemeRow, expectedRevision int64) error {
	res, err := tx.Exec(`
		UPDATE themes SET name = ?, name_key = ?, revision = ?, codec = ?, raw_bytes = ?, css_blob = ?, policy_version = ?, updated_at = ?
		WHERE id = ? AND revision = ?`,
		t.Name, t.NameKey, t.Revision, t.Codec, t.RawBytes, t.CSSBlob, t.PolicyVersion, t.UpdatedAt, t.ID, expectedRevision)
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
	row := tx.QueryRow(`
		SELECT id, scope, owner_id, bundled, name, name_key, revision, codec, raw_bytes, css_blob, policy_version, created_at, updated_at
		FROM themes WHERE id = ?`, id)
	return scanThemeRow(row)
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

func (s *SQLStore) InsertThemeAudit(actorID, action, sourceID, destID string, revision int64) error {
	_, err := s.db.Exec(`INSERT INTO theme_audit (created_at, actor_user_id, action, source_id, dest_id, revision) VALUES (?, ?, ?, ?, ?, ?)`,
		time.Now().Unix(), nullIfEmpty(actorID), action, nullIfEmpty(sourceID), nullIfEmpty(destID), revision)
	return err
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func isUniqueConstraint(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "constraint")
}
