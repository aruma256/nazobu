package server

import (
	"slices"
	"testing"
)

func TestTicketCapacityExceeded(t *testing.T) {
	cases := []struct {
		name              string
		registeredCount   int64
		unregisteredCount int32
		maxParticipants   int32
		want              bool
	}{
		{"定員ちょうどは超過でない", 2, 2, 4, false},
		{"1 人でも超えたら超過", 3, 2, 4, true},
		{"未登録の同行者が枠を消費する", 1, 4, 4, true},
		{"未登録 0 人なら登録ユーザーだけで判定", 4, 0, 4, false},
		{"空きあり", 1, 1, 4, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ticketCapacityExceeded(c.registeredCount, c.unregisteredCount, c.maxParticipants)
			if got != c.want {
				t.Errorf("ticketCapacityExceeded(%d, %d, %d) = %v, want %v",
					c.registeredCount, c.unregisteredCount, c.maxParticipants, got, c.want)
			}
		})
	}
}

func TestDedupeStrings(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"空入力は空", nil, []string{}},
		{"重複を除く（最初の出現順を保つ）", []string{"a", "b", "a", "c"}, []string{"a", "b", "c"}},
		{"前後空白は trim、空文字は捨てる", []string{" a ", "", "  ", "a"}, []string{"a"}},
		{"全て同じなら 1 件", []string{"x", "x", "x"}, []string{"x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := dedupeStrings(c.in)
			if !slices.Equal(got, c.want) {
				t.Errorf("dedupeStrings(%v) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}
