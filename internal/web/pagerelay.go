package web

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Some modems serve a web page of their own (Data2G's: waterfall, settings, PTT) at the root of a port, with no TLS,
// and their scripts use root paths ("/api/session", "/ws"), so it cannot be moved under a path of the dashboard. The
// dashboard serves each such page on a port of its own instead: HTTPS with the dashboard's certificate, on the
// dashboard's address, and only to a browser logged in to the dashboard. A browser sends a host's cookies to every
// port of it, so the dashboard login is seen there with nothing more to do. The modem itself then listens on this
// computer only.

// ModemPage is one such page: Port is where the dashboard serves it, Target the modem's own port on localhost.
type ModemPage struct {
	Name   string // "data2g@hf"
	Title  string // "Data2G (hf)"
	Port   int
	Target int
	// Profiles are what the page operates: a member needs a grant on each, and the page takes the locks of the rigs
	// among them. Pat's are its station and every rig it can connect through; a modem's, its rig.
	Profiles []string
	// Pat is Pat's page, whose requests are told apart (patNeed): reading and writing mail, connecting, and Pat's own
	// settings, which hold the Winlink password.
	Pat bool
	// Locked, when set, says the page cannot be used yet: Data2G shows nothing until it has a password, and its own
	// locked page names commands a hamstack install does not have (data2g-web, data2g-gui). The relay shows a page of
	// its own instead, leading to where the password is set.
	Locked func() bool
	// SetURL is where Locked's page sends people: a path on the dashboard.
	SetURL string
}

// ModemPages is implemented by a backend whose modems have pages to serve this way.
type ModemPages interface {
	ModemPages() []ModemPage
}

// pageRelayEvery is how often the relays follow the setup (a page turned on or off, a rig added).
var pageRelayEvery = 10 * time.Second

// withoutCookie is a Cookie header with one cookie taken out.
func withoutCookie(header, name string) string {
	var keep []string
	for _, c := range strings.Split(header, ";") {
		c = strings.TrimSpace(c)
		if c == "" || strings.HasPrefix(c, name+"=") {
			continue
		}
		keep = append(keep, c)
	}
	return strings.Join(keep, "; ")
}

// withoutOwnCookies is a Cookie header without the dashboard's own cookies, which no modem or program is to see.
func withoutOwnCookies(header string) string {
	return withoutCookie(withoutCookie(header, cookieName), formCookie)
}

func isUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// pageRelay is the handler for one modem page.
func (s *Server) pageRelay(p ModemPage, dashPort string) http.Handler {
	target := &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(p.Target)}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			if c := withoutOwnCookies(pr.Out.Header.Get("Cookie")); c != "" {
				pr.Out.Header.Set("Cookie", c)
			} else {
				pr.Out.Header.Del("Cookie")
			}
			if _, ok := pr.In.Context().Value(formPassKey{}).(string); ok {
				for _, h := range []string{"Accept-Encoding", "Range", "If-Range"} { // the answer is edited: all of it, as text
					pr.Out.Header.Del(h)
				}
			}
		},
		ModifyResponse: addFormPass,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, errFormTooBig) {
				http.Error(w, p.Title+": "+err.Error(), http.StatusBadGateway)
				return
			}
			http.Error(w, p.Title+"'s page is not answering: is the modem running?", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.Pat {
			if as, ok := s.formRequest(r, p); ok {
				proxy.ServeHTTP(w, as)
				return
			}
		}
		if !s.loggedIn(r) {
			host, _, err := net.SplitHostPort(r.Host)
			if err != nil {
				host = r.Host
			}
			dash := "https://" + net.JoinHostPort(host, dashPort) + "/"
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><meta name=viewport content=\"width=device-width\"><title>%s</title>"+
				"<p>%s's page is shown to the hamstack dashboard's logins only. <a href=\"%s\">Log in to the dashboard</a>, then come back to this page.</p>",
				html.EscapeString(p.Title), html.EscapeString(p.Title), html.EscapeString(dash))
			return
		}
		if p.Locked != nil && !isUpgrade(r) && p.Locked() {
			host, _, err := net.SplitHostPort(r.Host)
			if err != nil {
				host = r.Host
			}
			set := "https://" + net.JoinHostPort(host, dashPort) + p.SetURL
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><meta name=viewport content=\"width=device-width\"><meta http-equiv=refresh content=5><title>%[1]s</title>"+
				"<body style=\"font-family:system-ui,sans-serif;max-width:40em;margin:3em auto;padding:0 1em;line-height:1.5\">"+
				"<h1>%[1]s needs a page password</h1><p>Its page stays locked until it has one: the page can change its settings and key the radio.</p>"+
				"<p><a href=\"%[2]s\" style=\"display:inline-block;padding:.6em 1em;background:#2f6fde;color:#fff;border-radius:6px;text-decoration:none\">Set the password in the dashboard</a></p>"+
				"<p style=\"color:#666\">This page opens by itself once the password is set. (In a terminal: <code>hamstack data2g password</code>.)</p>",
				html.EscapeString(p.Title), html.EscapeString(set))
			return
		}
		profiles := p.Profiles
		if len(profiles) == 0 {
			profiles = []string{"*"} // a page that names nothing it operates needs a grant on everything
		}
		pageRule := operating(func(*http.Request) []string { return profiles })
		// An open socket also ends when the page now belongs to something else (another station on the same port).
		samePage := func() bool {
			be, ok := s.be.(ModemPages)
			if !ok {
				return false
			}
			for _, q := range be.ModemPages() {
				if q.Port == p.Port {
					return q.Name == p.Name && q.Target == p.Target && slices.Equal(q.Profiles, p.Profiles)
				}
			}
			return false
		}
		lockRigs := profiles
		a := s.accountOf(r)
		need := needOperate
		if p.Pat {
			need = patNeed(r.URL.Path)
		}
		if err := s.pageAllowed(a, r, need, pageRule, profiles); err != nil {
			var locked *LockedError
			switch {
			case errors.As(err, &locked):
				http.Error(w, p.Title+": "+err.Error(), http.StatusConflict)
			default:
				http.Error(w, p.Title+": "+err.Error(), http.StatusForbidden)
			}
			return
		}
		if need == needOperate {
			if err := s.takeLocks(a, lockRigs); err != nil { // what can transmit takes the radios; reading mail does not
				http.Error(w, p.Title+": "+err.Error(), http.StatusConflict)
				return
			}
		}
		if (r.Method != http.MethodGet && r.Method != http.MethodHead || isUpgrade(r)) && (!sameOrigin(r) || isUpgrade(r) && r.Header.Get("Origin") == "") {
			http.Error(w, "cross-origin request refused", http.StatusForbidden)
			return
		}
		if isUpgrade(r) {
			// Through the dashboard's own relay, so the socket closes when the login ends.
			still := func() bool {
				a := s.accountOf(r)
				if need != needOperate { // Pat's status feed: what reading the mail needs, checked again
					return s.pageAllowed(a, r, need, pageRule, profiles) == nil && samePage()
				}
				return s.allowed(pageRule, r, a) == nil && s.holdsAll(a, lockRigs) && samePage() // never takes a rig back
			}
			s.relayWS(w, r.WithContext(context.WithValue(r.Context(), stillKey{}, still)), p.Target, p.Title, r.URL.RequestURI(), withoutOwnCookies(r.Header.Get("Cookie")))
			return
		}
		if p.Pat {
			s.followForm(r, p)
		}
		if p.Pat && opensForm(r) {
			var done bool
			if r, done = s.giveFormPass(w, r, p); done {
				return
			}
		}
		proxy.ServeHTTP(w, r)
	})
}

// pageRelays starts and stops the relays as the backend's pages come and go, until ctx ends.
func (s *Server) pageRelays(ctx context.Context, host, dashPort string, tlsCfg *tls.Config) {
	be, ok := s.be.(ModemPages)
	if !ok {
		return
	}
	var mu sync.Mutex
	running := map[string]*http.Server{} // by "name:port:target"
	follow := func() {
		want := map[string]ModemPage{}
		for _, p := range be.ModemPages() {
			want[fmt.Sprintf("%s:%d:%d:%v", p.Name, p.Port, p.Target, p.Profiles)] = p
		}
		mu.Lock()
		defer mu.Unlock()
		for k, srv := range running {
			if _, ok := want[k]; !ok {
				_ = srv.Close()
				delete(running, k)
			}
		}
		for k, p := range want {
			if _, ok := running[k]; ok {
				continue
			}
			srv := &http.Server{Addr: net.JoinHostPort(host, strconv.Itoa(p.Port)), Handler: s.pageRelay(p, dashPort), TLSConfig: tlsCfg,
				ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: s.serverErrorLog()}
			l, err := net.Listen("tcp", srv.Addr)
			if err != nil {
				s.opt.Logf("dashboard: cannot serve %s's page on port %d: %v", p.Title, p.Port, err)
				continue
			}
			running[k] = srv
			s.opt.Logf("dashboard: %s's page on https://%s", p.Title, srv.Addr)
			if alsoLoopback(host) { // and on localhost, as the dashboard is
				if lo, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Port))); err == nil {
					go func() { _ = srv.ServeTLS(redirectPlainHTTP(lo), "", "") }()
				}
			}
			go func() {
				if err := srv.ServeTLS(redirectPlainHTTP(l), "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
					s.opt.Logf("dashboard: %s's page: %v", p.Title, err)
				}
			}()
		}
	}
	follow()
	t := time.NewTicker(pageRelayEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			mu.Lock()
			for _, srv := range running {
				_ = srv.Close()
			}
			mu.Unlock()
			return
		case <-t.C:
			follow()
		}
	}
}

// What a page request needs.
const (
	needOperate = iota // can make the radio transmit: a grant to operate every profile, and the rigs' locks
	needMail           // Pat's mail and status: a grant to compose (or operate) on the station
	needAdmin          // Pat's own settings, which hold the Winlink password: an admin or owner account
)

// patNeed tells Pat's requests apart by their path (Pat's api/api.go and web/web.go).
func patNeed(path string) int {
	switch {
	case path == "/api/connect" || path == "/api/qsy" || path == "/api/disconnect": // connecting transmits; qsy tunes the radio; disconnect cuts a connection
		return needOperate
	case path == "/ui/config" || strings.HasPrefix(path, "/api/config") || path == "/api/reload" ||
		strings.HasPrefix(path, "/api/winlink-account") || path == "/api/formsUpdate":
		return needAdmin
	}
	return needMail
}

// pageAllowed checks one page request against what it needs.
func (s *Server) pageAllowed(a Account, r *http.Request, need int, operate rule, profiles []string) error {
	switch need {
	case needAdmin:
		if !a.Level.AtLeast(Admin) {
			return fmt.Errorf("Pat's settings hold the station's Winlink password: they are for admin and owner accounts")
		}
		return nil
	case needMail:
		var stations []string
		for _, p := range profiles {
			if strings.HasPrefix(p, "station:") {
				stations = append(stations, p)
			}
		}
		if len(stations) == 0 {
			stations = []string{"*"}
		}
		groups, grants, err := LoadAccess(s.opt.PasswordFile)
		if err != nil {
			s.opt.Logf("dashboard: %v", err)
		}
		if !mayAccess(a, groups, grants, stations, Compose) {
			return fmt.Errorf("the %s account may only watch here: reading and writing the station's mail needs a compose or operate grant on it", a.Name)
		}
		return nil
	}
	if err := s.allowed(operate, r, a); err != nil {
		return err
	}
	return nil
}
