package sqldb

import (
	"database/sql"
	"fmt"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

// currentSchemaVersion is the SQLite schema marker for this codebase.
// Version 5 clears the preview and thumbnail cache once, for databases upgraded from
// a version older than v2.2.0. Earlier versions used different cache keys.
// Version 6 adds shares.alias, the optional owner-chosen URL identifier that resolves to shares.hash.
// Version 7 adds user-authored themes (Theme Studio) stored as compressed CSS blobs.
const currentSchemaVersion = 9

// Schema creates all tables for the SQLite database
func createSchema(db *sql.DB) error {
	schema := `
	-- Schema version tracking
	CREATE TABLE IF NOT EXISTS schema_version (
		version INTEGER PRIMARY KEY,
		updated_at INTEGER NOT NULL
	);

	-- Users: user_id is the primary key (stable identity); username is unique (one active login per name)
	CREATE TABLE IF NOT EXISTS users (
		user_id TEXT PRIMARY KEY NOT NULL,
		username TEXT NOT NULL UNIQUE,
		perm_api INTEGER NOT NULL DEFAULT 0,
		perm_admin INTEGER NOT NULL DEFAULT 0,
		perm_realtime INTEGER NOT NULL DEFAULT 0,
		user_data TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_users_admin ON users(perm_admin);
	CREATE INDEX IF NOT EXISTS idx_users_api ON users(perm_api);

	-- Shares (owner is user_id)
	CREATE TABLE IF NOT EXISTS shares (
		hash TEXT PRIMARY KEY,
		alias TEXT NOT NULL DEFAULT '',
		user_id TEXT NOT NULL,
		source TEXT NOT NULL,
		path TEXT NOT NULL,
		expire INTEGER NOT NULL DEFAULT 0,
		downloads INTEGER NOT NULL DEFAULT 0,
		password_hash TEXT,
		user_downloads TEXT,
		share_settings TEXT NOT NULL,
		version INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS idx_shares_user_id ON shares(user_id);
	CREATE INDEX IF NOT EXISTS idx_shares_source ON shares(source);
	CREATE INDEX IF NOT EXISTS idx_shares_path ON shares(path);
	CREATE INDEX IF NOT EXISTS idx_shares_expire ON shares(expire);
	CREATE INDEX IF NOT EXISTS idx_shares_source_path ON shares(source, path);

	-- Access rules table
	CREATE TABLE IF NOT EXISTS access_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source TEXT NOT NULL,
		path TEXT NOT NULL,
		rule_data TEXT NOT NULL,
		UNIQUE(source, path)
	);
	CREATE INDEX IF NOT EXISTS idx_access_rules_source ON access_rules(source);
	CREATE INDEX IF NOT EXISTS idx_access_rules_path ON access_rules(path);
	CREATE INDEX IF NOT EXISTS idx_access_rules_source_path ON access_rules(source, path);

	-- Groups table
	CREATE TABLE IF NOT EXISTS groups (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		members TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_groups_name ON groups(name);

	-- Revoked tokens table
	CREATE TABLE IF NOT EXISTS revoked_tokens (
		token_hash TEXT PRIMARY KEY,
		revoked_at INTEGER NOT NULL
	);

	-- Hashed tokens (minimal JWT → owner user_id)
	CREATE TABLE IF NOT EXISTS hashed_tokens (
		token_hash TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		is_session INTEGER NOT NULL DEFAULT 0,
		expires_at INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS idx_hashed_tokens_user_id ON hashed_tokens(user_id);

	-- Index info table
	CREATE TABLE IF NOT EXISTS index_info (
		path TEXT PRIMARY KEY,
		source TEXT NOT NULL,
		complexity INTEGER NOT NULL DEFAULT 0,
		num_dirs INTEGER NOT NULL DEFAULT 0,
		num_files INTEGER NOT NULL DEFAULT 0,
		scanners TEXT
	);
	CREATE INDEX IF NOT EXISTS idx_index_info_source ON index_info(source);

	-- Auth methods table
	CREATE TABLE IF NOT EXISTS auth_methods (
		type TEXT PRIMARY KEY,
		config TEXT NOT NULL
	);

	-- Settings table
	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);

	-- Activity audit log (append-only; purged by retention policy)
	CREATE TABLE IF NOT EXISTS activity_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at INTEGER NOT NULL,
		user_id TEXT NOT NULL,
		event_type TEXT NOT NULL,
		source TEXT,
		path TEXT,
		target_path TEXT,
		ip_address TEXT,
		status INTEGER NOT NULL,
		success INTEGER NOT NULL DEFAULT 1,
		details TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_activity_created_at ON activity_log(created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_activity_user_created ON activity_log(user_id, created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_activity_event_created ON activity_log(event_type, created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_activity_user_event_created ON activity_log(user_id, event_type, created_at DESC);

	-- Folder quotas (path-bound caps; meter: index_size | accounted)
	CREATE TABLE IF NOT EXISTS quotas (
		id TEXT PRIMARY KEY NOT NULL,
		source TEXT NOT NULL,
		path TEXT NOT NULL,
		user_id TEXT,
		limit_bytes INTEGER NOT NULL DEFAULT 0,
		meter TEXT NOT NULL DEFAULT 'index_size',
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_quotas_source ON quotas(source);
	CREATE INDEX IF NOT EXISTS idx_quotas_source_path ON quotas(source, path);

	-- Accounted usage counters (scope, share, optional folder accounted in future)
	CREATE TABLE IF NOT EXISTS quota_counters (
		quota_id TEXT PRIMARY KEY NOT NULL,
		used_bytes INTEGER NOT NULL DEFAULT 0,
		reserved_bytes INTEGER NOT NULL DEFAULT 0,
		version INTEGER NOT NULL DEFAULT 0,
		updated_at INTEGER NOT NULL
	);

	-- Group-managed source access (v2.3). Additive; schema_version stays 6 so a
	-- v2.2.x binary can open this file. The existing groups(name, members) table
	-- is unchanged for path-ACL names.
	CREATE TABLE IF NOT EXISTS access_sources (
		id TEXT PRIMARY KEY NOT NULL,
		canonical_path TEXT NOT NULL UNIQUE,
		display_name TEXT NOT NULL,
		active INTEGER NOT NULL DEFAULT 1
	);
	CREATE TABLE IF NOT EXISTS access_groups (
		id TEXT PRIMARY KEY NOT NULL,
		name TEXT NOT NULL,
		origin TEXT NOT NULL,
		provider_id TEXT NOT NULL DEFAULT '',
		external_key TEXT NOT NULL DEFAULT '',
		inactive INTEGER NOT NULL DEFAULT 0,
		UNIQUE(origin, provider_id, external_key)
	);
	CREATE INDEX IF NOT EXISTS idx_access_groups_name ON access_groups(name);
	CREATE TABLE IF NOT EXISTS access_memberships (
		user_id TEXT NOT NULL,
		group_id TEXT NOT NULL,
		provenance TEXT NOT NULL,
		PRIMARY KEY (user_id, group_id)
	);
	CREATE INDEX IF NOT EXISTS idx_access_memberships_group ON access_memberships(group_id);
	CREATE TABLE IF NOT EXISTS access_bindings (
		id TEXT PRIMARY KEY NOT NULL,
		source_id TEXT NOT NULL,
		group_id TEXT NOT NULL,
		root_template TEXT NOT NULL,
		actions TEXT NOT NULL,
		UNIQUE(source_id, group_id, root_template)
	);
	CREATE INDEX IF NOT EXISTS idx_access_bindings_source ON access_bindings(source_id);
	CREATE INDEX IF NOT EXISTS idx_access_bindings_group ON access_bindings(group_id);
	CREATE TABLE IF NOT EXISTS access_overrides (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		source_id TEXT NOT NULL,
		path TEXT NOT NULL,
		principal_kind TEXT NOT NULL,
		principal_id TEXT NOT NULL,
		actions TEXT NOT NULL,
		UNIQUE(source_id, path, principal_kind, principal_id)
	);
	CREATE INDEX IF NOT EXISTS idx_access_overrides_source_path ON access_overrides(source_id, path);
	CREATE TABLE IF NOT EXISTS access_policy_audit (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at INTEGER NOT NULL,
		revision INTEGER NOT NULL,
		actor_user_id TEXT,
		action TEXT NOT NULL,
		details TEXT NOT NULL
	);

	-- User-authored themes (Theme Studio) stored as gzip-compressed CSS blobs
	CREATE TABLE IF NOT EXISTS themes (
		id TEXT PRIMARY KEY NOT NULL,
		scope TEXT NOT NULL CHECK (scope IN ('private', 'system')),
		owner_id TEXT,
		bundled INTEGER NOT NULL DEFAULT 0 CHECK (bundled IN (0, 1)),
		name TEXT NOT NULL,
		name_key TEXT NOT NULL,
		legacy_config_name TEXT,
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
	`

	_, err := db.Exec(schema)
	if err != nil {
		return fmt.Errorf("failed to create schema: %w", err)
	}

	return nil
}

// initializeSchemaVersion sets the initial schema version
func initializeSchemaVersion(db *sql.DB) error {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM schema_version").Scan(&count)
	if err != nil {
		return fmt.Errorf("failed to check schema version: %w", err)
	}

	if count == 0 {
		_, err = db.Exec("INSERT INTO schema_version (version, updated_at) VALUES (?, ?)",
			currentSchemaVersion, currentTimestamp())
		if err != nil {
			return fmt.Errorf("failed to initialize schema version: %w", err)
		}
	}

	return nil
}

// getSchemaVersion returns the current schema version from the database
func getSchemaVersion(db *sql.DB) (int, error) {
	var version int
	err := db.QueryRow("SELECT version FROM schema_version ORDER BY version DESC LIMIT 1").Scan(&version)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to get schema version: %w", err)
	}
	return version, nil
}

func runMigrations(db *sql.DB, fromVersion int) error {
	if fromVersion > currentSchemaVersion {
		_, err := db.Exec("UPDATE schema_version SET version = ?, updated_at = ?",
			currentSchemaVersion, currentTimestamp())
		if err != nil {
			return fmt.Errorf("failed to normalize schema version: %w", err)
		}
		return nil
	}
	if fromVersion >= currentSchemaVersion {
		return nil
	}

	for v := fromVersion + 1; v <= currentSchemaVersion; v++ {
		switch v {
		case 1:
			// Canonical schema is createSchema + Bolt import; no step migrations.
		case 2:
			if err := migrateV2(db); err != nil {
				return err
			}
			if err := normalizeLegacyShareTokens(db); err != nil {
				return err
			}
		case 3:
			if err := addHashedTokenSessionColumn(db); err != nil {
				return err
			}
		case 4:
			if err := addHashedTokenExpiryColumn(db); err != nil {
				return err
			}
		case 5:
			// Previews and thumbnails from earlier versions are regenerated on demand.
			// A failure to clear is logged and does not block startup.
			if err := settings.ClearPreviewDiskCache(); err != nil {
				logger.Warningf("failed to clear preview cache during upgrade to schema 6: %v", err)
			}
		case 6:
			if err := addShareAliasColumn(db); err != nil {
				return err
			}
		case 7:
			if err := migrateV7(db); err != nil {
				return err
			}
		case 8:
			if err := migrateV8(db); err != nil {
				return err
			}
		case 9:
			if err := migrateV9(db); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown schema version: %d", v)
		}
	}

	_, err := db.Exec("UPDATE schema_version SET version = ?, updated_at = ?",
		currentSchemaVersion, currentTimestamp())
	if err != nil {
		return fmt.Errorf("failed to update schema version: %w", err)
	}

	return nil
}

func migrateV9(db *sql.DB) error {
	if err := addThemesLegacyConfigNameColumn(db); err != nil {
		return err
	}
	stmts := []string{
		`UPDATE shares SET password_hash = '' WHERE password_hash IS NULL`,
		`UPDATE shares SET alias = '' WHERE alias IS NULL`,
		`UPDATE quotas SET user_id = '' WHERE user_id IS NULL`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("migrate v9 normalize null text: %w", err)
		}
	}
	return nil
}

func addThemesLegacyConfigNameColumn(db *sql.DB) error {
	hasColumn, err := tableHasColumn(db, "themes", "legacy_config_name")
	if err != nil {
		return err
	}
	if hasColumn {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE themes ADD COLUMN legacy_config_name TEXT`); err != nil {
		return fmt.Errorf("migrate v9 add themes.legacy_config_name: %w", err)
	}
	return nil
}

func migrateV8(db *sql.DB) error {
	// Orphan theme rows may exist when foreign keys were not enforced on every connection.
	stmts := []string{
		`DELETE FROM themes WHERE scope = 'private' AND owner_id IS NOT NULL AND owner_id NOT IN (SELECT user_id FROM users)`,
		`DELETE FROM theme_limits WHERE user_id NOT IN (SELECT user_id FROM users)`,
		`DELETE FROM quota_counters WHERE quota_id IN (
			SELECT 'share:' || hash FROM shares WHERE user_id NOT IN (SELECT user_id FROM users)
		)`,
		`DELETE FROM shares WHERE user_id NOT IN (SELECT user_id FROM users)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("migrate v8 cleanup: %w", err)
		}
	}
	return nil
}

func migrateV7(db *sql.DB) error {
	schema := `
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
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("migrate v7: %w", err)
	}
	return nil
}

func migrateV2(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS quotas (
		id TEXT PRIMARY KEY NOT NULL,
		source TEXT NOT NULL,
		path TEXT NOT NULL,
		user_id TEXT,
		limit_bytes INTEGER NOT NULL DEFAULT 0,
		meter TEXT NOT NULL DEFAULT 'index_size',
		created_at INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_quotas_source ON quotas(source);
	CREATE INDEX IF NOT EXISTS idx_quotas_source_path ON quotas(source, path);

	CREATE TABLE IF NOT EXISTS quota_counters (
		quota_id TEXT PRIMARY KEY NOT NULL,
		used_bytes INTEGER NOT NULL DEFAULT 0,
		reserved_bytes INTEGER NOT NULL DEFAULT 0,
		version INTEGER NOT NULL DEFAULT 0,
		updated_at INTEGER NOT NULL
	);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("migrate v2: %w", err)
	}
	return migrateV2AddMeterColumn(db)
}

func migrateV2AddMeterColumn(db *sql.DB) error {
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('quotas') WHERE name = 'meter'`).Scan(&count); err != nil {
		return fmt.Errorf("migrate v2 meter column check: %w", err)
	}
	if count > 0 {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE quotas ADD COLUMN meter TEXT NOT NULL DEFAULT 'index_size'`); err != nil {
		return fmt.Errorf("migrate v2 add meter column: %w", err)
	}
	return nil
}

// addHashedTokenSessionColumn adds the is_session flag to pre-existing
// hashed_tokens tables. Existing rows are treated as non-session (API) tokens.
func addHashedTokenSessionColumn(db *sql.DB) error {
	hasColumn, err := tableHasColumn(db, "hashed_tokens", "is_session")
	if err != nil {
		return err
	}
	if hasColumn {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE hashed_tokens ADD COLUMN is_session INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("failed to add hashed_tokens.is_session: %w", err)
	}
	return nil
}

// addHashedTokenExpiryColumn adds the expires_at timestamp to pre-existing
// hashed_tokens tables. Existing rows get 0 (unknown expiry) and are left
// untouched; expiry is recorded for newly registered tokens.
func addHashedTokenExpiryColumn(db *sql.DB) error {
	hasColumn, err := tableHasColumn(db, "hashed_tokens", "expires_at")
	if err != nil {
		return err
	}
	if hasColumn {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE hashed_tokens ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("failed to add hashed_tokens.expires_at: %w", err)
	}
	return nil
}

// addShareAliasColumn adds shares.alias and its unique partial index to databases created
// before custom share aliases existed. Existing shares get an empty alias and keep working.
func addShareAliasColumn(db *sql.DB) error {
	hasColumn, err := tableHasColumn(db, "shares", "alias")
	if err != nil {
		return err
	}
	if !hasColumn {
		if _, err := db.Exec(`ALTER TABLE shares ADD COLUMN alias TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("failed to add shares.alias: %w", err)
		}
	}
	if _, err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_shares_alias ON shares(alias) WHERE alias <> ''`); err != nil {
		return fmt.Errorf("failed to create shares alias index: %w", err)
	}
	return nil
}

// tableHasColumn reports whether table/column exists in the current schema.
func tableHasColumn(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, fmt.Errorf("failed to inspect table %s: %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
			return false, fmt.Errorf("failed to scan table_info(%s): %w", table, err)
		}
		if name == column {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("error iterating table_info(%s): %w", table, err)
	}
	return false, nil
}
