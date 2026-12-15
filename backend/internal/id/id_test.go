package id

import (
	"testing"
	"uuid"
)

func TestNew(t *testing.T) {
	s := New()
	if len(s) != 36 {
		t.Errorf("len = %d, want 36: %q", len(s), s)
	}
	u, err := uuid.Parse(s)
	if err != nil {
		t.Fatalf("uuid.Parse(%q): %v", s, err)
	}
	// version は 7 オクテット目（u[6]）の上位 4 bit
	if v := u[6] >> 4; v != 7 {
		t.Errorf("version = %d, want 7", v)
	}
}

func TestNewIsSortableByTime(t *testing.T) {
	prev := New()
	for i := 0; i < 100; i++ {
		cur := New()
		if cur <= prev {
			t.Fatalf("採番順に単調増加していない: %q -> %q", prev, cur)
		}
		prev = cur
	}
}
