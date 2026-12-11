package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// allowBodyType widens the CHECK constraint on request.body_type. SQLite
// cannot alter a constraint; widening one changes no row, so the table's
// definition is rewritten in place, as the SQLite documentation describes
// for such changes (https://sqlite.org/lang_altertable.html, "otherchanges"),
// rather than copying the table with its triggers and keys.
func allowBodyType(kind string) migration {
	return func(ctx context.Context, tx *sql.Tx) error {
		var def string
		if err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = 'request'`).Scan(&def); err != nil {
			return err
		}
		const last = `'binary')`
		if !strings.Contains(def, last) {
			return fmt.Errorf("request.body_type: constraint not found")
		}
		widened := strings.Replace(def, last, `'binary','`+kind+`')`, 1)
		var version int
		if err := tx.QueryRowContext(ctx, `PRAGMA schema_version`).Scan(&version); err != nil {
			return err
		}
		for _, s := range []string{`PRAGMA writable_schema = ON`} {
			if _, err := tx.ExecContext(ctx, s); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sqlite_schema SET sql = ? WHERE type = 'table' AND name = 'request'`, widened); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA schema_version = %d`, version+1)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `PRAGMA writable_schema = OFF`)
		return err
	}
}
