package cmd

import (
	"context"
	"errors"
	"log/slog"

	"github.com/aruma256/nazobu/backend/internal/backup"
	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/db"
	"github.com/spf13/cobra"
)

var errDatabaseIsEmpty = errors.New("DB_REQUIRE_EXISTING が true だが、DB にスキーマがない")

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "未適用のマイグレーションを DB に適用する",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		slog.InfoContext(ctx, "migration started")
		if stage, err := migrate(ctx, config.Load()); err != nil {
			slog.ErrorContext(ctx, "migration failed", "stage", stage)
			return err
		}
		slog.InfoContext(ctx, "migration completed")
		return nil
	},
}

func migrate(ctx context.Context, cfg config.Config) (stage string, err error) {
	open := db.OpenOrCreate
	if cfg.DBRequireExisting {
		open = db.Open
	}
	conn, err := open(cfg.DBPath)
	if err != nil {
		return "open_database", err
	}
	defer func() { _ = conn.Close() }()

	migrator, err := db.NewMigrator(conn)
	if err != nil {
		return "prepare", err
	}
	version, err := migrator.CurrentVersion(ctx)
	if err != nil {
		return "check_version", err
	}
	if version == 0 && cfg.DBRequireExisting {
		return "check_version", errDatabaseIsEmpty
	}
	pending, err := migrator.HasPending(ctx)
	if err != nil {
		return "check_version", err
	}
	if pending && version > 0 && cfg.BackupDir != "" {
		if err := backup.NewStore(conn, cfg.BackupDir).CreateBeforeMigration(ctx, version); err != nil {
			return "backup", err
		}
	}
	return "apply", migrator.Up(ctx)
}
