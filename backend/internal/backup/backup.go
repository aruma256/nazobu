package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const (
	retainedDates   = 7
	checkInterval   = time.Hour
	dateLayout      = "20060102"
	unfinishedFile  = ".unfinished.db"
	directoryAccess = 0o755
)

var (
	jst             = time.FixedZone("Asia/Tokyo", 9*60*60)
	fileNamePattern = regexp.MustCompile(`^nazobu-(\d{8})(?:-before-migration-v\d+)?\.db$`)
)

type Store struct {
	conn *sql.DB
	dir  string
	now  func() time.Time
}

func NewStore(conn *sql.DB, dir string) *Store {
	return &Store{conn: conn, dir: dir, now: time.Now}
}

func (s *Store) RunDaily(ctx context.Context) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		if err := s.createDailyIfMissing(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "backup failed", "kind", "daily")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Store) createDailyIfMissing(ctx context.Context) error {
	return s.createIfMissing(ctx, "daily", fmt.Sprintf("nazobu-%s.db", s.today()))
}

func (s *Store) CreateBeforeMigration(ctx context.Context, currentVersion int64) error {
	return s.createIfMissing(ctx, "before_migration", fmt.Sprintf("nazobu-%s-before-migration-v%d.db", s.today(), currentVersion))
}

func (s *Store) createIfMissing(ctx context.Context, kind, name string) error {
	if _, err := os.Stat(filepath.Join(s.dir, name)); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.create(ctx, name); err != nil {
		return err
	}
	slog.InfoContext(ctx, "backup created", "kind", kind)
	return nil
}

func (s *Store) today() string {
	return s.now().In(jst).Format(dateLayout)
}

func (s *Store) create(ctx context.Context, name string) error {
	if err := os.MkdirAll(s.dir, directoryAccess); err != nil {
		return err
	}
	unfinished := filepath.Join(s.dir, unfinishedFile)
	// VACUUM INTO は、書き込み先に空でないファイルがあると失敗する。
	if err := os.Remove(unfinished); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := s.conn.ExecContext(ctx, "VACUUM INTO ?", unfinished); err != nil {
		return fmt.Errorf("コピーの作成に失敗: %w", err)
	}
	if err := verify(ctx, unfinished); err != nil {
		return fmt.Errorf("コピーの検査に失敗: %w", err)
	}
	// VACUUM INTO は書き込み先を fsync しない。
	if err := syncToDisk(unfinished); err != nil {
		return err
	}
	if err := os.Rename(unfinished, filepath.Join(s.dir, name)); err != nil {
		return err
	}
	if err := syncToDisk(s.dir); err != nil {
		return err
	}
	return s.deleteExpired()
}

func verify(ctx context.Context, path string) error {
	conn, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?mode=ro")
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	var result string
	if err := conn.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("integrity_check が ok を返さない")
	}
	return nil
}

func syncToDisk(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func (s *Store) deleteExpired() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	namesByDate := make(map[string][]string)
	for _, entry := range entries {
		if match := fileNamePattern.FindStringSubmatch(entry.Name()); match != nil {
			namesByDate[match[1]] = append(namesByDate[match[1]], entry.Name())
		}
	}
	dates := slices.Sorted(maps.Keys(namesByDate))
	for _, date := range dates[:max(0, len(dates)-retainedDates)] {
		for _, name := range namesByDate[date] {
			if err := os.Remove(filepath.Join(s.dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}
