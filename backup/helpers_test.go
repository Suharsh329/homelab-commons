package backup_test

import (
	"database/sql"

	_ "modernc.org/sqlite"
)

func openTestDB(path string) (*sql.DB, error) {
	return sql.Open("sqlite", path)
}
