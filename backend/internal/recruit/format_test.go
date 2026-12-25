package recruit

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFormatCard(t *testing.T) {
	cases := []struct {
		name         string
		participants []string
		want         string
	}{
		{"参加者なし", nil, "📣 テスト募集\n募集: <@1>\n\n参加 0人"},
		{"参加者あり", []string{"2", "3"}, "📣 テスト募集\n募集: <@1>\n\n参加 2人\n<@2> <@3>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatCard("テスト募集", "1", c.participants); got != c.want {
				t.Errorf("formatCard = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFormatCardStaysWithinMessageLimit(t *testing.T) {
	participants := make([]string, 500)
	for i := range participants {
		participants[i] = fmt.Sprintf("1%019d", i)
	}
	got := formatCard(strings.Repeat("謎", messageOptionMaxRunes), participants[0], participants)
	if n := utf8.RuneCountInString(got); n > messageMaxRunes {
		t.Errorf("本文が %d 文字で上限を超えている", n)
	}
	if !strings.Contains(got, "参加 500人") {
		t.Error("省略しても総数は表示するはず")
	}
	body := got[strings.Index(got, "参加 500人"):]
	want := fmt.Sprintf("ほか%d人", 500-strings.Count(body, "<@"))
	if !strings.HasSuffix(got, want) {
		t.Errorf("省略した人数が %q になっていない: %q", want, got[len(got)-40:])
	}
}
