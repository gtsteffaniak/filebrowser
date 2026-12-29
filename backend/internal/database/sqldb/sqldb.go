package sqldb

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqlitebusy"
	"github.com/gtsteffaniak/go-logger/logger"
	// SQLite driver is imported in driver_cgo.go or driver_nocgo.go based on build tags
)

// SQLStore provides access to the SQLite database
type SQLStore struct {
	db *sql.DB
}

// NewSQLStoreOpts configures NewSQLStoreWithOptions.
type NewSQLStoreOpts struct {
	// SkipQuickSetup skips creating the default admin user. Use when users will be
	SkipQuickSetup bool
}

// NewSQLStore creates a new SQLStore and initializes the database
func NewSQLStore(dbPath string) (*SQLStore, bool, error) {
	return NewSQLStoreWithOptions(dbPath, NewSQLStoreOpts{})
}

// NewSQLStoreWithOptions creates a new SQLStore with optional behavior (see NewSQLStoreOpts).
func NewSQLStoreWithOptions(dbPath string, opts NewSQLStoreOpts) (*SQLStore, bool, error) {
	// Check if database exists BEFORE opening it
	existingDb := dbExists(dbPath)

	// Ensure parent directory exists
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, existingDb, fmt.Errorf("failed to create database directory: %w", err)
	}

	// Open SQLite database with the appropriate driver.
	// busy_timeout is set in the DSN so every pooled connection honors it.
	// Shared cache is intentionally not used: its table-lock conflicts surface as
	// SQLITE_LOCKED_SHAREDCACHE, which busy_timeout does not wait on, and SQLite
	// discourages the mode. WAL already provides concurrent readers.
	dsn := fmt.Sprintf("file:%s?mode=rwc&_journal_mode=WAL", dbPath)
	db, err := sql.Open(SqliteDriver, sqlitebusy.WithBusyTimeout(dsn))
	if err != nil {
		return nil, existingDb, fmt.Errorf("failed to open database: %w", err)
	}

	// Configure connection pool
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	// Enable foreign keys
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	if err != nil {
		db.Close()
		return nil, existingDb, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// Create schema if needed
	err = createSchema(db)
	if err != nil {
		db.Close()
		return nil, existingDb, err
	}

	// Initialize or check schema version
	err = initializeSchemaVersion(db)
	if err != nil {
		db.Close()
		return nil, existingDb, err
	}

	// Run migrations if needed
	version, err := getSchemaVersion(db)
	if err != nil {
		db.Close()
		return nil, existingDb, err
	}

	if version < currentSchemaVersion {
		logger.Infof("Running database migrations from version %d to %d", version, currentSchemaVersion)
		err = runMigrations(db, version)
		if err != nil {
			db.Close()
			return nil, existingDb, err
		}
	}

	// The alias column and index are idempotent. Running them on every start keeps fresh
	// databases (which skip migrations) and upgraded databases consistent.
	if err = addShareAliasColumn(db); err != nil {
		db.Close()
		return nil, existingDb, err
	}
	if err = ensureThemesSchema(db); err != nil {
		db.Close()
		return nil, existingDb, err
	}

	store := &SQLStore{db: db}

	logger.Debugf("SQLite database initialized at %s", dbPath)

	return store, existingDb, nil
}

// Close closes the database connection
func (s *SQLStore) Close() error {
	return s.db.Close()
}

// DB returns the underlying *sql.DB for advanced operations
func (s *SQLStore) DB() *sql.DB {
	return s.db
}

// dbExists checks if a database file exists
func dbExists(path string) bool {
	stat, err := os.Stat(path)
	if err != nil {
		return false
	}
	return stat.Size() > 0
}

// currentTimestamp returns the current Unix timestamp
func currentTimestamp() int64 {
	return time.Now().Unix()
}

// BeginTx starts a new transaction
func (s *SQLStore) BeginTx() (*sql.Tx, error) {
	return s.db.Begin()
}
