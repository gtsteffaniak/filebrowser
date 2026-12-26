package sql

import (
	"database/sql/driver"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing/iteminfo"
	"modernc.org/sqlite"
)

const SqliteDriver = "sqlite"

func init() {
	// filebrowser_nfc normalizes text to Unicode NFC and filebrowser_fold returns
	// the case-folded search form so migrations can backfill the derived search
	// columns for existing index databases.
	sqlite.MustRegisterDeterministicScalarFunction("filebrowser_nfc", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, ok := args[0].(string)
		if !ok {
			return args[0], nil
		}
		return iteminfo.NormalizeNameNFC(s), nil
	})
	sqlite.MustRegisterDeterministicScalarFunction("filebrowser_fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, ok := args[0].(string)
		if !ok {
			return args[0], nil
		}
		return iteminfo.FoldNameForSearch(s), nil
	})
}
