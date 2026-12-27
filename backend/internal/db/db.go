package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pressly/goose/v3"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

func Open(path string) (*sql.DB, error) {
	return open(path, "rw")
}

func OpenOrCreate(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return open(path, "rwc")
}

func open(path, mode string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", dsn(path, mode))
	if err != nil {
		return nil, fmt.Errorf("sql.Open: %w", err)
	}
	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("DB を開けない: %w", err)
	}
	return conn, nil
}

func dsn(path, mode string) string {
	params := url.Values{
		"mode":    {mode},
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)"},
		// DEFERRED だと、読み取り後に書き込みへ昇格するトランザクションが busy_timeout を待たずに SQLITE_BUSY で失敗しうる。
		"_txlock": {"immediate"},
		// SQLite に日時型はなく文字列として比較されるため、書式とタイムゾーンを 1 つに固定する。
		"_time_format": {"sqlite"},
		"_timezone":    {"UTC"},
	}
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + params.Encode()
}

type Migrator struct {
	provider *goose.Provider
}

func NewMigrator(conn *sql.DB) (*Migrator, error) {
	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, err
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, conn, migrations)
	if err != nil {
		return nil, fmt.Errorf("マイグレーションの準備に失敗: %w", err)
	}
	return &Migrator{provider: provider}, nil
}

func (m *Migrator) CurrentVersion(ctx context.Context) (int64, error) {
	return m.provider.GetDBVersion(ctx)
}

func (m *Migrator) HasPending(ctx context.Context) (bool, error) {
	return m.provider.HasPending(ctx)
}

func (m *Migrator) Up(ctx context.Context) error {
	if _, err := m.provider.Up(ctx); err != nil {
		return fmt.Errorf("マイグレーションの適用に失敗: %w", err)
	}
	return nil
}

func Migrate(ctx context.Context, conn *sql.DB) error {
	migrator, err := NewMigrator(conn)
	if err != nil {
		return err
	}
	return migrator.Up(ctx)
}

func IsUniqueViolation(err error, tableColumn string) bool {
	return hasCode(err, sqlite3.SQLITE_CONSTRAINT_UNIQUE) &&
		strings.Contains(err.Error(), "UNIQUE constraint failed: "+tableColumn+" ")
}

func IsForeignKeyViolation(err error) bool {
	return hasCode(err, sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY)
}

func hasCode(err error, code int) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == code
}
