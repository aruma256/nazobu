package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	for _, key := range []string{
		"HTTP_ADDR", "FRONTEND_URL", "SCHEMA_PATH", "COOKIE_SECURE", "LOG_FILE",
		"DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD", "DB_NAME",
		"DISCORD_CLIENT_ID", "DISCORD_CLIENT_SECRET", "DISCORD_REDIRECT_URL",
		"DISCORD_BOT_TOKEN", "DISCORD_PUBLIC_KEY", "DISCORD_GUILD_ID", "DISCORD_SPOILER_CATEGORY_ID",
		"DISCORD_REMINDER_CHANNEL_ID", "DISCORD_RECRUIT_CHANNEL_ID",
	} {
		t.Setenv(key, "")
	}

	want := Config{
		HTTPAddr:    ":8080",
		FrontendURL: "http://localhost:3000",
		SchemaPath:  "sql/schema.sql",
		DB:          DBConfig{Host: "mysql", Port: "3306", User: "nazobu", Name: "nazobu"},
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
		"SCHEMA_PATH":                 "/etc/schema.sql",
		"COOKIE_SECURE":               "true",
		"LOG_FILE":                    "/var/log/backend.log",
		"DB_HOST":                     "db.internal",
		"DB_PORT":                     "13306",
		"DB_USER":                     "alice",
		"DB_PASSWORD":                 "s3cret",
		"DB_NAME":                     "prod",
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
		HTTPAddr:     ":9000",
		FrontendURL:  "https://example.com",
		SchemaPath:   "/etc/schema.sql",
		CookieSecure: true,
		LogFile:      "/var/log/backend.log",
		DB:           DBConfig{Host: "db.internal", Port: "13306", User: "alice", Password: "s3cret", Name: "prod"},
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
