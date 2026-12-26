package logging

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnableFile(t *testing.T) {
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })

	path := filepath.Join(t.TempDir(), "logs", "backend.log")
	if err := EnableFile(path); err != nil {
		t.Fatal(err)
	}
	slog.Info("hello")

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"msg":"hello"`) {
		t.Fatalf("ログがファイルに無い: %q", got)
	}
}

func TestEnableFileUnwritable(t *testing.T) {
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })

	// ディレクトリはファイルとして開けない。
	if err := EnableFile(t.TempDir()); err == nil {
		t.Fatal("エラーになるべき")
	}
	if slog.Default() != old {
		t.Fatal("失敗時は出力先を変えないこと")
	}
}

func TestRotateRemovesExpiredBackups(t *testing.T) {
	dir := t.TempDir()
	backup := func(age time.Duration) string {
		return filepath.Join(dir, "backend-"+time.Now().UTC().Add(-age).Format("2006-01-02T15-04-05.000")+".log.gz")
	}
	expired := backup((fileMaxAgeDays + 1) * 24 * time.Hour)
	kept := backup((fileMaxAgeDays - 1) * 24 * time.Hour)
	for _, p := range []string{expired, kept} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	file := newRotatingFile(filepath.Join(dir, "backend.log"))
	t.Cleanup(func() { _ = file.Close() })
	if _, err := file.Write([]byte("line\n")); err != nil {
		t.Fatal(err)
	}
	if err := file.Rotate(); err != nil {
		t.Fatal(err)
	}

	// 削除と圧縮は別 goroutine で行われる。期限切れ・圧縮前が消え、期限内と今回分の .gz が残るのを待つ。
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, expiredErr := os.Stat(expired)
		gz, _ := filepath.Glob(filepath.Join(dir, "*.gz"))
		plain, _ := filepath.Glob(filepath.Join(dir, "backend-*.log"))
		if os.IsNotExist(expiredErr) && len(gz) == 2 && len(plain) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("整理されない: expired=%v gz=%v plain=%v", expiredErr, gz, plain)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("期限内のファイルが消えた: %v", err)
	}
}

func TestUntilNextRotation(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	for _, tt := range []struct {
		now  time.Time
		want time.Duration
	}{
		{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 24 * time.Hour},
		{time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC), time.Minute},
		{time.Date(2026, 1, 1, 8, 0, 0, 0, jst), time.Hour},
	} {
		if got := untilNextRotation(tt.now); got != tt.want {
			t.Errorf("untilNextRotation(%v) = %v, want %v", tt.now, got, tt.want)
		}
	}
}
