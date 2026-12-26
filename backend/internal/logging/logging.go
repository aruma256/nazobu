package logging

import (
	"log/slog"
	"uuid"
)

func ID(key, value string) slog.Attr {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return slog.String(key, "invalid")
	}
	return slog.String(key, parsed.String())
}
