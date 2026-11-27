package store

import (
	"database/sql/driver"
	"errors"
	"strings"

	"modernc.org/sqlite"
)

func init() {
	// SQLite's built-in lower only handles ASCII, unlike the GUI's Unicode search.
	sqlite.MustRegisterDeterministicScalarFunction("laz_lower", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if args[0] == nil {
			return nil, nil
		}
		value, ok := args[0].(string)
		if !ok {
			return nil, errors.New("laz_lower expects text")
		}
		return strings.ToLower(value), nil
	})
}
