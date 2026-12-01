package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ATCUSA/hamstack/internal/web"
)

func TestEnrollTwoFactorSavesOnlyAfterARightCode(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := web.HashPassword("owner-pass")
	if err := web.SavePasswordHash(pwf, h); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Unix(1_800_000_000, 0) }
	secret, _ := web.NewTOTPSecret()
	var out strings.Builder
	if err := enrollTwoFactor(pwf, "owner", secret, bufio.NewReader(strings.NewReader("000000\n111111\n222222\n")), &out, now); err == nil {
		t.Fatal("wrong codes enrolled")
	}
	if all, _ := web.LoadAccounts(pwf); all[0].TOTP != "" {
		t.Fatal("nothing is saved without a right code")
	}
	if !strings.Contains(out.String(), secret) {
		t.Error("the key is shown to type into the app")
	}
	code, _ := web.TOTPCode(secret, now())
	out.Reset()
	if err := enrollTwoFactor(pwf, "owner", secret, bufio.NewReader(strings.NewReader("123\n"+code+"\n")), &out, now); err != nil {
		t.Fatal(err)
	}
	all, _ := web.LoadAccounts(pwf)
	if all[0].TOTP != secret || len(all[0].Recovery) != 8 || !strings.Contains(out.String(), "Recovery codes") {
		t.Errorf("%+v\n%s", all[0], out.String())
	}
	if err := enrollTwoFactor(pwf, "nobody", secret, bufio.NewReader(strings.NewReader(code+"\n")), &out, now); err == nil {
		t.Error("an account that does not exist")
	}
}

// A config that cannot be read keeps the requirement as it last was: it never turns two-factor off.
func TestRequireTwoFactorSurvivesABrokenConfig(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	if err := os.MkdirAll(filepath.Join(h, ".config", "hamstack"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(h, ".config", "hamstack", "config.json")
	if err := os.WriteFile(cfgFile, []byte(`{"web":{"two_factor":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	req := requireTwoFactor(false)
	if !req() {
		t.Fatal("read from the config")
	}
	if err := os.WriteFile(cfgFile, []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !req() {
		t.Error("a broken config turned the requirement off")
	}
}
