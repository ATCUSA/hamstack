package web

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestEveryRouteHasARule(t *testing.T) {
	s := New(&fakeBackend{}, Options{Logf: func(string, ...any) {}})
	for _, rt := range s.routes() {
		if !rt.rule.public && rt.rule.min.rank() == 0 {
			t.Errorf("%s has no rule (it would refuse everyone)", rt.pattern)
		}
	}
	rec := httptest.NewRecorder()
	s.guard(rule{}, func(w http.ResponseWriter, r *http.Request) { t.Error("an empty rule let a request through") })(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusForbidden {
		t.Errorf("an empty rule: %d", rec.Code)
	}
}

// A member with no grants is refused everything that is not for watching, on every route there is.
func TestAMemberWithoutGrantsOnlyWatches(t *testing.T) {
	s, ts, _ := accountsSetup(t, map[string]Level{"k0club": Member})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	path := strings.NewReplacer("{name}", "wsjtx", "{verb}", "start", "{id}", "hf", "{rig}", "hf", "{file}", "x.js", "{$}", "")
	for _, rt := range s.routes() {
		if rt.rule.public || rt.rule.min == Member && rt.rule.operate == nil && !rt.rule.screens || rt.pattern == "POST /api/accounts" || rt.pattern == "POST /api/rig/{id}/abort" {
			continue
		}
		method, p, _ := strings.Cut(rt.pattern, " ")
		req, _ := http.NewRequest(method, ts.URL+path.Replace(p), nil)
		req.Header.Set("X-Hamstack", "1")
		req.Header.Set("Origin", ts.URL)
		r, err := member.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", rt.pattern, r.StatusCode)
		}
	}
}

// An open screen closes when its account loses the grant it was opened with.
func TestRevokingAGrantClosesAnOpenScreen(t *testing.T) {
	oldEvery := relayCheckEvery
	relayCheckEvery = 50 * time.Millisecond
	defer func() { relayCheckEvery = oldEvery }()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = c.Write([]byte("RFB 003.008\n")); _, _ = io.Copy(io.Discard, c) }()
		}
	}()
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	_ = AddAccount(pwf, "k0club", Member, "k0club-pass")
	if err := SetGrant(pwf, "k0club", "*", Operate); err != nil {
		t.Fatal(err)
	}
	ts := newTLS(t, New(&fakeBackend{port: l.Addr().(*net.TCPAddr).Port}, Options{PasswordFile: pwf, Logf: func(string, ...any) {}}))
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	u, _ := url.Parse(ts.URL)
	cfg, _ := websocket.NewConfig("wss://"+u.Host+"/ws/wsjtx", ts.URL)
	cfg.Protocol = []string{"binary"}
	cfg.TlsConfig = &tls.Config{InsecureSkipVerify: true}
	for _, ck := range member.Jar.Cookies(u) {
		cfg.Header.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	buf := make([]byte, 64)
	if _, err := ws.Read(buf); err != nil {
		t.Fatal(err)
	}
	if err := RemoveGrant(pwf, "k0club", "*"); err != nil {
		t.Fatal(err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := ws.Read(buf); err == nil || os.IsTimeout(err) {
		t.Fatalf("the screen stayed open after its grant was taken away: %v", err)
	}
}

type profileBackend struct{ *fakeBackend }

func (profileBackend) ProfilesOf(kind, name string) []string {
	if kind == "rig" {
		return []string{"rig:" + name}
	}
	if kind == "service" && name == "mercury@hf" {
		return []string{"rig:hf"}
	}
	return []string{"rig:hf", "rig:packet"} // a radio program affects every rig
}

func TestGrantsPerRigAndThroughGroups(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	for _, n := range []string{"k0club", "k0eoc"} {
		if err := AddAccount(pwf, n, Member, n+"-pass"); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetGrant(pwf, "k0club", "rig:hf", Operate); err != nil {
		t.Fatal(err)
	}
	if err := SetGroup(pwf, "eoc", []string{"k0eoc"}); err != nil {
		t.Fatal(err)
	}
	if err := SetGrant(pwf, "@eoc", "rig:packet", Operate); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][3]string{{"nobody", "rig:hf", "operate"}, {"k0club", "rig hf", "operate"}, {"k0club", "rig:hf", "compose"}, {"k0club", "rig:hf", "view"}, {"@nogroup", "*", "operate"}} {
		if err := SetGrant(pwf, bad[0], bad[1], Access(bad[2])); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	s := New(profileBackend{&fakeBackend{}}, Options{PasswordFile: pwf, Logf: func(string, ...any) {}})
	ts := newTLS(t, s)
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	for _, c := range []struct {
		who  *http.Client
		path string
		ok   bool
	}{
		{club, "/api/rig/hf/set", true}, {club, "/api/rig/packet/set", false}, {club, "/api/service/mercury@hf/restart", true},
		{eoc, "/api/rig/packet/set", true}, {eoc, "/api/rig/hf/set", false}, // through its group
		{club, "/api/app/wsjtx/start", false}, // a radio program needs every rig it affects
		{eoc, "/api/rig/hf/abort", true},      // anyone may stop a transmission
	} {
		got := post(t, ts, c.who, c.path)
		if (got != http.StatusForbidden) != c.ok {
			t.Errorf("%s: %d, allowed want %v", c.path, got, c.ok)
		}
	}
	// Removing the group takes its grants with it.
	if err := SetGroup(pwf, "eoc", nil); err != nil {
		t.Fatal(err)
	}
	if got := post(t, ts, eoc, "/api/rig/packet/set"); got != http.StatusForbidden {
		t.Errorf("the group's grant is gone: %d", got)
	}
}

func newTLS(t *testing.T, s *Server) *httptest.Server {
	ts := httptest.NewTLSServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// Changes made at once (the dashboard and the command line are separate processes) do not undo each other.
func TestAccountChangesAtOnceAreAllKept(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	if err := AddAccount(pwf, "k0club", Member, "k0club-pass"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	for i := range 20 {
		go func() { done <- SetGrant(pwf, "k0club", "rig:r"+string(rune('a'+i)), Operate) }()
	}
	for range 20 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if _, grants, _ := LoadAccess(pwf); len(grants) != 20 {
		t.Errorf("%d of 20 grants kept", len(grants))
	}
}

// A backend that names nothing a route affects still leaves a member with no grants watching only.
type nilProfiles struct{ *fakeBackend }

func (nilProfiles) ProfilesOf(string, string) []string { return nil }

func TestNothingNamedStillNeedsAGrant(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	_ = AddAccount(pwf, "k0club", Member, "k0club-pass")
	s := New(nilProfiles{&fakeBackend{}}, Options{PasswordFile: pwf, Logf: func(string, ...any) {}})
	ts := newTLS(t, s)
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	for _, p := range []string{"/api/app/wsjtx/start", "/api/service/gpsd/start", "/api/rig/made-up/set"} {
		if got := post(t, ts, member, p); got != http.StatusForbidden {
			t.Errorf("%s with no grant: %d", p, got)
		}
	}
}

// An open screen closes when its rig is handed to someone else.
func TestAScreenClosesWhenItsRigChangesHands(t *testing.T) {
	oldEvery := relayCheckEvery
	relayCheckEvery = 50 * time.Millisecond
	defer func() { relayCheckEvery = oldEvery }()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = c.Write([]byte("RFB 003.008\n")); _, _ = io.Copy(io.Discard, c) }()
		}
	}()
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	for _, n := range []string{"k0club", "k0eoc"} {
		_ = AddAccount(pwf, n, Member, n+"-pass")
		_ = SetGrant(pwf, n, "rig:hf", Operate)
	}
	ptt := &atomic.Bool{}
	ts := newTLS(t, New(lockBackend{&fakeBackend{port: l.Addr().(*net.TCPAddr).Port}, ptt}, Options{PasswordFile: pwf, Logf: func(string, ...any) {}}))
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	u, _ := url.Parse(ts.URL)
	cfg, _ := websocket.NewConfig("wss://"+u.Host+"/ws/wsjtx", ts.URL)
	cfg.Protocol = []string{"binary"}
	cfg.TlsConfig = &tls.Config{InsecureSkipVerify: true}
	for _, ck := range club.Jar.Cookies(u) {
		cfg.Header.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	buf := make([]byte, 64)
	if _, err := ws.Read(buf); err != nil {
		t.Fatal(err)
	}
	lockPost(t, ts, eoc, "/api/locks/hf/request", "")
	lockPost(t, ts, club, "/api/locks/hf/answer", `{"accept":true}`)
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := ws.Read(buf); err == nil || os.IsTimeout(err) {
		t.Fatalf("the screen stayed open after the rig was handed over: %v", err)
	}
}
