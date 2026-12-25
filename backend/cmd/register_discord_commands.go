package cmd

import (
	"fmt"
	"log/slog"

	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/discord"
	"github.com/aruma256/nazobu/backend/internal/recruit"
	"github.com/spf13/cobra"
)

var registerDiscordCommandsCmd = &cobra.Command{
	Use:   "register-discord-commands",
	Short: "Discord サーバーにスラッシュコマンド（/joinus）を登録する。定義を変えたときだけ再実行する",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.Load().Discord
		client := discord.NewClient(nil, cfg.BotToken, cfg.GuildID, cfg.SpoilerCategoryID)
		// Discord の application ID は OAuth の Client ID と同じ値。
		if err := client.RegisterGuildCommand(cmd.Context(), cfg.ClientID, recruit.Command); err != nil {
			return fmt.Errorf("コマンド登録に失敗: %w", err)
		}
		slog.InfoContext(cmd.Context(), "discord commands registered")
		return nil
	},
}
