package cmd

import (
	"log/slog"

	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/db"
	"github.com/spf13/cobra"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "未適用のマイグレーションを DB に適用する",
	RunE: func(cmd *cobra.Command, args []string) error {
		conn, err := db.Open(config.Load().DBPath)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()

		slog.InfoContext(cmd.Context(), "migration started")
		if err := db.Migrate(cmd.Context(), conn); err != nil {
			return err
		}
		slog.InfoContext(cmd.Context(), "migration completed")
		return nil
	},
}
