package mysqlimport

import (
	"database/sql"
	"testing"
	"time"
)

func TestConvert(t *testing.T) {
	raw := sql.NullString{String: "2026-08-01 08:30:00.250000", Valid: true}
	tests := []struct {
		name, column, mysqlType string
		raw                     sql.NullString
		want                    any
	}{
		{"Go が書いた日時は JST", "start_at", "DATETIME", raw, time.Date(2026, 7, 31, 23, 30, 0, 250e6, time.UTC)},
		{"NOW(6) が書いた日時は UTC", "settled_at", "DATETIME", raw, time.Date(2026, 8, 1, 8, 30, 0, 250e6, time.UTC)},
		{"NULL は型によらず NULL", "settled_at", "DATETIME", sql.NullString{}, nil},
		{"日時以外はそのまま", "memo", "VARCHAR", raw, raw.String},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := convert(tt.column, tt.mysqlType, tt.raw)
			if err != nil {
				t.Fatal(err)
			}
			if at, ok := got.(time.Time); ok {
				got = at.UTC()
			}
			if got != tt.want {
				t.Errorf("convert = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCreatedAtMismatchesUUIDv7(t *testing.T) {
	columns := []string{"id", "created_at"}
	const id = "019876c5-1c00-7000-8000-000000000000"
	at := time.UnixMilli(0x019876c51c00)
	if createdAtMismatchesUUIDv7(columns, []any{id, at.Add(time.Second)}) {
		t.Error("ほぼ同時刻なのに不一致と判定した")
	}
	if !createdAtMismatchesUUIDv7(columns, []any{id, at.Add(-9 * time.Hour)}) {
		t.Error("9 時間のずれを検出できない")
	}
}
