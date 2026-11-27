package archive

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func makeTestTransaction(t *testing.T) (string, *sql.Tx) {
	t.Helper()
	root := t.TempDir()
	if err := Init(root); err != nil { t.Fatal(err) }
	db, err := openDatabase(getDBPath(root), dbOpts{immediateTransactions: true})
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { db.Close() })
	tx, err := db.Begin()
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { tx.Rollback() })
	return root, tx
}

func executeSQL(t *testing.T, archivePath, query string, args ...any) {
	t.Helper()
	db, err := openDatabase(getDBPath(archivePath), dbOpts{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("starting SQL transaction in archive %q: %v", archivePath, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(query, args...); err != nil {
		t.Fatalf("executing SQL in archive %q: %v", archivePath, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("committing SQL transaction in archive %q: %v", archivePath, err)
	}
}

// snapshotDatabase captures user schema definitions and table contents.
// Row order is ignored; SQLite's internal tables and physical file layout are excluded.
func snapshotDatabase(t *testing.T, archivePath string) string {
	t.Helper()
	db, err := openDatabase(getDBPath(archivePath), dbOpts{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil { t.Fatal(err) }
	defer tx.Rollback()

	rows, err := tx.Query(`
		SELECT type, name, sql FROM sqlite_schema
		WHERE name NOT GLOB 'sqlite_*'
		ORDER BY type, name
	`)
	if err != nil { t.Fatal(err) }
	defer rows.Close()

	var snapshot strings.Builder
	var tables []string
	for rows.Next() {
		var kind, name, definition string
		if err := rows.Scan(&kind, &name, &definition); err != nil { t.Fatal(err) }
		fmt.Fprintf(&snapshot, "%s %q: %q\n", kind, name, definition)
		if kind == "table" { tables = append(tables, name) }
	}
	if err := rows.Err(); err != nil { t.Fatal(err) }
	if err := rows.Close(); err != nil { t.Fatal(err) }

	for _, table := range tables {
		fmt.Fprintf(&snapshot, "rows in %q:\n", table)
		for _, row := range snapshotTable(t, tx, table) {
			fmt.Fprintln(&snapshot, row)
		}
	}
	return snapshot.String()
}

func snapshotTable(t *testing.T, tx *sql.Tx, table string) []string {
	t.Helper()
	// Table names are SQL identifiers, so quote them rather than using a value parameter.
	quotedTable := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
	rows, err := tx.Query("SELECT * FROM " + quotedTable)
	if err != nil { t.Fatal(err) }
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil { t.Fatal(err) }

	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}

	var records []string
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil { t.Fatal(err) }
		cells := make([]string, len(values))
		for i, value := range values {
			// Preserve types: integer 1, real 1.0, text "1", and blobs are distinct.
			cells[i] = fmt.Sprintf("%T:%#v", value, value)
		}
		records = append(records, strings.Join(cells, ", "))
	}
	if err := rows.Err(); err != nil { t.Fatal(err) }
	slices.Sort(records)
	return records
}

func TestSnapshotDatabaseIgnoresRowOrder(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	// The quoted table name also exercises SQL identifier escaping.
	executeSQL(t, root, `
		CREATE TABLE "snapshot ""values" (value);
		INSERT INTO "snapshot ""values"
		VALUES (1), (1.0), ('one'), (X'00FF'), (NULL);
	`)
	before := snapshotDatabase(t, root)

	executeSQL(t, root, `
		DELETE FROM "snapshot ""values";
		INSERT INTO "snapshot ""values"
		VALUES (NULL), (X'00FF'), ('one'), (1.0), (1);
	`)

	after := snapshotDatabase(t, root)
	if after != before {
		t.Errorf("reordering identical rows changed the snapshot:\nbefore:\n%safter:\n%s",
			before, after)
	}
}

func TestSnapshotDatabaseDetectsChanges(t *testing.T) {
	cases := []struct {
		name      string
		changeSQL string
	}{
		{
			name:      "Detect inserted rows",
			changeSQL: "INSERT INTO snapshot_values VALUES ('additional')",
		}, {
			name:      "Detect updates without a row count change",
			changeSQL: "UPDATE snapshot_values SET value = 'changed'",
		}, {
			name:      "Distinguish text from an integer with the same representation",
			changeSQL: "UPDATE snapshot_values SET value = 1",
		}, {
			name:      "Detect deleted rows",
			changeSQL: "DELETE FROM snapshot_values",
		}, {
			name:      "Detect schema changes without a data change",
			changeSQL: "CREATE INDEX snapshot_index ON snapshot_values(value)",
		}, {
			name:      "Detect an additional empty table",
			changeSQL: "CREATE TABLE additional_table (value)",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := Init(root); err != nil {
				t.Fatal(err)
			}
			executeSQL(t, root, `
				CREATE TABLE snapshot_values (value);
				INSERT INTO snapshot_values VALUES ('1');
			`)
			before := snapshotDatabase(t, root)

			executeSQL(t, root, test.changeSQL)

			after := snapshotDatabase(t, root)
			if after == before { t.Error("database change was missing from the snapshot") }
		})
	}
}
