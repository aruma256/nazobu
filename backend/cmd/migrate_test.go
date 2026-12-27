package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aruma256/nazobu/backend/internal/config"
)

func TestMigrateRequiringExistingDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "db", "nazobu.db")
	required := config.Config{DBPath: path, DBRequireExisting: true}

	if _, err := migrate(ctx, required); err == nil {
		t.Error("DB がないのに成功した")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate(ctx, required); err == nil {
		t.Error("DB が空なのに成功した")
	}

	if _, err := migrate(ctx, config.Config{DBPath: path}); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate(ctx, required); err != nil {
		t.Errorf("移行済みの DB で失敗した: %v", err)
	}
}
