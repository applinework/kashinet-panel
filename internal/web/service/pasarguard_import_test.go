package service

import (
	"testing"
)

func TestPasarGuardDecodeCopyValue(t *testing.T) {
	if got := pgDecodeCopyValue(`\N`); got != nil {
		t.Fatalf("expected nil for \\N, got %#v", got)
	}
	if got := pgDecodeCopyValue(`line1\nline2\ttab\\slash`); got != "line1\nline2\ttab\\slash" {
		t.Fatalf("unexpected decoded value: %q", got)
	}
}

func TestPasarGuardExpiryCalculation(t *testing.T) {
	if got := computePasarGuardExpiryMs(map[string]any{
		"status":                  "on_hold",
		"on_hold_expire_duration": "2592000",
	}); got != -2592000000 {
		t.Fatalf("expected -2592000000 for on_hold, got %d", got)
	}
	if got := computePasarGuardExpiryMs(map[string]any{
		"status": "active",
	}); got != 0 {
		t.Fatalf("expected 0 for unlimited active user, got %d", got)
	}
}

func TestPasarGuardDeterministicIDs(t *testing.T) {
	u1 := deterministicPGUUID("kashinet-uuid:alice")
	u2 := deterministicPGUUID("kashinet-uuid:alice")
	if u1 != u2 || len(u1) != 36 {
		t.Fatalf("unexpected uuid: %q vs %q", u1, u2)
	}
	s1 := deterministicPGAlnum("kashinet-sub:alice:"+u1, 16)
	if len(s1) != 16 {
		t.Fatalf("expected length 16, got %d", len(s1))
	}
}
