package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Two-factor sign-in: TOTP (RFC 6238), the codes any authenticator app shows, on the standard library. 30-second
// steps, 6 digits, HMAC-SHA1: the parameters every app supports. A code is accepted one step early or late, for a
// clock that is a little off, and only once.

const totpStep = 30

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret is a new random secret, in the base32 form authenticator apps take.
func NewTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}

// totpCode is the code for a secret at a step.
func totpCode(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return "", fmt.Errorf("the two-factor secret is not valid base32: %w", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000), nil
}

// TOTPCode is the code an authenticator app shows now for secret (for enrolling: the person types it back).
func TOTPCode(secret string, now time.Time) (string, error) {
	return totpCode(secret, now.Unix()/totpStep)
}

// checkTOTP reports the step a code matches (within one step either side of now), or 0 when it matches none or is
// not newer than last, the step of the last code accepted for this account: a code works once.
func checkTOTP(secret, code string, now time.Time, last int64) int64 {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0
	}
	t := now.Unix() / totpStep
	for _, step := range []int64{t - 1, t, t + 1} {
		want, err := totpCode(secret, step)
		if err == nil && step > last && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step
		}
	}
	return 0
}

// TOTPURI is the otpauth:// address an authenticator app adds the account from (as a QR code, or pasted).
func TOTPURI(secret, account, issuer string) string {
	label := url.PathEscape(issuer + ":" + account)
	return "otpauth://totp/" + label + "?" + url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}.Encode()
}

// NewRecoveryCodes are single-use codes for when the authenticator is lost: the codes to show once, and their hashes
// to keep. Each is 10 characters from a 32-letter alphabet (50 bits), so a plain hash is enough to keep them.
func NewRecoveryCodes(n int) (codes, hashes []string, err error) {
	for range n {
		b := make([]byte, 7)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		c := strings.ToLower(b32.EncodeToString(b)[:10])
		c = c[:5] + "-" + c[5:]
		codes = append(codes, c)
		hashes = append(hashes, recoveryHash(c))
	}
	return codes, hashes, nil
}

func recoveryHash(code string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))))
	return hex.EncodeToString(h[:])
}
