package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aruma256/nazobu/backend/internal/db"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func newTestStore(t *testing.T, now time.Time) *Store {
	t.Helper()
	store := NewStore(testdb.Open(t), filepath.Join(t.TempDir(), "backup"))
	store.now = func() time.Time { return now }
	return store
}

func addRecruitment(t *testing.T, conn *sql.DB, id string) {
	t.Helper()
	if _, err := conn.Exec("INSERT INTO recruitments (id, message, created_by_subject, created_at) VALUES (?, 'm', 's', ?)", id, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func recruitmentCount(t *testing.T, path string) int {
	t.Helper()
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	var n int
	if err := conn.QueryRow("SELECT COUNT(*) FROM recruitments").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDailyBackupIsCreatedOncePerJSTDate(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t, time.Date(2026, 12, 27, 14, 59, 0, 0, time.UTC))
	addRecruitment(t, store.conn, "1")
	if err := store.createDailyIfMissing(ctx); err != nil {
		t.Fatal(err)
	}
	addRecruitment(t, store.conn, "2")
	if err := store.createDailyIfMissing(ctx); err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC) }
	if err := store.createDailyIfMissing(ctx); err != nil {
		t.Fatal(err)
	}

	if got, want := fileNames(t, store.dir), []string{"nazobu-20261227.db", "nazobu-20261228.db"}; !slices.Equal(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	if first, second := recruitmentCount(t, filepath.Join(store.dir, "nazobu-20261227.db")), recruitmentCount(t, filepath.Join(store.dir, "nazobu-20261228.db")); first != 1 || second != 2 {
		t.Errorf("件数 = %d, %d, want 1, 2", first, second)
	}
}

func TestBackupBeforeMigrationKeepsFirstCopy(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t, time.Date(2026, 12, 28, 3, 0, 0, 0, jst))
	if err := store.CreateBeforeMigration(ctx, 1); err != nil {
		t.Fatal(err)
	}
	addRecruitment(t, store.conn, "失敗したマイグレーションによる変更")
	if err := store.CreateBeforeMigration(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if n := recruitmentCount(t, filepath.Join(store.dir, "nazobu-20261228-before-migration-v1.db")); n != 0 {
		t.Error("適用前のバックアップが上書きされた")
	}
}

func TestBackupRetainsLatestSevenDates(t *testing.T) {
	store := newTestStore(t, time.Date(2026, 12, 28, 3, 0, 0, 0, jst))
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	unrelated := []string{"memo.txt", "nazobu-20200101-keep.db"}
	expired := []string{"nazobu-20261101.db", "nazobu-20261101-before-migration-v1.db"}
	retained := []string{
		"nazobu-20261102-before-migration-v2.db", "nazobu-20261102.db", "nazobu-20261103.db", "nazobu-20261104.db",
		"nazobu-20261105.db", "nazobu-20261106.db", "nazobu-20261107.db",
	}
	for _, name := range slices.Concat(unrelated, expired, retained, []string{unfinishedFile}) {
		if err := os.WriteFile(filepath.Join(store.dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.createDailyIfMissing(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := slices.Concat(unrelated, retained, []string{"nazobu-20261228.db"})
	slices.Sort(want)
	if got := fileNames(t, store.dir); !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestFailedBackupKeepsExistingBackups(t *testing.T) {
	store := newTestStore(t, time.Date(2026, 12, 28, 3, 0, 0, 0, jst))
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.dir, "nazobu-20260101.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.createDailyIfMissing(context.Background()); err == nil {
		t.Error("DB が閉じているのに成功した")
	}
	if got, want := fileNames(t, store.dir), []string{"nazobu-20260101.db"}; !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func TestVerifyRejectsCorruptedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.db")
	if err := os.WriteFile(path, []byte("SQLite ではない内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verify(context.Background(), path); err == nil {
		t.Error("壊れたファイルを正常と判定した")
	}
}
