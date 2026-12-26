package auth

import (
	"encoding/base64"
	"testing"
)

func TestGenerateToken(t *testing.T) {
	first, err := generateToken()
	if err != nil {
		t.Fatalf("generateToken: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(first)
	if err != nil {
		t.Fatalf("cookie にそのまま入れられる形式ではない: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("乱数の長さ = %d bytes, want 32", len(raw))
	}

	second, err := generateToken()
	if err != nil {
		t.Fatalf("generateToken: %v", err)
	}
	if first == second {
		t.Error("毎回同じ token が生成されている")
	}
}
