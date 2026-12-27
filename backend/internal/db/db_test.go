package db

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func openMigrated(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := OpenOrCreate(filepath.Join(t.TempDir(), "a b?c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestOpenDoesNotCreateDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	if conn, err := Open(path); err == nil {
		_ = conn.Close()
		t.Error("存在しない DB を開けてしまう")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("DB ファイルが作られた: %v", err)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	conn := openMigrated(t)
	if err := Migrate(context.Background(), conn); err != nil {
		t.Errorf("2 回目の Migrate: %v", err)
	}
}

func TestTimeIsStoredAsUTCText(t *testing.T) {
	conn := openMigrated(t)
	jst := time.FixedZone("Asia/Tokyo", 9*60*60)
	at := time.Date(2026, 8, 1, 8, 30, 0, 0, jst)
	if _, err := conn.Exec("INSERT INTO recruitments (id, message, created_by_subject, created_at) VALUES ('r', 'm', 's', ?)", at); err != nil {
		t.Fatal(err)
	}

	var stored string
	if err := conn.QueryRow("SELECT CAST(created_at AS TEXT) FROM recruitments").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if want := "2026-07-31 23:30:00+00:00"; stored != want {
		t.Errorf("保存値 = %q, want %q", stored, want)
	}
	var got time.Time
	if err := conn.QueryRow("SELECT created_at FROM recruitments WHERE created_at = ?", at.UTC()).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if !got.Equal(at) {
		t.Errorf("読み出し = %v, want %v", got, at)
	}
}

func TestConstraintViolations(t *testing.T) {
	conn := openMigrated(t)
	insertEvent := "INSERT INTO events (id, title, url, discord_spoiler_channel_id, created_at, updated_at) VALUES (?, 't', ?, ?, 'now', 'now')"
	if _, err := conn.Exec(insertEvent, "1", "u1", "c1"); err != nil {
		t.Fatal(err)
	}

	_, err := conn.Exec(insertEvent, "2", "u1", "c2")
	if !IsUniqueViolation(err, "events.url") {
		t.Errorf("url の重複を検出できない: %v", err)
	}
	_, err = conn.Exec(insertEvent, "2", "u2", "c1")
	if IsUniqueViolation(err, "events.url") || !IsUniqueViolation(err, "events.discord_spoiler_channel_id") {
		t.Errorf("チャンネル ID の重複を url と区別できない: %v", err)
	}
	_, err = conn.Exec("INSERT INTO recruitment_participants (recruitment_id, subject, created_at) VALUES ('none', 's', 'now')")
	if !IsForeignKeyViolation(err) {
		t.Errorf("外部キー違反を検出できない: %v", err)
	}
}
