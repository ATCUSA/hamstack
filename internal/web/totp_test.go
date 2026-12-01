package web

import (
	"testing"
	"time"
)

// RFC 6238, appendix B: the SHA-1 secret "12345678901234567890" and its 8-digit codes, whose last 6 digits are ours.
func TestTOTPMatchesTheRFC(t *testing.T) {
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got, err := TOTPCode(secret, time.Unix(unix, 0)); err != nil || got != want {
			t.Errorf("at %d: %s %v, want %s", unix, got, err, want)
		}
	}
}

func TestTOTPWindowAndOneUse(t *testing.T) {
	secret, _ := NewTOTPSecret()
	now := time.Unix(1_800_000_000, 0)
	code, _ := TOTPCode(secret, now.Add(-30*time.Second))
	step := checkTOTP(secret, code, now, 0)
	if step == 0 {
		t.Fatal("one step late is accepted")
	}
	if checkTOTP(secret, code, now, step) != 0 {
		t.Error("a code works once")
	}
	old, _ := TOTPCode(secret, now.Add(-90*time.Second))
	if checkTOTP(secret, old, now, 0) != 0 {
		t.Error("three steps late is refused")
	}
	if checkTOTP(secret, "12345", now, 0) != 0 || checkTOTP(secret, "", now, 0) != 0 {
		t.Error("not six digits")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, hashes, err := NewRecoveryCodes(8)
	if err != nil || len(codes) != 8 || len(hashes) != 8 || len(codes[0]) != 11 {
		t.Fatal(codes, err)
	}
	if recoveryHash(" "+codes[3]+" ") != hashes[3] || recoveryHash(codes[3][:5]+codes[3][6:]) != hashes[3] {
		t.Error("a recovery code is taken with or without its dash and spaces")
	}
}
