package sqlite

import (
	"database/sql/driver"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
	driverSQLite "modernc.org/sqlite"
)

// Search and ordering use the same Unicode behavior across browser locales.
func init() {
	// SQLite's lower() handles only ASCII. IAM searches preserve accents.
	driverSQLite.MustRegisterDeterministicScalarFunction("unicode_lower", 1, func(_ *driverSQLite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, _ := args[0].(string)
		return strings.ToLower(text), nil
	})
	driverSQLite.MustRegisterDeterministicScalarFunction("search_text", 1, func(_ *driverSQLite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, _ := args[0].(string)
		return strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Mn, r) {
				return -1
			}
			return unicode.ToLower(r)
		}, norm.NFD.String(text)), nil
	})
	var mutex sync.Mutex
	ordering := collate.New(language.Und, collate.Numeric)
	driverSQLite.MustRegisterCollationUtf8("human_order", func(left, right string) int {
		mutex.Lock()
		defer mutex.Unlock()
		return ordering.CompareString(left, right)
	})
}
