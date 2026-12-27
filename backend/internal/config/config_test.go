package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	for _, key := range []string{
		"HTTP_ADDR", "FRONTEND_URL", "COOKIE_SECURE", "LOG_FILE",
		"DB_PATH", "DB_REQUIRE_EXISTING", "BACKUP_DIR",
		"DISCORD_CLIENT_ID", "DISCORD_CLIENT_SECRET", "DISCORD_REDIRECT_URL",
		"DISCORD_BOT_TOKEN", "DISCORD_PUBLIC_KEY", "DISCORD_GUILD_ID", "DISCORD_SPOILER_CATEGORY_ID",
		"DISCORD_REMINDER_CHANNEL_ID", "DISCORD_RECRUIT_CHANNEL_ID",
	} {
		t.Setenv(key, "")
	}

	want := Config{
		HTTPAddr:    ":8080",
		FrontendURL: "http://localhost:3000",
		DBPath:      "nazobu.db",
		Discord:     DiscordConfig{RedirectURL: "http://localhost:3000/auth/discord/callback"},
	}
	if got := Load(); got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadOverridden(t *testing.T) {
	for key, value := range map[string]string{
		"HTTP_ADDR":                   ":9000",
		"FRONTEND_URL":                "https://example.com",
		"COOKIE_SECURE":               "true",
		"LOG_FILE":                    "/var/log/backend.log",
		"DB_PATH":                     "/data/prod.db",
		"DB_REQUIRE_EXISTING":         "true",
		"BACKUP_DIR":                  "/data/backup",
		"DISCORD_CLIENT_ID":           "cid",
		"DISCORD_CLIENT_SECRET":       "csecret",
		"DISCORD_REDIRECT_URL":        "https://example.com/cb",
		"DISCORD_BOT_TOKEN":           "bot-token",
		"DISCORD_PUBLIC_KEY":          "public-key",
		"DISCORD_GUILD_ID":            "guild-id",
		"DISCORD_SPOILER_CATEGORY_ID": "category-id",
		"DISCORD_REMINDER_CHANNEL_ID": "reminder-channel-id",
		"DISCORD_RECRUIT_CHANNEL_ID":  "recruit-channel-id",
	} {
		t.Setenv(key, value)
	}

	want := Config{
		HTTPAddr:          ":9000",
		FrontendURL:       "https://example.com",
		CookieSecure:      true,
		LogFile:           "/var/log/backend.log",
		DBPath:            "/data/prod.db",
		DBRequireExisting: true,
		BackupDir:         "/data/backup",
		Discord: DiscordConfig{
			ClientID:          "cid",
			ClientSecret:      "csecret",
			RedirectURL:       "https://example.com/cb",
			BotToken:          "bot-token",
			PublicKey:         "public-key",
			GuildID:           "guild-id",
			SpoilerCategoryID: "category-id",
			ReminderChannelID: "reminder-channel-id",
			RecruitChannelID:  "recruit-channel-id",
		},
	}
	if got := Load(); got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestCookieSecureOnlyExactlyTrue(t *testing.T) {
	for _, value := range []string{"TRUE", "1", "yes", "false"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("COOKIE_SECURE", value)
			if Load().CookieSecure {
				t.Errorf("COOKIE_SECURE=%q で CookieSecure = true", value)
			}
		})
	}
}
