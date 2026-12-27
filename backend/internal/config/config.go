package config

import "os"

type Config struct {
	HTTPAddr          string
	FrontendURL       string
	CookieSecure      bool
	LogFile           string
	DBPath            string
	DBRequireExisting bool
	BackupDir         string
	Discord           DiscordConfig
}

type DiscordConfig struct {
	ClientID          string
	ClientSecret      string
	RedirectURL       string
	BotToken          string
	PublicKey         string
	GuildID           string
	SpoilerCategoryID string
	ReminderChannelID string
	RecruitChannelID  string
}

func Load() Config {
	return Config{
		HTTPAddr:          env("HTTP_ADDR", ":8080"),
		FrontendURL:       env("FRONTEND_URL", "http://localhost:3000"),
		CookieSecure:      env("COOKIE_SECURE", "false") == "true",
		LogFile:           env("LOG_FILE", ""),
		DBPath:            env("DB_PATH", "nazobu.db"),
		DBRequireExisting: env("DB_REQUIRE_EXISTING", "false") == "true",
		BackupDir:         env("BACKUP_DIR", ""),
		Discord: DiscordConfig{
			ClientID:          env("DISCORD_CLIENT_ID", ""),
			ClientSecret:      env("DISCORD_CLIENT_SECRET", ""),
			RedirectURL:       env("DISCORD_REDIRECT_URL", "http://localhost:3000/auth/discord/callback"),
			BotToken:          env("DISCORD_BOT_TOKEN", ""),
			PublicKey:         env("DISCORD_PUBLIC_KEY", ""),
			GuildID:           env("DISCORD_GUILD_ID", ""),
			SpoilerCategoryID: env("DISCORD_SPOILER_CATEGORY_ID", ""),
			ReminderChannelID: env("DISCORD_REMINDER_CHANNEL_ID", ""),
			RecruitChannelID:  env("DISCORD_RECRUIT_CHANNEL_ID", ""),
		},
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
