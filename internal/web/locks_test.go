package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// lockBackend reports rig hf as transmitting while ptt is set.
type lockBackend struct {
	*fakeBackend
	ptt *atomic.Bool
}

func (b lockBackend) RigStates() []RigState { return []RigState{{ID: "hf", PTT: b.ptt.Load()}} }
func (lockBackend) ProfilesOf(kind, name string) []string {
	return []string{"rig:hf"}
}

func lockSetup(t *testing.T, o Options) (*Server, *httptest.Server, *atomic.Bool) {
	t.Helper()
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	for _, n := range []string{"k0club", "k0eoc"} {
		if err := AddAccount(pwf, n, Member, n+"-pass"); err != nil {
			t.Fatal(err)
		}
		if err := SetGrant(pwf, n, "rig:hf", Operate); err != nil {
			t.Fatal(err)
		}
	}
	_ = AddAccount(pwf, "k1abc", Admin, "k1abc-pass")
	o.PasswordFile, o.Logf = pwf, func(string, ...any) {}
	ptt := &atomic.Bool{}
	s := New(lockBackend{&fakeBackend{}, ptt}, o)
	ts := httptest.NewTLSServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts, ptt
}

func lockPost(t *testing.T, ts *httptest.Server, c *http.Client, path, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(body))
	req.Header.Set("X-Hamstack", "1")
	req.Header.Set("Origin", ts.URL)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(r.Body).Decode(&out)
	return r.StatusCode, out
}

func holderOf(t *testing.T, ts *httptest.Server, c *http.Client) string {
	t.Helper()
	r, err := c.Get(ts.URL + "/api/locks")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var st locksState
	_ = json.NewDecoder(r.Body).Decode(&st)
	for _, l := range st.Locks {
		if l.Rig == "hf" {
			return l.Holder
		}
	}
	return ""
}

func TestOneOperatorPerRadio(t *testing.T) {
	_, ts, _ := lockSetup(t, Options{})
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	if code, _ := lockPost(t, ts, club, "/api/rig/hf/set", "{}"); code == http.StatusConflict || code == http.StatusForbidden {
		t.Fatalf("the first to operate takes the rig: %d", code)
	}
	code, out := lockPost(t, ts, eoc, "/api/rig/hf/set", "{}")
	if code != http.StatusConflict || out["holder"] != "k0club" {
		t.Fatalf("the rig is someone else's: %d %v", code, out)
	}
	if code, _ := lockPost(t, ts, eoc, "/api/rig/hf/abort", ""); code == http.StatusConflict {
		t.Error("anyone may still stop a transmission")
	}
	// A request, declined with a message.
	if code, out := lockPost(t, ts, eoc, "/api/locks/hf/request", ""); code != http.StatusOK {
		t.Fatalf("request: %d %v", code, out)
	}
	if code, _ := lockPost(t, ts, club, "/api/locks/hf/answer", `{"accept":false,"message":"net in progress, 10 minutes"}`); code != http.StatusOK {
		t.Fatal("decline")
	}
	r, _ := eoc.Get(ts.URL + "/api/locks")
	var st locksState
	_ = json.NewDecoder(r.Body).Decode(&st)
	r.Body.Close()
	if len(st.Locks) != 1 || len(st.Locks[0].Declined) != 1 || st.Locks[0].Declined[0] != "net in progress, 10 minutes" {
		t.Errorf("the asker reads why: %+v", st)
	}
	// Asked again, and accepted: it is handed over.
	lockPost(t, ts, eoc, "/api/locks/hf/request", "")
	lockPost(t, ts, club, "/api/locks/hf/answer", `{"accept":true}`)
	if h := holderOf(t, ts, eoc); h != "k0eoc" {
		t.Errorf("accepted: holder %q", h)
	}
	if code, _ := lockPost(t, ts, club, "/api/rig/hf/set", "{}"); code != http.StatusConflict {
		t.Errorf("the old holder no longer operates it: %d", code)
	}
	// Released: free for anyone.
	lockPost(t, ts, eoc, "/api/locks/hf/release", "")
	if h := holderOf(t, ts, club); h != "" {
		t.Errorf("released: holder %q", h)
	}
}

func TestAnUnansweredRequestHandsOverAndLogsTheHolderOut(t *testing.T) {
	_, ts, ptt := lockSetup(t, Options{LockRequestTime: func() time.Duration { return 100 * time.Millisecond }})
	old := handoverWait
	handoverWait = 300 * time.Millisecond
	defer func() { handoverWait = old }()
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	lockPost(t, ts, club, "/api/rig/hf/set", "{}")
	ptt.Store(true) // transmitting: the handover waits
	lockPost(t, ts, eoc, "/api/locks/hf/request", "")
	time.Sleep(150 * time.Millisecond)
	if h := holderOf(t, ts, eoc); h != "k0club" {
		t.Errorf("not handed over mid-transmission: %q", h)
	}
	time.Sleep(350 * time.Millisecond) // past the wait: it goes ahead (without unkeying)
	if h := holderOf(t, ts, eoc); h != "k0eoc" {
		t.Errorf("handed over after the wait: %q", h)
	}
	if get(t, ts, club, "/api/state") != http.StatusUnauthorized {
		t.Error("the holder who did not answer is logged out")
	}
}

func TestLoggingOutReleasesAndAdminsCanForce(t *testing.T) {
	_, ts, _ := lockSetup(t, Options{})
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	admin, _ := loginAs(t, ts, "k1abc", "k1abc-pass")
	lockPost(t, ts, club, "/api/rig/hf/set", "{}")
	if code, _ := lockPost(t, ts, eoc, "/api/locks/hf/force", `{"current":"k0eoc-pass"}`); code == http.StatusOK {
		t.Error("a member forces nobody out")
	}
	if code, _ := lockPost(t, ts, admin, "/api/locks/hf/force", ""); code != http.StatusPreconditionRequired {
		t.Errorf("an admin types the password again: %d", code)
	}
	if code, out := lockPost(t, ts, admin, "/api/locks/hf/force", `{"current":"k1abc-pass"}`); code != http.StatusOK {
		t.Errorf("force: %d %v", code, out)
	}
	if h := holderOf(t, ts, eoc); h != "" {
		t.Errorf("forced free: %q", h)
	}
	lockPost(t, ts, eoc, "/api/rig/hf/set", "{}")
	req, _ := http.NewRequest("POST", ts.URL+"/logout", nil)
	req.Header.Set("Origin", ts.URL)
	if r, err := eoc.Do(req); err == nil {
		r.Body.Close()
	}
	if h := holderOf(t, ts, club); h != "" {
		t.Errorf("logging out releases: %q", h)
	}
}

func TestLocksSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	s, ts, _ := lockSetup(t, Options{LockFile: filepath.Join(dir, "web-locks"), SessionFile: filepath.Join(dir, "web-sessions")})
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	lockPost(t, ts, club, "/api/rig/hf/set", "{}")
	again := New(lockBackend{&fakeBackend{}, &atomic.Bool{}}, s.opt)
	again.lockMu.Lock()
	l := again.locks["hf"]
	again.lockMu.Unlock()
	if l == nil || l.Holder != "k0club" {
		t.Errorf("after a restart: %+v", l)
	}
}

// Releasing a rig that someone asked for, mid-transmission, hands it over only once the transmission ends.
func TestAReleaseWaitsForTheTransmissionToEnd(t *testing.T) {
	_, ts, ptt := lockSetup(t, Options{})
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	lockPost(t, ts, club, "/api/rig/hf/set", "{}")
	lockPost(t, ts, eoc, "/api/locks/hf/request", "")
	ptt.Store(true)
	lockPost(t, ts, club, "/api/locks/hf/release", "")
	if h := holderOf(t, ts, eoc); h != "k0club" {
		t.Errorf("not handed over mid-transmission: %q", h)
	}
	ptt.Store(false)
	if h := holderOf(t, ts, eoc); h != "k0eoc" {
		t.Errorf("handed over once it stopped: %q", h)
	}
}

// A page's open socket never takes back a rig: after an admin releases it, the socket closes rather than re-locking.
func TestHoldsAllTakesNothing(t *testing.T) {
	s, ts, _ := lockSetup(t, Options{})
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	lockPost(t, ts, club, "/api/rig/hf/set", "{}")
	a := Account{Name: "k0club", Level: Member}
	if !s.holdsAll(a, []string{"rig:hf"}) {
		t.Fatal("it holds hf")
	}
	s.lockMu.Lock()
	delete(s.locks, "hf")
	s.lockMu.Unlock()
	if s.holdsAll(a, []string{"rig:hf"}) {
		t.Error("released: it no longer holds hf")
	}
	s.lockMu.Lock()
	l := s.locks["hf"]
	s.lockMu.Unlock()
	if l != nil {
		t.Error("checking took the rig back")
	}
}
