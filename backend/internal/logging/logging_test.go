package logging

import "testing"

func TestIDDoesNotLogArbitraryInput(t *testing.T) {
	const validID = "01955ba0-1234-7000-8000-123456789abc"
	for _, tt := range []struct{ input, want string }{
		{validID, validID},
		{"alice@example.com", "invalid"},
		{"secret\nforged log", "invalid"},
		{"", "invalid"},
	} {
		if got := ID("event_id", tt.input); got.Key != "event_id" || got.Value.String() != tt.want {
			t.Errorf("ID(%q) = %v, want event_id=%s", tt.input, got, tt.want)
		}
	}
}
