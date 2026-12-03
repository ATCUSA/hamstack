package web

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeData2G serves what Data2G's page needs: its own login cookie on /api/session, and an echoing WebSocket at /ws.
// It records the Cookie headers it was sent.
func fakeData2G(t *testing.T) (int, func() []string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mu sync.Mutex
	var cookies []string
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				mu.Lock()
				cookies = append(cookies, req.Header.Get("Cookie"))
				mu.Unlock()
				switch req.URL.Path {
				case "/ws":
					fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: x\r\n\r\n")
					_, _ = io.Copy(c, br)
				case "/api/session":
					body := `{"ok":true}`
					if !strings.Contains(req.Header.Get("Cookie"), "data2g_session=abc") {
						body = `{"error":"log in"}`
					}
					fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
				default:
					body := "DATA2G PAGE"
					fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), cookies...) }
}

func TestModemPageIsServedOnlyToDashboardLogins(t *testing.T) {
	oldEvery := relayCheckEvery
	relayCheckEvery = 50 * time.Millisecond
	defer func() { relayCheckEvery = oldEvery }()
	port, sent := fakeData2G(t)
	s := New(&fakeBackend{}, Options{PasswordFile: pwFile(t), Logf: func(string, ...any) {}})
	dash := httptest_TLS(t, s)
	page := httptest.NewTLSServer(s.pageRelay(ModemPage{Name: "data2g@hf", Title: "Data2G (hf)", Target: port}, "443"))
	t.Cleanup(page.Close)
	c := clientFor(dash) // a cookie jar: like a browser, it sends the host's cookies to every port of it
	get := func(path string, hdr map[string]string) (int, string) {
		req, _ := http.NewRequest("GET", page.URL+path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}

	if code, body := get("/", nil); code != http.StatusUnauthorized || !strings.Contains(body, "Log in to the dashboard") {
		t.Fatalf("without a dashboard login: %d %s", code, body)
	}
	login(t, dash, c, "secret-pass")
	pu, _ := url.Parse(page.URL)
	c.Jar.SetCookies(pu, []*http.Cookie{{Name: "data2g_session", Value: "abc"}}) // the page's own login
	if code, body := get("/", nil); code != http.StatusOK || body != "DATA2G PAGE" {
		t.Fatalf("logged in: %d %s", code, body)
	}
	if code, body := get("/api/session", nil); code != http.StatusOK || !strings.Contains(body, `"ok"`) {
		t.Fatalf("the page's own cookie must reach it: %d %s", code, body)
	}
	for _, ck := range sent() {
		if strings.Contains(ck, cookieName) {
			t.Fatalf("the dashboard's login cookie reached the modem: %q", ck)
		}
	}
	req, _ := http.NewRequest("POST", page.URL+"/api/settings", strings.NewReader("{}"))
	req.Header.Set("Origin", "https://evil.example")
	if r, err := c.Do(req); err != nil || r.StatusCode != http.StatusForbidden {
		t.Fatalf("a write from another site: %v %v", r, err)
	}

	dialWS := func(origin string) (net.Conn, *bufio.Reader, int) {
		conn, err := tls.Dial("tcp", pu.Host, &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		var ck []string
		for _, k := range c.Jar.Cookies(pu) {
			ck = append(ck, k.Name+"="+k.Value)
		}
		fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nCookie: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n", pu.Host, origin, strings.Join(ck, "; "))
		br := bufio.NewReader(conn)
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			return conn, br, 0
		}
		return conn, br, resp.StatusCode
	}
	if conn, _, code := dialWS("https://evil.example"); code == http.StatusSwitchingProtocols {
		conn.Close()
		t.Fatal("another site's page must not reach the modem's WebSocket")
	}
	conn, br, code := dialWS(page.URL)
	defer conn.Close()
	if code != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade: %d", code)
	}
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = conn.Write([]byte("hello"))
	buf := make([]byte, 5)
	if _, err := io.ReadFull(br, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("relay: %q %v", buf, err)
	}
	last := sent()[len(sent())-1]
	if !strings.Contains(last, "data2g_session=abc") || strings.Contains(last, cookieName) {
		t.Errorf("the WebSocket gets the page's cookie only: %q", last)
	}
	// Logging out of the dashboard closes the open page's socket.
	lo, _ := http.NewRequest("POST", dash.URL+"/logout", nil)
	lo.Header.Set("Origin", dash.URL)
	if r, err := c.Do(lo); err == nil {
		r.Body.Close()
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := br.ReadByte(); err == nil || os.IsTimeout(err) {
		t.Fatalf("the page's socket stayed open after logging out: %v", err)
	}
}

func TestWithoutCookie(t *testing.T) {
	if got := withoutCookie("a=1; hamstack_session=x; data2g_session=y", "hamstack_session"); got != "a=1; data2g_session=y" {
		t.Errorf("%q", got)
	}
	if got := withoutCookie("hamstack_session=x", "hamstack_session"); got != "" {
		t.Errorf("%q", got)
	}
}

// Pat's page through the dashboard: mail with a compose grant and no radio taken; connecting with operate, which
// takes the radios; Pat's settings (they hold the Winlink password) for admins and owners only.
func TestPatPageTellsMailFromConnectingFromSettings(t *testing.T) {
	pat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "PAT "+r.URL.Path) }))
	defer pat.Close()
	port := pat.Listener.Addr().(*net.TCPAddr).Port
	s, _, pwf := accountsSetup(t, map[string]Level{"k0club": Member, "k1abc": Admin})
	page := ModemPage{Name: "pat", Title: "Pat (K0TEST)", Target: port, Profiles: []string{"station:k0test", "rig:hf"}, Pat: true}
	h := s.pageRelay(page, "443")
	login := func(name string) *http.Cookie {
		tok := name + "-cookie"
		all, _ := LoadAccounts(pwf)
		s.mu.Lock()
		s.sessions[hashToken(tok)] = time.Now().Add(time.Hour)
		for _, a := range all {
			if a.Name == name {
				s.who[hashToken(tok)] = loginOf{Name: name, Print: a.print()}
			}
		}
		s.mu.Unlock()
		return &http.Cookie{Name: cookieName, Value: tok}
	}
	do := func(c *http.Cookie, path string) int {
		req := httptest.NewRequest("GET", "https://127.0.0.1:9080"+path, nil)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	member, admin := login("k0club"), login("k1abc")
	if got := do(member, "/api/mailbox/in"); got != http.StatusForbidden {
		t.Errorf("no grant, no mail: %d", got)
	}
	if err := SetGrant(pwf, "k0club", "station:k0test", Compose); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{"/api/mailbox/in": 200, "/ui": 200, "/ws": 200, "/api/connect": 403, "/api/qsy": 403, "/api/disconnect": 403, "/api/config": 403, "/ui/config": 403} {
		if path == "/ws" {
			continue // a plain GET to /ws is just a page here
		}
		if got := do(member, path); got != want {
			t.Errorf("compose %s: %d, want %d", path, got, want)
		}
	}
	s.lockMu.Lock()
	held := len(s.locks)
	s.lockMu.Unlock()
	if held != 0 {
		t.Error("reading mail takes no radio")
	}
	_ = SetGrant(pwf, "k0club", "station:k0test", Operate)
	_ = SetGrant(pwf, "k0club", "rig:hf", Operate)
	if got := do(member, "/api/connect"); got != 200 {
		t.Errorf("operate connects: %d", got)
	}
	if got := do(member, "/api/config"); got != 403 {
		t.Errorf("but never reads Pat's settings, Winlink password and all: %d", got)
	}
	s.lockMu.Lock()
	l := s.locks["hf"]
	s.lockMu.Unlock()
	if l == nil || l.Holder != "k0club" {
		t.Errorf("connecting takes the radio: %+v", l)
	}
	if got := do(admin, "/api/config"); got == 403 {
		t.Error("an admin reaches Pat's settings")
	}
	if err := SetGrant(pwf, "k0club", "rig:hf", Compose); err == nil {
		t.Error("compose is for a station")
	}
}

// Data2G with no password shows a page naming commands a hamstack install does not have: the relay shows its own,
// leading to where the dashboard sets the password, and passes the page through once it is set.
func TestLockedModemPageLeadsToTheDashboard(t *testing.T) {
	port, _ := fakeData2G(t)
	s := New(&fakeBackend{}, Options{PasswordFile: pwFile(t), Logf: func(string, ...any) {}})
	dash := httptest_TLS(t, s)
	locked := true
	page := httptest.NewTLSServer(s.pageRelay(ModemPage{Name: "data2g@hf", Title: "Data2G (hf)", Target: port, Profiles: []string{"rig:hf"},
		Locked: func() bool { return locked }, SetURL: "/radios?rig=hf&set=data2g-password"}, "8443"))
	t.Cleanup(page.Close)
	c := clientFor(dash)
	login(t, dash, c, "secret-pass")
	get := func() (int, string) {
		r, err := c.Get(page.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	code, body := get()
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "needs a page password") || !strings.Contains(body, ":8443/radios?rig=hf&amp;set=data2g-password") || strings.Contains(body, "DATA2G PAGE") {
		t.Fatalf("locked: %d %s", code, body)
	}
	locked = false
	if code, body := get(); code != http.StatusOK || body != "DATA2G PAGE" {
		t.Fatalf("unlocked, the page itself: %d %s", code, body)
	}
}
