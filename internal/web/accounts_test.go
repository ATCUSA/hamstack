package web

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccountStore(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	if err := SavePasswordHash(pwf, h); err != nil {
		t.Fatal(err)
	}
	if all, _ := LoadAccounts(pwf); len(all) != 1 || all[0].Name != OwnerName || all[0].Level != Owner || all[0].Hash != h {
		t.Fatalf("a station without accounts.json is the owner alone: %+v", all)
	}
	if err := AddAccount(pwf, "k0test", Member, "member-pass"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(accountsPath(pwf)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("accounts.json must be private: %v %v", fi, err)
	}
	for _, bad := range []struct{ name, pw string }{{"owner", "long-enough"}, {"K0TEST!", "long-enough"}, {"k0test", "long-enough"}, {"short", "1234567"}} {
		if err := AddAccount(pwf, bad.name, Member, bad.pw); err == nil {
			t.Errorf("%q / %q accepted", bad.name, bad.pw)
		}
	}
	if err := SetAccountLevel(pwf, "k0test", Admin); err != nil {
		t.Fatal(err)
	}
	if err := RemoveAccount(pwf, OwnerName); err == nil {
		t.Error("the owner account cannot be removed")
	}
	if err := SetAccountLevel(pwf, OwnerName, Member); err == nil {
		t.Error("the owner account cannot be lowered")
	}
	all, _ := LoadAccounts(pwf)
	if len(all) != 2 || all[1].Level != Admin || !CheckPassword(all[1].Hash, "member-pass") {
		t.Fatalf("%+v", all)
	}
	if err := SetAccountPassword(pwf, OwnerName, "new-owner-pass"); err != nil || !CheckPassword(readPasswordHash(pwf), "new-owner-pass") {
		t.Errorf("the owner's password is the password file: %v", err)
	}
	if err := RemoveAccount(pwf, "k0test"); err != nil {
		t.Fatal(err)
	}
	if all, _ := LoadAccounts(pwf); len(all) != 1 {
		t.Errorf("removed: %+v", all)
	}
}

// accountsSetup is a dashboard with the owner (password "owner-pass") and the given extra accounts.
func accountsSetup(t *testing.T, extra map[string]Level) (*Server, *httptest.Server, string) {
	t.Helper()
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	if err := SavePasswordHash(pwf, h); err != nil {
		t.Fatal(err)
	}
	for name, level := range extra {
		if err := AddAccount(pwf, name, level, name+"-pass"); err != nil {
			t.Fatal(err)
		}
	}
	s := New(&fakeBackend{}, Options{PasswordFile: pwf, Logf: func(string, ...any) {}})
	ts := httptest.NewTLSServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts, pwf
}

// loginAs logs a new browser in; name "" is the password-only login a one-person station uses.
func loginAs(t *testing.T, ts *httptest.Server, name, pw string) (*http.Client, int) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Transport: ts.Client().Transport, Jar: jar} // ts.Client() is one shared client: each login needs its own
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, _ := http.NewRequest("POST", ts.URL+"/login", strings.NewReader(url.Values{"name": {name}, "password": {pw}, "next": {"/"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", ts.URL)
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return c, r.StatusCode
}

func manage(t *testing.T, ts *httptest.Server, c *http.Client, body string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+"/api/manage", strings.NewReader(body))
	req.Header.Set("X-Hamstack", "1")
	req.Header.Set("Origin", ts.URL)
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return r.StatusCode
}

func get(t *testing.T, ts *httptest.Server, c *http.Client, path string) int {
	t.Helper()
	r, err := c.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return r.StatusCode
}

func TestLevelsDecideWhatAnAccountMayChange(t *testing.T) {
	_, ts, _ := accountsSetup(t, map[string]Level{"k0club": Member, "k1abc": Admin})
	if _, code := loginAs(t, ts, "nobody", "owner-pass"); code != http.StatusUnauthorized {
		t.Errorf("an unknown name: %d", code)
	}
	if _, code := loginAs(t, ts, "k0club", "owner-pass"); code != http.StatusUnauthorized {
		t.Errorf("another account's password: %d", code)
	}
	member, code := loginAs(t, ts, "k0club", "k0club-pass")
	if code != http.StatusSeeOther {
		t.Fatalf("member login: %d", code)
	}
	if got := get(t, ts, member, "/api/state"); got != http.StatusOK {
		t.Errorf("a member sees the station: %d", got)
	}
	if got := manage(t, ts, member, `{"action":"test"}`); got != http.StatusForbidden {
		t.Errorf("a member changes no settings: %d", got)
	}
	admin, _ := loginAs(t, ts, "K1ABC", "k1abc-pass") // names are not case-sensitive
	if got := manage(t, ts, admin, `{"action":"test"}`); got != http.StatusOK {
		t.Errorf("an admin changes settings: %d", got)
	}
	if got := manage(t, ts, admin, `{"action":"dashboard.tune","value":"on","current":"k1abc-pass"}`); got != http.StatusForbidden {
		t.Errorf("an owner-only change is refused to an admin even with the right password: %d", got)
	}
	owner, code := loginAs(t, ts, "", "owner-pass") // the password alone, as before accounts
	if code != http.StatusSeeOther {
		t.Fatalf("owner login: %d", code)
	}
	if got := manage(t, ts, owner, `{"action":"dashboard.tune","value":"on"}`); got != http.StatusPreconditionRequired {
		t.Errorf("the owner types the password again: %d", got)
	}
	if got := manage(t, ts, owner, `{"action":"dashboard.tune","value":"on","current":"owner-pass"}`); got != http.StatusOK {
		t.Errorf("and then it goes through: %d", got)
	}
}

func TestRemovingAnAccountOrChangingItsPasswordEndsOnlyItsLogins(t *testing.T) {
	s, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member, "k0eoc": Member})
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	owner, _ := loginAs(t, ts, "", "owner-pass")
	recheck := func() { s.mu.Lock(); s.pwCheck = time.Time{}; s.mu.Unlock() }

	if err := SetAccountPassword(pwf, "k0club", "changed-pass"); err != nil {
		t.Fatal(err)
	}
	recheck()
	if get(t, ts, club, "/api/state") != http.StatusUnauthorized {
		t.Error("a changed password ends that account's logins")
	}
	if get(t, ts, eoc, "/api/state") != http.StatusOK || get(t, ts, owner, "/api/state") != http.StatusOK {
		t.Error("other accounts stay logged in")
	}
	if err := RemoveAccount(pwf, "k0eoc"); err != nil {
		t.Fatal(err)
	}
	recheck()
	if get(t, ts, eoc, "/api/state") != http.StatusUnauthorized {
		t.Error("a removed account's logins end")
	}
	if get(t, ts, owner, "/api/state") != http.StatusOK {
		t.Error("the owner stays logged in")
	}
}

// After a restart a login is still whose it was: a member's does not come back as the owner's.
func TestLoginsKeepTheirAccountAcrossARestart(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	if err := AddAccount(pwf, "k0club", Member, "k0club-pass"); err != nil {
		t.Fatal(err)
	}
	o := Options{PasswordFile: pwf, SessionFile: filepath.Join(filepath.Dir(pwf), "web-sessions"), Logf: func(string, ...any) {}}
	first := httptest.NewTLSServer(New(&fakeBackend{}, o).Handler())
	defer first.Close()
	c, _ := loginAs(t, first, "k0club", "k0club-pass")
	u, _ := url.Parse(first.URL)
	cookies := c.Jar.Cookies(u)
	second := httptest.NewTLSServer(New(&fakeBackend{}, o).Handler())
	defer second.Close()
	u2, _ := url.Parse(second.URL)
	c.Jar.SetCookies(u2, cookies)
	if get(t, second, c, "/api/state") != http.StatusOK {
		t.Fatal("the login survives the restart")
	}
	if manage(t, second, c, `{"action":"test"}`) != http.StatusForbidden {
		t.Error("and is still a member's")
	}
}

func loginCode(t *testing.T, ts *httptest.Server, name, pw, code string) int {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Transport: ts.Client().Transport, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("POST", ts.URL+"/login", strings.NewReader(url.Values{"name": {name}, "password": {pw}, "code": {code}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", ts.URL)
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return r.StatusCode
}

func TestTwoFactorLogin(t *testing.T) {
	s, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member, "k0eoc": Member})
	secret, _ := NewTOTPSecret()
	codes, hashes, _ := NewRecoveryCodes(2)
	if err := SetAccountTwoFactor(pwf, "k0club", secret, hashes); err != nil {
		t.Fatal(err)
	}
	if got := loginCode(t, ts, "k0club", "k0club-pass", ""); got != http.StatusUnauthorized {
		t.Errorf("the password alone is not enough: %d", got)
	}
	code, _ := TOTPCode(secret, time.Now())
	if got := loginCode(t, ts, "k0club", "k0club-pass", code); got != http.StatusSeeOther {
		t.Fatalf("password and code: %d", got)
	}
	if got := loginCode(t, ts, "k0club", "k0club-pass", code); got != http.StatusUnauthorized {
		t.Errorf("the same code again: %d", got)
	}
	if got := loginCode(t, ts, "k0club", "wrong-pass", codes[0]); got != http.StatusUnauthorized {
		t.Errorf("a recovery code does not replace the password: %d", got)
	}
	if got := loginCode(t, ts, "k0club", "k0club-pass", codes[0]); got != http.StatusSeeOther {
		t.Errorf("a recovery code: %d", got)
	}
	if got := loginCode(t, ts, "k0club", "k0club-pass", codes[0]); got != http.StatusUnauthorized {
		t.Errorf("a recovery code works once: %d", got)
	}
	// The owner's second factor is kept beside the other accounts, its password stays the password file.
	ownerSecret, _ := NewTOTPSecret()
	if err := SetAccountTwoFactor(pwf, OwnerName, ownerSecret, nil); err != nil {
		t.Fatal(err)
	}
	if all, _ := LoadAccounts(pwf); all[0].TOTP != ownerSecret || all[0].Hash == "" {
		t.Errorf("owner: %+v", all[0])
	}
	if got := loginCode(t, ts, "", "owner-pass", ""); got != http.StatusUnauthorized {
		t.Errorf("the owner with two-factor needs the code: %d", got)
	}
	// Required: an account without it is kept out, with what to do.
	s.opt.RequireTwoFactor = func() bool { return true }
	if got := loginCode(t, ts, "k0eoc", "k0eoc-pass", ""); got != http.StatusUnauthorized {
		t.Errorf("required and not set up: %d", got)
	}
}

// Knowing the password must not allow guessing codes without end: wrong codes lock the address like wrong passwords.
func TestWrongCodesLockLikeWrongPasswords(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member})
	secret, _ := NewTOTPSecret()
	if err := SetAccountTwoFactor(pwf, "k0club", secret, nil); err != nil {
		t.Fatal(err)
	}
	for range failLimit {
		loginCode(t, ts, "k0club", "k0club-pass", "000000")
	}
	code, _ := TOTPCode(secret, time.Now())
	if got := loginCode(t, ts, "k0club", "k0club-pass", code); got != http.StatusUnauthorized {
		t.Errorf("after %d wrong codes even the right one is not checked: %d", failLimit, got)
	}
}

func TestTheConsoleAndDesktopAreForOwners(t *testing.T) {
	_, ts, _ := accountsSetup(t, map[string]Level{"k0club": Member, "k1abc": Admin})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	admin, _ := loginAs(t, ts, "k1abc", "k1abc-pass")
	owner, code := loginAs(t, ts, "", "owner-pass")
	if code != http.StatusSeeOther {
		t.Fatalf("the owner logs in: %d", code)
	}
	for _, p := range []string{"/vnc/console", "/vnc/desktop", "/ws/console", "/ws/desktop"} {
		for who, c := range map[string]*http.Client{"member": member, "admin": admin} {
			if got := get(t, ts, c, p); got != http.StatusForbidden {
				t.Errorf("%s opens %s: %d", who, p, got)
			}
		}
		// Past the rules: no noVNC in this test (404) or no program behind it (not 401, 403 or a login redirect).
		if got := get(t, ts, owner, p); got == http.StatusForbidden || got == http.StatusUnauthorized || got == http.StatusSeeOther {
			t.Errorf("the owner is refused %s: %d", p, got)
		}
	}
	if got := get(t, ts, member, "/vnc/wsjtx"); got != http.StatusForbidden {
		t.Errorf("a member with no grant opens no radio programs: %d", got)
	}
}

func TestABrokenAccountsFileLeavesTheOwnerIn(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member})
	if err := os.WriteFile(accountsPath(pwf), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if all, err := LoadAccounts(pwf); err == nil || len(all) != 1 || all[0].Name != OwnerName {
		t.Errorf("the owner alone, and the error: %+v %v", all, err)
	}
	if _, code := loginAs(t, ts, "", "owner-pass"); code != http.StatusSeeOther {
		t.Errorf("the owner logs in: %d", code)
	}
	if _, code := loginAs(t, ts, "k0club", "k0club-pass"); code != http.StatusUnauthorized {
		t.Errorf("an account the file no longer holds: %d", code)
	}
	if err := AddAccount(pwf, "k0eoc", Member, "k0eoc-pass"); err == nil {
		t.Error("a broken file is not written over (it would lose the accounts in it)")
	}
}

func TestOnlyAnOwnerExposesTheStation(t *testing.T) {
	_, ts, _ := accountsSetup(t, map[string]Level{"k1abc": Admin})
	admin, _ := loginAs(t, ts, "k1abc", "k1abc-pass")
	if got := manage(t, ts, admin, `{"action":"network.access","id":"pat","value":"all","confirm":true,"current":"k1abc-pass"}`); got != http.StatusForbidden {
		t.Errorf("an admin widens access: %d", got)
	}
	if got := manage(t, ts, admin, `{"action":"network.access","id":"pat","value":"local","confirm":true}`); got != http.StatusOK {
		t.Errorf("narrowing it makes nothing more exposed: %d", got)
	}
}

// Logging in to one's own account must not reset the count of guesses at another account's password.
func TestARightLoginClearsOnlyItsOwnAccountsWrongTries(t *testing.T) {
	_, ts, _ := accountsSetup(t, map[string]Level{"k0club": Member})
	for range failLimit - 1 {
		loginAs(t, ts, "", "guess")
	}
	if _, code := loginAs(t, ts, "k0club", "k0club-pass"); code != http.StatusSeeOther {
		t.Fatalf("the member's own login: %d", code)
	}
	loginAs(t, ts, "", "guess again")
	if _, code := loginAs(t, ts, "", "owner-pass"); code != http.StatusUnauthorized {
		t.Errorf("after %d wrong owner guesses, even the right password is not checked: %d", failLimit, code)
	}
}

func post(t *testing.T, ts *httptest.Server, c *http.Client, path string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+path, nil)
	req.Header.Set("X-Hamstack", "1")
	req.Header.Set("Origin", ts.URL)
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return r.StatusCode
}

func TestMembersChangeNoSettingsThroughServicesOrApps(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member, "k1abc": Admin})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	admin, _ := loginAs(t, ts, "k1abc", "k1abc-pass")
	for _, p := range []string{"/api/service/pat/enable", "/api/service/pat/disable", "/api/service/web/stop", "/api/service/web/restart", "/api/app/wsjtx/enable"} {
		if got := post(t, ts, member, p); got != http.StatusForbidden {
			t.Errorf("member %s: %d", p, got)
		}
		if got := post(t, ts, admin, p); got == http.StatusForbidden {
			t.Errorf("admin %s refused", p)
		}
	}
	if got := post(t, ts, member, "/api/service/pat/start"); got != http.StatusForbidden {
		t.Errorf("a member with no grant only watches: %d", got)
	}
	if err := SetGrant(pwf, "k0club", "*", Operate); err != nil {
		t.Fatal(err)
	}
	if got := post(t, ts, member, "/api/service/pat/start"); got == http.StatusForbidden {
		t.Error("granted, it starts a service")
	}
	if got := post(t, ts, member, "/api/service/pat/enable"); got != http.StatusForbidden {
		t.Errorf("but a grant to operate changes no settings: %d", got)
	}
}

// A code works once, a dashboard restart included.
func TestAUsedCodeStaysUsedAcrossARestart(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member})
	secret, _ := NewTOTPSecret()
	_ = SetAccountTwoFactor(pwf, "k0club", secret, nil)
	code, _ := TOTPCode(secret, time.Now())
	if got := loginCode(t, ts, "k0club", "k0club-pass", code); got != http.StatusSeeOther {
		t.Fatalf("first use: %d", got)
	}
	again := httptest.NewTLSServer(New(&fakeBackend{}, Options{PasswordFile: pwf, Logf: func(string, ...any) {}}).Handler())
	defer again.Close()
	if got := loginCode(t, again, "k0club", "k0club-pass", code); got != http.StatusUnauthorized {
		t.Errorf("the same code after a restart: %d", got)
	}
}

// Typing one's password to confirm a change is not a sign-in: it leaves earlier wrong codes counted.
func TestAConfirmationDoesNotClearWrongCodes(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	secret, _ := NewTOTPSecret()
	_ = SetAccountTwoFactor(pwf, "k0club", secret, nil)
	for range failLimit - 1 {
		loginCode(t, ts, "k0club", "k0club-pass", "000000")
	}
	if code, _ := accountsCall(t, ts, member, `{"action":"2fa-begin","current":"k0club-pass"}`); code != http.StatusOK {
		t.Fatalf("confirmation: %d", code)
	}
	loginCode(t, ts, "k0club", "k0club-pass", "111111")
	right, _ := TOTPCode(secret, time.Now())
	if got := loginCode(t, ts, "k0club", "k0club-pass", right); got != http.StatusUnauthorized {
		t.Errorf("still locked after %d wrong codes: %d", failLimit, got)
	}
}

func TestPasswordLengthCountsCharacters(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	if err := AddAccount(pwf, "k0club", Member, "éééé"); err == nil {
		t.Error("four characters (eight bytes) accepted")
	}
	if err := AddAccount(pwf, "k0club", Member, "éééééééé"); err != nil {
		t.Errorf("eight characters: %v", err)
	}
}

func TestARequestAfterLogoutHasNoAccount(t *testing.T) {
	s, ts, _ := accountsSetup(t, nil)
	c, _ := loginAs(t, ts, "", "owner-pass")
	u, _ := url.Parse(ts.URL)
	req := httptest.NewRequest("GET", "/", nil)
	for _, ck := range c.Jar.Cookies(u) {
		req.AddCookie(ck)
	}
	if a := s.accountOf(req); a.Level != Owner {
		t.Fatalf("logged in: %+v", a)
	}
	s.mu.Lock()
	s.sessions = map[string]time.Time{}
	s.mu.Unlock()
	if a := s.accountOf(req); a.Level != "" {
		t.Errorf("after the login ended: %+v", a)
	}
}
