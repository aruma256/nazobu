package cmd

import (
	"log/slog"

	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/db"
	"github.com/aruma256/nazobu/backend/internal/logging"
	"github.com/aruma256/nazobu/backend/internal/server"
	"github.com/spf13/cobra"
)

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "HTTP サーバを起動する",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.Load()
		if cfg.LogFile != "" {
			if err := logging.EnableFile(cfg.LogFile); err != nil {
				// ログの保存に失敗しても、サービスは標準エラーへの出力だけで続ける。
				slog.ErrorContext(cmd.Context(), "log file disabled", "reason", "cannot_open")
			}
		}

		conn, err := db.Open(cfg.DB)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()

		return server.Run(cmd.Context(), cfg, conn)
	},
}
