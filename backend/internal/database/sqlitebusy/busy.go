package sqlitebusy

import (
	"errors"
	"fmt"
	"strings"
)

// DefaultBusyTimeoutMs is how long SQLite waits on SQLITE_BUSY before failing an operation.
const DefaultBusyTimeoutMs = 5000

// ErrBusy is returned when an operation could not complete because the database was busy or locked.
var ErrBusy = errors.New("sqlite database is busy or locked")

// WithBusyTimeout appends the busy_timeout connection parameter to dsn so that
// every connection in the pool honors the timeout. Both supported drivers
// (modernc.org/sqlite) applies the parameter at
// connection-open time, unlike a one-off PRAGMA which only configures the
// single connection that database/sql happens to pick.
func WithBusyTimeout(dsn string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	return fmt.Sprintf("%s%s_busy_timeout=%d", dsn, separator, DefaultBusyTimeoutMs)
}

// WithForeignKeys appends the foreign_keys pragma connection parameter so every
// pooled connection enforces referential integrity (modernc.org/sqlite syntax).
func WithForeignKeys(dsn string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	return fmt.Sprintf("%s%s_pragma=foreign_keys(1)", dsn, separator)
}

// IsBusyOrLocked reports whether err is SQLITE_BUSY or SQLITE_LOCKED from the
// configured SQLite driver, classified by the driver's result code rather than
// error text.
func IsBusyOrLocked(err error) bool {
	return err != nil && isBusyOrLocked(err)
}

// Wrap returns err wrapped with ErrBusy when the underlying error is busy/locked.
// The original error is retained so callers can still inspect the driver result code.
func Wrap(err error) error {
	if err == nil || !IsBusyOrLocked(err) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrBusy, err)
}
