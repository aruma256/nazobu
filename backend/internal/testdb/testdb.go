package testdb

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/aruma256/nazobu/backend/internal/db"
)

func Open(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := db.OpenOrCreate(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("テスト DB を開けない: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	return conn
}
