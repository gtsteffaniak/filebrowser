package sql

import (
	"database/sql/driver"

	"golang.org/x/text/unicode/norm"
	"modernc.org/sqlite"
)

const SqliteDriver = "sqlite"

func init() {
	// filebrowser_nfc normalizes text to Unicode NFC so migrations can backfill the
	// normalized search column for existing index databases.
	sqlite.MustRegisterDeterministicScalarFunction("filebrowser_nfc", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, ok := args[0].(string)
		if !ok {
			return args[0], nil
		}
		return norm.NFC.String(s), nil
	})
}
