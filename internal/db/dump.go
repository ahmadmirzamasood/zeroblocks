package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
)

// dumpTables lists every application table, parents before the tables that reference them.
var dumpTables = []string{
	"users", "sessions", "api_tokens", "settings", "audit_logs", "media", "contents",
	"content_revisions", "terms", "content_terms", "menus", "redirects", "templates",
	"comments", "plugins", "webhooks", "webhook_deliveries", "backups",
}

const dumpFormat = 1

// ErrInvalidDump indicates a database dump that cannot be restored by this version.
var ErrInvalidDump = errors.New("invalid database dump")

type databaseDump struct {
	Format int         `json:"format"`
	Schema string      `json:"schema"`
	Tables []tableDump `json:"tables"`
}

type tableDump struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

// DumpPostgres writes a consistent JSON snapshot of every application table to w.
func (d *DB) DumpPostgres(ctx context.Context, w io.Writer) error {
	if d.dialect != DialectPostgres {
		return errors.New("DumpPostgres is only supported for PostgreSQL databases")
	}
	tx, err := d.SQL().BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("beginning dump transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	columns, err := postgresColumns(ctx, tx)
	if err != nil {
		return err
	}
	for name := range columns {
		if !slices.Contains(dumpTables, name) {
			return fmt.Errorf("table %q is not covered by backups", name)
		}
	}
	schema, err := latestMigration()
	if err != nil {
		return err
	}
	dump := databaseDump{Format: dumpFormat, Schema: schema}
	for _, name := range dumpTables {
		table, err := dumpTable(ctx, tx, name, columns[name])
		if err != nil {
			return err
		}
		dump.Tables = append(dump.Tables, table)
	}
	if err := json.NewEncoder(w).Encode(dump); err != nil {
		return fmt.Errorf("writing database dump: %w", err)
	}
	return nil
}

func dumpTable(ctx context.Context, tx *sql.Tx, name string, columns []string) (tableDump, error) {
	table := tableDump{Name: name, Columns: columns, Rows: [][]any{}}
	if len(columns) == 0 {
		return table, fmt.Errorf("table %q does not exist", name)
	}
	// #nosec G202 -- identifiers come from dumpTables and information_schema and are quoted.
	rows, err := tx.QueryContext(ctx, "SELECT "+quoteIdents(columns)+" FROM "+quoteIdent(name))
	if err != nil {
		return table, fmt.Errorf("dumping table %s: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		row := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range row {
			dest[i] = &row[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return table, fmt.Errorf("scanning table %s: %w", name, err)
		}
		table.Rows = append(table.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return table, fmt.Errorf("reading table %s: %w", name, err)
	}
	return table, nil
}

// RestorePostgres replaces the contents of every application table with a dump written by DumpPostgres.
// beforeCommit runs inside the same transaction; if it fails, the database is left unchanged.
func (d *DB) RestorePostgres(ctx context.Context, r io.Reader, beforeCommit func(tx *sql.Tx) error) error {
	if d.dialect != DialectPostgres {
		return errors.New("RestorePostgres is only supported for PostgreSQL databases")
	}
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var dump databaseDump
	if err := dec.Decode(&dump); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidDump, err)
	}
	if dump.Format != dumpFormat {
		return fmt.Errorf("%w: unsupported format %d", ErrInvalidDump, dump.Format)
	}
	schema, err := latestMigration()
	if err != nil {
		return err
	}
	if dump.Schema > schema {
		return fmt.Errorf("%w: it was created by a newer version of ZeroBlocks, upgrade this server first", ErrInvalidDump)
	}

	tx, err := d.SQL().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning restore transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	columns, err := postgresColumns(ctx, tx)
	if err != nil {
		return err
	}
	// #nosec G202 -- identifiers come from the dumpTables constant list and are quoted.
	if _, err := tx.ExecContext(ctx, "TRUNCATE "+quoteIdents(dumpTables)); err != nil {
		return fmt.Errorf("clearing tables before restore: %w", err)
	}
	for _, name := range dumpTables {
		i := slices.IndexFunc(dump.Tables, func(t tableDump) bool { return t.Name == name })
		if i < 0 {
			continue // Added by a migration newer than the backup.
		}
		if err := restoreTable(ctx, tx, dump.Tables[i], columns[name]); err != nil {
			return err
		}
	}
	if beforeCommit != nil {
		if err := beforeCommit(tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing restore: %w", err)
	}
	return nil
}

func restoreTable(ctx context.Context, tx *sql.Tx, table tableDump, known []string) error {
	if len(table.Rows) == 0 {
		return nil
	}
	params := make([]string, len(table.Columns))
	for i, col := range table.Columns {
		if !slices.Contains(known, col) {
			return fmt.Errorf("%w: unknown column %s.%s", ErrInvalidDump, table.Name, col)
		}
		params[i] = fmt.Sprintf("$%d", i+1)
	}
	// #nosec G202 -- the table comes from dumpTables, columns are checked against the live schema, and both are quoted.
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO "+quoteIdent(table.Name)+" ("+quoteIdents(table.Columns)+") VALUES ("+strings.Join(params, ", ")+")")
	if err != nil {
		return fmt.Errorf("preparing restore of table %s: %w", table.Name, err)
	}
	defer func() { _ = stmt.Close() }()
	for _, row := range table.Rows {
		if len(row) != len(table.Columns) {
			return fmt.Errorf("%w: malformed row in table %s", ErrInvalidDump, table.Name)
		}
		for i, v := range row {
			if n, ok := v.(json.Number); ok {
				if row[i], err = n.Int64(); err != nil {
					return fmt.Errorf("%w: non-integer number in table %s", ErrInvalidDump, table.Name)
				}
			}
		}
		if _, err := stmt.ExecContext(ctx, row...); err != nil {
			return fmt.Errorf("restoring table %s: %w", table.Name, err)
		}
	}
	return nil
}

// postgresColumns returns the columns of every application table in the current schema.
func postgresColumns(ctx context.Context, tx *sql.Tx) (map[string][]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT c.table_name, c.column_name
		FROM information_schema.columns c
		INNER JOIN information_schema.tables t
			ON t.table_schema = c.table_schema AND t.table_name = c.table_name
		WHERE c.table_schema = current_schema() AND t.table_type = 'BASE TABLE'
			AND c.table_name <> 'schema_migrations'
		ORDER BY c.table_name, c.ordinal_position`)
	if err != nil {
		return nil, fmt.Errorf("listing database columns: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string][]string)
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return nil, fmt.Errorf("scanning database columns: %w", err)
		}
		out[table] = append(out[table], column)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading database columns: %w", err)
	}
	return out, nil
}

func latestMigration() (string, error) {
	names, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil || len(names) == 0 {
		return "", fmt.Errorf("listing embedded migrations: %w", err)
	}
	return strings.TrimPrefix(slices.Max(names), "migrations/"), nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func quoteIdents(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = quoteIdent(name)
	}
	return strings.Join(quoted, ", ")
}

// EditSQLiteFile migrates the standalone SQLite database at path and runs fn on it in a transaction.
func EditSQLiteFile(ctx context.Context, path string, fn func(tx *sql.Tx) error) (err error) {
	sqlDB, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		return fmt.Errorf("opening sqlite file: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	defer func() {
		// Closing the last connection folds the write-ahead log back into the main file.
		if closeErr := sqlDB.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("closing sqlite file: %w", closeErr)
		}
	}()
	d := &DB{sqlDB: sqlDB, dialect: DialectSQLite, sqlitePath: path}
	if err := d.Migrate(ctx); err != nil {
		return fmt.Errorf("migrating sqlite file: %w", err)
	}
	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning sqlite transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing sqlite transaction: %w", err)
	}
	return nil
}
