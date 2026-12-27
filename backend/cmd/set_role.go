package cmd

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/db"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/logging"
	"github.com/spf13/cobra"
)

var (
	setRoleDiscordUserID string
	setRoleRole          string
)

var setRoleCmd = &cobra.Command{
	Use:   "set-role",
	Short: "既存ユーザーの role を変更する（admin / member）",
	RunE: func(cmd *cobra.Command, args []string) error {
		switch setRoleRole {
		case auth.RoleAdmin, auth.RoleMember:
		default:
			return fmt.Errorf("--role は %q もしくは %q のみ受け付ける（指定値: %q）", auth.RoleAdmin, auth.RoleMember, setRoleRole)
		}

		cfg := config.Load()
		conn, err := db.Open(cfg.DBPath)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()

		ctx := cmd.Context()
		q := queries.New(conn)

		userID, err := q.GetUserIDByIdentity(ctx, queries.GetUserIDByIdentityParams{
			Provider: auth.ProviderDiscord,
			Subject:  setRoleDiscordUserID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("指定された Discord user ID %s に対応するユーザーが未登録（先に register-user で登録する必要がある）", setRoleDiscordUserID)
		}
		if err != nil {
			return err
		}

		if err := q.UpdateUserRole(ctx, queries.UpdateUserRoleParams{
			Role: setRoleRole,
			ID:   userID,
			Now:  time.Now(),
		}); err != nil {
			return fmt.Errorf("role の更新に失敗: %w", err)
		}

		slog.InfoContext(ctx, "user role updated", logging.ID("user_id", userID), "role", setRoleRole)
		return nil
	},
}

func init() {
	setRoleCmd.Flags().StringVar(&setRoleDiscordUserID, "discord-user-id", "", "Discord ユーザー ID（Snowflake）")
	setRoleCmd.Flags().StringVar(&setRoleRole, "role", "", "付与する role（admin もしくは member）")
	_ = setRoleCmd.MarkFlagRequired("discord-user-id")
	_ = setRoleCmd.MarkFlagRequired("role")
}
