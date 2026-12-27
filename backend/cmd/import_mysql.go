package cmd

import (
	"log/slog"
	"os"

	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/db"
	"github.com/aruma256/nazobu/backend/internal/mysqlimport"
	"github.com/spf13/cobra"
)

var importMySQLCmd = &cobra.Command{
	Use:   "import-mysql",
	Short: "旧 MySQL の全データを空の SQLite に取り込む（移行時に 1 回だけ使う。接続先は DB_HOST などの環境変数）",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		source, err := mysqlimport.OpenSource(
			os.Getenv("DB_HOST"), os.Getenv("DB_PORT"), os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD"), os.Getenv("DB_NAME"),
		)
		if err != nil {
			return err
		}
		defer func() { _ = source.Close() }()

		target, err := db.OpenOrCreate(config.Load().DBPath)
		if err != nil {
			return err
		}
		defer func() { _ = target.Close() }()
		if err := db.Migrate(ctx, target); err != nil {
			return err
		}

		reports, err := mysqlimport.Import(ctx, source, target)
		if err != nil {
			slog.ErrorContext(ctx, "import failed", "reason", err.Error())
			return err
		}
		for _, r := range reports {
			slog.InfoContext(ctx, "table imported", "table", r.Table, "rows", r.Rows)
			if r.CreatedAtMismatchesUUIDv7 > 0 {
				slog.WarnContext(ctx, "created_at does not match UUIDv7 time", "table", r.Table, "rows", r.CreatedAtMismatchesUUIDv7)
			}
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(importMySQLCmd)
}
