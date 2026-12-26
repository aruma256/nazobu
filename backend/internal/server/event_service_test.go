package server

import (
	"strings"
	"testing"
)

func TestApplyOGDescriptionFallback(t *testing.T) {
	cases := []struct {
		name        string
		catchphrase string
		host        string
		description string
		want        string
	}{
		{"入力があれば og:description より優先", "手入力のコピー", "escape.id", "ある夜の脱出", "手入力のコピー"},
		{"入力が空 + 採用条件成立で og:description を採用", "", "escape.id", "ある夜の脱出", "ある夜の脱出"},
		{"ポート付きホストでも採用", "", "escape.id:443", "ある夜の脱出", "ある夜の脱出"},
		{"汎用サイト説明は採用しない", "", "escape.id", escapeIDGenericDescription, ""},
		{"escape.id 以外は採用しない", "", "realdgame.jp", "ある夜の脱出", ""},
		{"文字数の上限ちょうどは採用", "", "escape.id", strings.Repeat("謎", eventCatchphraseMaxLen), strings.Repeat("謎", eventCatchphraseMaxLen)},
		{"長さオーバーは採用しない", "", "escape.id", strings.Repeat("a", eventCatchphraseMaxLen+1), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := applyOGDescriptionFallback(c.catchphrase, c.host, c.description); got != c.want {
				t.Errorf("applyOGDescriptionFallback(%q, %q, %q) = %q, want %q", c.catchphrase, c.host, c.description, got, c.want)
			}
		})
	}
}
