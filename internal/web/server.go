// Package web is hamstack's browser dashboard: the services and their state, controls, links to the programs'
// own web UIs, and desktop programs or the whole desktop in the browser through noVNC. The dashboard is the
// only way in: the VNC servers listen on localhost, and the dashboard relays a browser's WebSocket to them
// only after a login.
package web

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ATCUSA/hamstack/internal/updates"
	"golang.org/x/net/websocket"
)

// Service is one row of the services table.
type Service struct {
	Name     string `json:"name"`  // "rigctld@hf", "pat"
	What     string `json:"what"`  // "rig control"
	State    string `json:"state"` // "running", "stopped", "failed", "no radio", "starting", "not installed"
	Since    string `json:"since,omitempty"`
	Enabled  bool   `json:"enabled"`            // starts at login/boot
	Control  bool   `json:"control"`            // the dashboard may start and stop it
	Self     bool   `json:"self,omitempty"`     // it is the dashboard itself: it can only be restarted from here
	LinkPort int    `json:"linkPort,omitempty"` // its own web UI, on this computer, if any
	Scheme   string `json:"scheme,omitempty"`   // "http" or "https"
	Note     string `json:"note,omitempty"`     // for instance "web UI on this computer only"
	// SwitchRig and SwitchFrom are set on a standby modem: the rig that can switch to it, and the modem it runs now.
	Link       string `json:"link,omitempty"` // a page of its own on this dashboard (ardopcf's screen), when it shows one
	SwitchRig  string `json:"switchRig,omitempty"`
	SwitchFrom string `json:"switchFrom,omitempty"`
}

// App is one desktop program the dashboard can open in the browser.
type App struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	Package   string `json:"package"`
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Enabled   bool   `json:"enabled"` // it starts at login
	Radio     bool   `json:"radio"`   // uses the radio's sound card
	Kind      string `json:"kind"`    // browser: a program shown through the browser; web: a program with a web page of its own
	LinkPort  int    `json:"linkPort,omitempty"`
	Scheme    string `json:"scheme,omitempty"`
	Note      string `json:"note,omitempty"`
}

type RemoteCheck struct {
	Name   string `json:"name"`
	Ready  bool   `json:"ready"`
	Detail string `json:"detail"`
}

// State is what the dashboard shows.
type State struct {
	BrowserReady   bool             `json:"browserReady"`
	Updates        updates.Snapshot `json:"updates"`
	Pending        []string         `json:"pending"`
	Notices        []string         `json:"notices"`
	Reboot         bool             `json:"reboot"`
	RemoteChecks   []RemoteCheck    `json:"remoteChecks"`
	DesktopNote    string           `json:"desktopNote"`
	Station        string           `json:"station"`
	Site           string           `json:"site"`
	Grid           string           `json:"grid"`
	RadioUser      string           `json:"radioUser,omitempty"` // the program that has the radio's sound card now
	Services       []Service        `json:"services"`
	Apps           []App            `json:"apps"`
	Unused         []Unused         `json:"unused,omitempty"` // installed programs that run as a service but that no rig uses yet
	Desktop        bool             `json:"desktop"`          // the computer's desktop can be shared
	DesktopRunning bool             `json:"desktopRunning"`
	Pages          []PageLink       `json:"pages,omitempty"` // web pages the dashboard serves on ports of their own (Pat's, Data2G's)
}

// PageLink is a page served on a port of its own: the browser opens https://<the dashboard's host>:Port/.
type PageLink struct {
	Title string `json:"title"`
	Port  int    `json:"port"`
}

// Unused is a program that is installed and could run as a service, but nothing is set up to run it: it would
// otherwise be invisible. Rigs are the rigs it could be set up on.
type Unused struct {
	Name   string         `json:"name"`
	Desc   string         `json:"desc"`
	Kind   string         `json:"kind"`             // what setting it up means: "modem"
	Rigs   []string       `json:"rigs"`             // rigs that have no modem yet and could use it
	Switch []UnusedSwitch `json:"switch,omitempty"` // rigs that run another modem of the same kind, which this could replace
	Note   string         `json:"note,omitempty"`
}

// UnusedSwitch is a rig whose modem an unused program could replace.
type UnusedSwitch struct {
	Rig  string   `json:"rig"`
	From string   `json:"from"`
	Alt  []string `json:"alt,omitempty"` // the modems it can already switch to
}

// Backend is what the dashboard needs from hamstack.
type Backend interface {
	State() State
	Control(service, verb string) error // verb: start, stop, restart
	OpenApp(name string) error          // start the program on its display (stopping the HF modem first if it needs the radio)
	CloseApp(name string) error
	OpenDesktop() error
	CloseDesktop() error
	Target(name string) (port int, ok bool) // the localhost VNC port of a running program, or of "desktop"
}

// Options configure the server.
type Options struct {
	Addr         string // ":443"
	CertFile     string
	KeyFile      string
	PasswordFile string
	SessionFile  string        // where logins are kept so they survive a restart; empty keeps them in memory only
	NoVNCPath    func() string // dynamically resolve assets after installing them
	NoVNCDir     string        // noVNC's web files; "" if noVNC is not installed
	// RequireTwoFactor, when it says so, keeps accounts without two-factor sign-in out until they set it up.
	RequireTwoFactor func() bool
	LockFile         string               // where radio locks are kept across a restart; empty keeps them in memory
	AuditFile        string               // the audit log (logins, locks, account changes); empty keeps none
	LockRequestTime  func() time.Duration // how long a holder has to answer a request; 0 or nil is 5 minutes
	PublicStatus     func() bool          // whether the status screen (no login) is shown; nil is no
	Logf             func(format string, args ...any)
}

// Server is the dashboard.
type Server struct {
	be  Backend
	opt Options

	mu         sync.Mutex
	sessions   map[string]time.Time // hash of the login cookie -> expiry
	formPasses map[string]formPass  // by the pass's value: what lets Pat's sandboxed form windows through
	formUses   uint64               // orders them, oldest first
	who        map[string]loginOf   // hash of the login cookie -> its account; a login missing here is the owner's
	lastSave   time.Time
	pwPrint    string               // fingerprint of the owner's password, for logins made before accounts
	pwCheck    time.Time            // when the accounts were last compared
	failures   map[string][]failure // per address: wrong tries, each with the account it was against
	pending    map[string]int       // password checks under way, per address: they count against the limit as they start
	checking   chan struct{}        // at most two password checks at once: each is a deliberately slow hash
	totpLast   map[string]int64     // account -> step of the last two-factor code accepted: a code works once
	enrolling  map[string]enrolling // account -> the two-factor key shown to it, until it confirms a code
	enrollMu   sync.Mutex           // two-factor setup steps, one at a time
	lockMu     sync.Mutex           // the radio locks; taken before s.mu, never inside it
	locks      map[string]*radioLock
	status     statusCache // the status screen's last answer
}

const (
	cookieName   = "hamstack_session"
	sessionTTL   = 12 * time.Hour
	failWindow   = 10 * time.Minute
	failLimit    = 5
	lockDuration = 5 * time.Minute
)

//go:embed page/*
var pages embed.FS

//go:embed assets/*
var assets embed.FS

// LogoSVG is hamstack's logo, for the desktop launchers as well as the dashboard.
func LogoSVG() []byte { b, _ := assets.ReadFile("assets/logo.svg"); return b }

// icon serves one of the logo files. They need no login: the browser asks for them on the login page too, and
// there is nothing in them to protect.
func icon(file, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, err := assets.ReadFile("assets/" + file)
		if err != nil {
			http.NotFound(w, nil)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(b)
	}
}

var tmpl = template.Must(template.ParseFS(pages, "page/*.html"))

// New makes a dashboard server.
func New(be Backend, o Options) *Server {
	if o.Logf == nil {
		o.Logf = log.Printf
	}
	s := &Server{be: be, opt: o, sessions: map[string]time.Time{}, who: map[string]loginOf{}, failures: map[string][]failure{}, pending: map[string]int{}, totpLast: map[string]int64{}, enrolling: map[string]enrolling{}, locks: map[string]*radioLock{}, checking: make(chan struct{}, 2)}
	s.loadSessions()
	s.loadLocks()
	s.pwPrint = s.passwordPrint()
	return s
}

// Handler is the dashboard's HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range s.routes() {
		mux.HandleFunc(rt.pattern, s.guard(rt.rule, rt.handler))
	}
	return securityHeaders(mux)
}

// route is one of the dashboard's addresses and the rule for who may use it. Every route names its rule: a rule
// left empty refuses everyone, so a route added without thinking about access is closed, not open.
type route struct {
	pattern string
	rule    rule
	handler http.HandlerFunc
}

// rule is who may use a route: anyone (public), a logged-in account of at least level min, and, for what can make
// the radio transmit, an account allowed to operate every profile operate returns (owners and admins always are).
type rule struct {
	public  bool
	min     Level
	operate func(*http.Request) []string
	screens bool // the route's {name} can be the console or the whole desktop: those are for owners
}

var (
	public = rule{public: true}
	view   = rule{min: Member}
	admin  = rule{min: Admin}
	owner  = rule{min: Owner}
)

func operating(profiles func(*http.Request) []string) rule {
	return rule{min: Member, operate: profiles}
}

// screen is operating for a program's screen, whose name can also be the owner-only console or desktop.
func screen(profiles func(*http.Request) []string) rule {
	return rule{min: Member, operate: profiles, screens: true}
}

// rigOf is the rig a route names in its path, when the station has it: a made-up name is no rig (a grant on
// everything is then needed, and no lock is taken in that name).
func (s *Server) rigOf(param string) func(*http.Request) []string {
	return func(r *http.Request) []string { return s.profilesOf("rig", r.PathValue(param)) }
}

func (s *Server) routes() []route {
	services := func(r *http.Request) []string { return s.profilesOf("service", r.PathValue("name")) }
	programs := func(r *http.Request) []string { return s.profilesOf("app", r.PathValue("name")) }
	out := []route{
		{"GET /logo.svg", public, icon("logo.svg", "image/svg+xml")},
		{"GET /favicon.svg", public, icon("logo.svg", "image/svg+xml")},
		{"GET /favicon.ico", public, icon("favicon.ico", "image/x-icon")},
		{"GET /apple-touch-icon.png", public, icon("apple-touch-icon.png", "image/png")},
		{"GET /login", public, s.loginPage},
		{"POST /login", public, s.login},
		{"POST /logout", public, s.logout},
		{"GET /status", public, s.statusPage}, // read only, and can be turned off (Settings)
		{"GET /api/status", public, s.statusAPI},
		{"GET /api/state", view, s.state},
		{"GET /api/manage", view, s.management},
		{"POST /api/manage", admin, s.action(s.management)},
		{"GET /api/accounts", view, s.accountsGet},
		{"GET /api/locks", view, s.locksGet},
		{"POST /api/locks/{rig}/{verb}", view, s.action(s.locksPost)}, // each action checks its own rules
		{"GET /api/audit", admin, s.auditGet},
		{"POST /api/accounts", view, s.action(s.accountsPost)}, // each action checks its own rules
		{"POST /api/service/{name}/{verb}", operating(services), s.action(s.control)},
		{"POST /api/app/{name}/close", operating(programs), s.action(s.closeApp)},
		{"POST /api/app/{name}/{verb}", operating(programs), s.action(s.appVerb)},
		{"GET /apps/{name}", view, s.appPageView},
		{"GET /api/apps/{name}", view, s.appPageData},
		{"GET /api/jobs", view, s.jobList},
		{"GET /api/jobs/{id}", view, s.jobGet},
		{"POST /api/jobs/{id}/cancel", admin, s.action(s.jobCancel)},
		{"GET /api/logs/{name}", view, s.logsGet},
		{"POST /api/report", admin, s.action(s.reportPost)}, // every service's log and config: an admin's
		{"POST /api/desktop/close", owner, s.action(s.closeDesktop)},
		{"GET /api/rigs", view, s.rigStates},
		{"GET /api/radio", view, s.radioData},
		{"POST /api/radio/{id}/level", operating(s.rigOf("id")), s.action(s.radioLevel)},
		{"POST /api/radio/{id}/setup", operating(s.rigOf("id")), s.action(s.radioSetup)},
		{"POST /api/rig/{id}/set", operating(s.rigOf("id")), s.action(s.rigSet)},
		{"POST /api/rig/{id}/tune", operating(s.rigOf("id")), s.action(s.rigTune)},
		{"POST /api/rig/{id}/abort", view, s.action(s.rigAbort)}, // stopping a transmission makes nothing more dangerous
		{"GET /vnc/{name}", screen(programs), s.vnc},
		{"GET /ws/{name}", screen(programs), s.ws},
		{"GET /ardop/{rig}/{$}", operating(s.rigOf("rig")), s.ardopFile("/")}, // ardopcf's screen has buttons that make it send
		{"GET /ardop/{rig}/webgui.js", operating(s.rigOf("rig")), s.ardopFile("/webgui.js")},
		{"GET /ardop/{rig}/ws", operating(s.rigOf("rig")), s.ardopWS},
		{"GET /xara/{rig}/{$}", operating(s.rigOf("rig")), s.xaraFile}, // the relay passes the browser's input on to xara
		{"GET /xara/{rig}/ws", operating(s.rigOf("rig")), s.xaraWS},
		{"GET /xara/{rig}/{file}", operating(s.rigOf("rig")), s.xaraFile},
		{"GET /novnc/", view, func(w http.ResponseWriter, r *http.Request) {
			dir := s.noVNCDir()
			if dir == "" {
				http.NotFound(w, r)
				return
			}
			http.StripPrefix("/novnc/", http.FileServer(http.Dir(dir))).ServeHTTP(w, r)
		}},
	}
	for _, p := range pagesList {
		path := "GET " + p.Path
		if p.Path == "/" {
			path = "GET /{$}"
		}
		out = append(out, route{path, view, s.page(p)})
	}
	return out
}

// guard applies a route's rule.
func (s *Server) guard(rl rule, next http.HandlerFunc) http.HandlerFunc {
	if rl.public {
		return next
	}
	if rl.min.rank() == 0 {
		return func(w http.ResponseWriter, r *http.Request) { http.Error(w, "forbidden", http.StatusForbidden) }
	}
	return s.auth(func(w http.ResponseWriter, r *http.Request) {
		a := requestAccount(r)
		err := s.allowed(rl, r, a)
		if err == nil && rl.operate != nil {
			err = s.takeLocks(a, rl.operate(r)) // the first action that operates a rig takes it
		}
		if err != nil {
			var locked *LockedError
			if errors.As(err, &locked) && !strings.HasPrefix(r.URL.Path, "/api/") {
				http.Error(w, err.Error(), http.StatusConflict) // a page or screen opened in a tab: words, not JSON
				return
			}
			if errors.As(err, &locked) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "radio-locked", "error": err.Error(), "rig": locked.Rig, "holder": locked.Holder})
				return
			}
			replyErr(w, http.StatusForbidden, err)
			return
		}
		// An open screen asks again every few seconds, so a revoked grant or a lowered level closes it.
		still := func() bool { return s.allowed(rl, r, s.accountOf(r)) == nil }
		next(w, r.WithContext(context.WithValue(r.Context(), stillKey{}, still)))
	})
}

type stillKey struct{}

// stillAllowed reports whether the request's account may still do what it was let in for. A request that came by no
// route's rule may not.
func stillAllowed(r *http.Request) bool {
	f, ok := r.Context().Value(stillKey{}).(func() bool)
	return ok && f()
}

// allowed checks a rule for an account: its level, for a screen route the owner-only console and desktop, and the
// grants for what it operates.
func (s *Server) allowed(rl rule, r *http.Request, a Account) error {
	if !a.Level.AtLeast(rl.min) {
		return fmt.Errorf("the %s account cannot do this: it needs an account with the %s level or higher (ask the station's owner)", a.Name, rl.min)
	}
	if rl.screens {
		if n := r.PathValue("name"); (n == "console" || n == "desktop") && !a.Level.AtLeast(Owner) {
			return fmt.Errorf("the %s account cannot open this: the console and the whole desktop are for owner accounts", a.Name)
		}
	}
	if rl.operate != nil {
		profiles := rl.operate(r)
		if len(profiles) == 0 {
			profiles = []string{"*"} // affects nothing hamstack can name: a grant on everything, not none at all
		}
		if !s.mayOperateNow(a, profiles) {
			return fmt.Errorf("the %s account may only watch here: operating it needs a grant (an admin, on the station computer: hamstack dashboard access grant NAME PROFILE operate)", a.Name)
		}
		for _, id := range rigsOf(profiles) {
			s.lockMu.Lock()
			s.sweepLocksLocked()
			l := s.locks[id]
			s.lockMu.Unlock()
			if l != nil && l.Holder != a.Name {
				return &LockedError{Rig: id, Holder: l.Holder} // an open screen closes when the rig is someone else's
			}
		}
	}
	return nil
}

// mayOperateNow is mayOperate with the station's current groups and grants.
func (s *Server) mayOperateNow(a Account, profiles []string) bool {
	groups, grants, err := LoadAccess(s.opt.PasswordFile)
	if err != nil {
		s.opt.Logf("dashboard: %v", err)
	}
	return mayOperate(a, groups, grants, profiles)
}

// Profiles is implemented by a backend that knows which profiles ("rig:ID", "station:ID") a service or a program
// affects. Without it, operating anything needs a grant on every profile ("*").
type Profiles interface {
	ProfilesOf(kind, name string) []string // kind is "service", "app" or "rig" (the rig itself, if the station has it)
}

func (s *Server) profilesOf(kind, name string) []string {
	if p, ok := s.be.(Profiles); ok {
		return p.ProfilesOf(kind, name)
	}
	if kind == "rig" {
		return []string{"rig:" + name} // a backend that cannot say: the rig as named
	}
	return []string{"*"}
}

// alsoLoopback says whether a listen host is one address that loopback does not reach (a LAN address), so the server
// listens on 127.0.0.1 too.
func alsoLoopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && !ip.IsLoopback() && !ip.IsUnspecified()
}

// ListenAndServe serves the dashboard over HTTPS. A renewed certificate is picked up on the next connection,
// with no restart.
func (s *Server) ListenAndServe() error {
	cl := &certLoader{cert: s.opt.CertFile, key: s.opt.KeyFile}
	if _, err := cl.get(); err != nil {
		return err
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return cl.get() }}
	srv := &http.Server{
		Addr:              s.opt.Addr,
		Handler:           s.Handler(),
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          s.serverErrorLog(),
	}
	if host, port, err := net.SplitHostPort(s.opt.Addr); err == nil {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go s.pageRelays(ctx, host, port, tlsCfg)
		if alsoLoopback(host) {
			// "The network" listens on the LAN address, which loopback does not reach: localhost works too.
			lo := net.JoinHostPort("127.0.0.1", port)
			if l, err := net.Listen("tcp", lo); err == nil {
				s.opt.Logf("dashboard also on https://%s", lo)
				go func() { _ = srv.ServeTLS(redirectPlainHTTP(l), "", "") }()
			} else {
				s.opt.Logf("dashboard: cannot also listen on %s: %v", lo, err)
			}
		}
		if port == "443" {
			s.redirectPort80(host)
		}
	}
	l, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	s.opt.Logf("dashboard on https://%s (plain http:// on this port is sent to https://)", s.opt.Addr)
	return srv.ServeTLS(redirectPlainHTTP(l), "", "")
}

// redirectPort80 sends plain http://HOST/ on to the dashboard, when the dashboard has the standard HTTPS port and
// port 80 is free and open to this user (the kernel keeps ports under its unprivileged limit for root). Otherwise
// it says why once and goes on: the dashboard does not depend on it.
func (s *Server) redirectPort80(host string) {
	hosts := []string{host}
	if alsoLoopback(host) {
		hosts = append(hosts, "127.0.0.1")
	}
	for _, h := range hosts {
		addr := net.JoinHostPort(h, "80")
		l, err := net.Listen("tcp", addr)
		if err != nil {
			s.opt.Logf("dashboard: plain http://%s/ is not redirected: %v", h, err)
			continue
		}
		srv := &http.Server{Handler: portRedirect("443"), ReadHeaderTimeout: 10 * time.Second, ErrorLog: s.serverErrorLog()}
		go func() { _ = srv.Serve(l) }()
		s.opt.Logf("dashboard: http://%s/ is sent to https://", h)
	}
}

// serverErrorLog drops the TLS handshake noise from scanners and browsers that distrust the certificate; anything
// else (a handler that panicked, for one) is still logged.
func (s *Server) serverErrorLog() *log.Logger { return log.New(serverLog{s.opt.Logf}, "", 0) }

// serverLog passes the HTTP server's own messages on, without the TLS handshake errors every scanner causes.
type serverLog struct{ logf func(string, ...any) }

func (l serverLog) Write(b []byte) (int, error) {
	if line := strings.TrimSpace(string(b)); line != "" && !strings.Contains(line, "TLS handshake error") {
		l.logf("dashboard: %s", line)
	}
	return len(b), nil
}

// certLoader reloads the certificate when its files change (step ca renew, certbot...).
type certLoader struct {
	cert, key string
	mu        sync.Mutex
	loaded    *tls.Certificate
	mtime     time.Time
}

func (c *certLoader) get() (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fi, err := os.Stat(c.cert)
	if err != nil {
		if c.loaded != nil {
			return c.loaded, nil
		}
		return nil, err
	}
	if c.loaded == nil || !fi.ModTime().Equal(c.mtime) {
		crt, err := tls.LoadX509KeyPair(c.cert, c.key)
		if err != nil {
			if c.loaded != nil {
				return c.loaded, nil // mid-renewal: keep serving the old one
			}
			return nil, err
		}
		c.loaded, c.mtime = &crt, fi.ModTime()
	}
	return c.loaded, nil
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		// noVNC is shown in its own tab; nothing should frame the dashboard.
		w.Header().Set("X-Frame-Options", "DENY")
		h.ServeHTTP(w, r)
	})
}

// ---- sessions and login ----

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) loggedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	return s.sessionAlive(hashToken(c.Value), true)
}

// sessionAlive reports whether the login with this cookie hash still holds. slide extends it (a page or API call);
// an open remote screen checks without extending, so that it cannot keep a login alive by itself.
func (s *Server) sessionAlive(key string, slide bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.pwCheck) > 5*time.Second { // a changed password or a removed account ends its logins, at once
		s.pwCheck = time.Now()
		s.dropStaleLoginsLocked()
	}
	exp, ok := s.sessions[key]
	if !ok || time.Now().After(exp) {
		delete(s.sessions, key)
		delete(s.who, key)
		return false
	}
	if slide {
		s.sessions[key] = time.Now().Add(sessionTTL)
		if time.Since(s.lastSave) > saveEvery {
			s.saveSessionsLocked()
		}
	}
	return true
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.loggedIn(r) {
			next(w, r.WithContext(context.WithValue(r.Context(), accountKey{}, s.accountOf(r))))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/") {
			http.Error(w, "not logged in", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
	}
}

// sameOrigin rejects requests made by other sites. The session cookie is SameSite=Strict already; this also
// covers browsers that send no SameSite information.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("Sec-Fetch-Site") == "" || r.Header.Get("Sec-Fetch-Site") == "same-origin" || r.Header.Get("Sec-Fetch-Site") == "none"
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

// action guards a state-changing API call: same origin, and the header the dashboard's script sends (a form
// on another site cannot send it).
func (s *Server) action(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) || r.Header.Get("X-Hamstack") != "1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

// checkPassword is CheckPassword; a variable so that a test can count the guesses.
var checkPassword = CheckPassword

// reserve counts a password check against ip before it runs, and refuses it when ip has had too many wrong ones
// lately. Counting at the start, not when the answer is known, is what keeps fifty requests sent at once from being
// fifty guesses. It also forgets addresses whose failures are old, so the list cannot grow without end.
func (s *Server) reserve(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for addr, times := range s.failures {
		var recent []failure
		for _, f := range times {
			if time.Since(f.at) < failWindow {
				recent = append(recent, f)
			}
		}
		if len(recent) == 0 {
			delete(s.failures, addr)
		} else {
			s.failures[addr] = recent
		}
	}
	recent := s.failures[ip]
	if len(recent)+s.pending[ip] >= failLimit && (len(recent) == 0 || time.Since(recent[len(recent)-1].at) < lockDuration) {
		return false
	}
	s.pending[ip]++
	return true
}

// unreserve ends a check reserve allowed without counting it either way.
func (s *Server) unreserve(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[ip]--; s.pending[ip] <= 0 {
		delete(s.pending, ip)
	}
}

// failure is one wrong try from an address, and the account it was against.
type failure struct {
	at      time.Time
	account string
}

// release ends a check reserve allowed. A wrong try is a failure against account; a right one clears that account's
// failures from ip, and only those: logging in to one's own account must not reset guesses at another's.
func (s *Server) release(ip string, ok bool, account string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[ip]--; s.pending[ip] <= 0 {
		delete(s.pending, ip)
	}
	if !ok {
		s.failures[ip] = append(s.failures[ip], failure{at: time.Now(), account: account})
		return
	}
	left := slices.DeleteFunc(s.failures[ip], func(f failure) bool { return f.account == account })
	if len(left) == 0 {
		delete(s.failures, ip)
	} else {
		s.failures[ip] = left
	}
}

// tryPassword checks the owner's password typed at ip: tryAccount for the owner account.
func (s *Server) tryPassword(ip, password string) (ok, locked bool) {
	_, ok, locked = s.tryAccount(ip, OwnerName, password)
	return ok, locked
}

// tryAccount checks an account's password typed at ip, within the limits: locked is true when it was not checked at
// all because ip has had too many wrong ones.
func (s *Server) tryAccount(ip, name, password string) (acct Account, ok, locked bool) {
	if !s.reserve(ip) {
		return Account{}, false, true
	}
	acct, ok = s.checkAccount(name, password)
	if ok {
		s.unreserve(ip) // a confirmation is not a sign-in: it leaves earlier wrong tries (codes too) counted
	} else {
		s.release(ip, false, name)
	}
	return acct, ok, false
}

// checkAccount checks an account's password, with no limits of its own (the caller holds a reserve). An unknown name
// costs the same slow check, so guessing names by timing learns nothing, and counts as a wrong password.
func (s *Server) checkAccount(name, password string) (Account, bool) {
	if readPasswordHash(s.opt.PasswordFile) == "" {
		return Account{}, false
	}
	all, err := LoadAccounts(s.opt.PasswordFile)
	if err != nil {
		s.opt.Logf("dashboard: %v", err)
	}
	i := slices.IndexFunc(all, func(a Account) bool { return a.Name == name })
	acct, hash := Account{}, dummyHash()
	if i >= 0 && all[i].Hash != "" {
		acct, hash = all[i], all[i].Hash
	}
	s.checking <- struct{}{}
	ok := checkPassword(hash, password) && acct.Name != ""
	<-s.checking
	if !ok {
		s.opt.Logf("dashboard: wrong password from an attempt for %q", name)
		time.Sleep(time.Second)
		return Account{}, false
	}
	return acct, true
}

// ownerWithBrokenAccounts is the owner while accounts.json cannot be read: its second factor is kept there, so the
// owner's password alone lets it in until the file is fixed (other accounts stay out), rather than locking it out.
func (s *Server) ownerWithBrokenAccounts(a Account) bool {
	if a.Name != OwnerName {
		return false
	}
	if _, err := LoadAccounts(s.opt.PasswordFile); err != nil {
		s.opt.Logf("dashboard: the owner logs in without two-factor because %v", err)
		return true
	}
	return false
}

// dummyHash is checked for a name that has no account, so that a wrong name takes as long as a wrong password. Made on
// first use: it is a deliberately slow hash, and every hamstack command would otherwise pay for it at start.
var dummyHash = sync.OnceValue(func() string { h, _ := HashPassword("no account has this password"); return h })

type loginView struct {
	Next, Error, Name string
	NoPassword        bool
	NeedCode          bool // the account has two-factor sign-in: ask for its code
	Status            bool // the status screen is on: link to it
}

// secondFactor checks an account's two-factor code, or one of its recovery codes; the caller holds the reserve that
// counts it. Under s.mu, so two logins at once cannot both use the same code.
func (s *Server) secondFactor(a Account, code string) bool {
	s.mu.Lock()
	step := checkTOTP(a.TOTP, code, time.Now(), max(s.totpLast[a.Name], a.TOTPStep))
	ok := step > 0
	if ok {
		s.totpLast[a.Name] = step
		ok = useTOTPStep(s.opt.PasswordFile, a.Name, step) // kept in the file, so a restart cannot make it work again
	} else if len(strings.ReplaceAll(code, " ", "")) != 6 {
		ok = useRecoveryCode(s.opt.PasswordFile, a.Name, code)
	}
	s.mu.Unlock()
	if !ok {
		s.opt.Logf("dashboard: wrong two-factor code for %s", a.Name)
		time.Sleep(time.Second)
	}
	return ok
}

// safeNext is where to go after logging in: a path on this site, or "/". Browsers drop tabs and line breaks from a
// URL before reading it, so "/<tab>/evil.example" would become "//evil.example", another site: control characters
// and spaces are refused outright.
func safeNext(n string) string {
	if !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.Contains(n, "\\") {
		return "/"
	}
	for _, c := range []byte(n) {
		if c <= ' ' || c == 0x7f {
			return "/"
		}
	}
	if u, err := url.Parse(n); err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return n
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.loggedIn(r) {
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	render(w, "login.html", loginView{Next: safeNext(r.URL.Query().Get("next")), NoPassword: readPasswordHash(s.opt.PasswordFile) == "", Status: s.statusOn()})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// A login form is a few hundred bytes. Read no more, and no multipart form (which may spill to disk).
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "the login form is too large or malformed", http.StatusRequestEntityTooLarge)
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	name := strings.TrimSpace(strings.ToLower(r.PostForm.Get("name")))
	if name == "" {
		name = OwnerName // a station with one person logs in with the password alone, as it always did
	}
	view := loginView{Next: next, Name: r.PostForm.Get("name"), Status: s.statusOn()}
	ip := clientIP(r)
	ok := false
	var acct Account
	// One reserve covers the password and the code: only both right clears the address's wrong tries, so knowing the
	// password does not let anyone guess codes without end. A right password still waiting for its code neither
	// clears nor counts.
	switch {
	case readPasswordHash(s.opt.PasswordFile) == "":
		view.NoPassword = true
	case !s.reserve(ip):
		view.Error = "Too many wrong tries. Try again in a few minutes."
	default:
		var pwOK bool
		acct, pwOK = s.checkAccount(name, r.PostForm.Get("password"))
		code := strings.TrimSpace(r.PostForm.Get("code"))
		switch {
		case !pwOK:
			view.Error = "Wrong name or password."
			s.audit(name, ip, "login.failed", "")
		case acct.TOTP != "" && code == "":
			view.NeedCode, view.Error = true, "Enter the code from your authenticator app, or one of your recovery codes."
			s.unreserve(ip)
			goto done
		case acct.TOTP != "" && !s.secondFactor(acct, code):
			view.NeedCode, view.Error = true, "That code is not right, or was already used. Type the password and a new code."
			s.audit(name, ip, "login.failed", "wrong or used two-factor code")
		case acct.TOTP == "" && s.opt.RequireTwoFactor != nil && s.opt.RequireTwoFactor() && !s.ownerWithBrokenAccounts(acct):
			view.Error = "This station requires two-factor sign-in, and the " + acct.Name + " account has not set it up. On the radio computer, run: hamstack dashboard user 2fa " + acct.Name
			s.unreserve(ip)
			goto done
		default:
			ok = true
		}
		s.release(ip, ok, name)
	}
done:
	if ok {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		tok := hex.EncodeToString(b)
		s.mu.Lock()
		s.sessions[hashToken(tok)] = time.Now().Add(sessionTTL)
		s.who[hashToken(tok)] = loginOf{Name: acct.Name, Print: acct.print()}
		s.saveSessionsLocked()
		s.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
		s.opt.Logf("dashboard: %s logged in from %s", acct.Name, ip)
		s.audit(acct.Name, ip, "login", "")
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
	render(w, "login.html", view)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if c, err := r.Cookie(cookieName); err == nil {
		s.audit(s.accountOf(r).Name, clientIP(r), "logout", "")
		s.mu.Lock()
		delete(s.sessions, hashToken(c.Value))
		delete(s.who, hashToken(c.Value))
		s.saveSessionsLocked()
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ---- dashboard and API ----

// The dashboard's pages, in the order the navigation shows them. Tabs are the Control center tabs a page carries.
type dashPage struct{ Path, Label, Template, Tabs string }

var pagesList = []dashPage{
	{"/", "Overview", "overview.html", ""},
	{"/radios", "Radios", "radios.html", ""},
	{"/apps", "Apps", "apps.html", ""},
	{"/services", "Services", "services.html", ""},
	{"/updates", "Updates", "updates.html", "Updates,Programs,System,Maintenance"},
	{"/settings", "Settings", "settings.html", "Rigs,Sites,Stations,Apps,Devices,Settings,Network,Remote access,Accounts,GPS,Doctor,Support"},
}

type navItem struct {
	Href, Label string
	Current     bool
}

type pageData struct {
	Title string
	Nav   []navItem
	NoVNC bool
	Tabs  string
	Name  string // the app, on an app's page
}

func (s *Server) page(p dashPage) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d := pageData{Title: p.Label, NoVNC: s.noVNCDir() != "", Tabs: p.Tabs}
		for _, q := range pagesList {
			d.Nav = append(d.Nav, navItem{Href: q.Path, Label: q.Label, Current: q.Path == p.Path})
		}
		render(w, p.Template, d)
	}
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	st := s.be.State()
	if mp, ok := s.be.(ModemPages); ok {
		running := map[string]bool{}
		for _, v := range st.Services {
			running[v.Name] = v.State == "running"
		}
		for _, p := range mp.ModemPages() {
			if running[p.Name] { // a page whose program is not running would only say it is not answering
				st.Pages = append(st.Pages, PageLink{Title: p.Title, Port: p.Port})
			}
		}
	}
	_ = json.NewEncoder(w).Encode(st)
}

func reply(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"ok": "1"})
}

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	verb := r.PathValue("verb")
	if verb != "start" && verb != "stop" && verb != "restart" && verb != "enable" && verb != "disable" {
		reply(w, fmt.Errorf("unknown action %q", verb))
		return
	}
	// Start at login is a setting, and stopping the dashboard shuts everyone out: an admin's.
	if (verb == "enable" || verb == "disable" || r.PathValue("name") == "web") && !requestAccount(r).Level.AtLeast(Admin) {
		replyErr(w, http.StatusForbidden, fmt.Errorf("the %s account cannot do this: it needs an admin or owner account", requestAccount(r).Name))
		return
	}
	reply(w, s.be.Control(r.PathValue("name"), verb))
}

func (s *Server) closeApp(w http.ResponseWriter, r *http.Request) {
	reply(w, s.be.CloseApp(r.PathValue("name")))
}

func (s *Server) closeDesktop(w http.ResponseWriter, r *http.Request) { reply(w, s.be.CloseDesktop()) }

// vnc starts a program (or shares the desktop) if needed, then sends the browser to noVNC pointed at its relay.
// It is a GET so the dashboard can open it in a new tab with a plain link; the SameSite=Strict session cookie
// means another site cannot make a logged-in browser open one.
func (s *Server) vnc(w http.ResponseWriter, r *http.Request) {
	if s.noVNCDir() == "" {
		http.Error(w, "noVNC is not installed (hamstack dashboard on installs it)", http.StatusNotFound)
		return
	}
	name := r.PathValue("name")
	if _, ok := s.be.Target(name); !ok {
		var err error
		if name == "desktop" {
			err = s.be.OpenDesktop()
		} else {
			err = s.be.OpenApp(name)
		}
		if err != nil {
			http.Error(w, "could not open "+name+": "+err.Error(), http.StatusBadGateway)
			return
		}
	}
	// A program's own display follows the browser window's size; the real desktop cannot, so it is scaled.
	resize := "remote"
	if name == "desktop" {
		resize = "scale"
	}
	q := url.Values{"path": {"ws/" + name}, "autoconnect": {"1"}, "reconnect": {"1"}, "resize": {resize}, "show_dot": {"1"}}
	// noVNC 1.6 and later resolve a path given alone against vnc.html, which makes it /novnc/ws/NAME (not
	// found); given the host and port too, every version builds wss://HOST:PORT/ws/NAME.
	host, port := relayHostPort(r)
	q.Set("host", host)
	q.Set("port", port)
	http.Redirect(w, r, "/novnc/vnc.html?"+q.Encode(), http.StatusSeeOther)
}

// relayHostPort is the host and port the browser used to reach the dashboard, for noVNC to open its
// WebSocket on. The dashboard is HTTPS only, so a Host header with no port means 443.
func relayHostPort(r *http.Request) (string, string) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = strings.Trim(r.Host, "[]"), "443"
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]" // IPv6: noVNC puts this straight into a URL
	}
	return host, port
}

// ws relays a browser WebSocket to the program's VNC server on localhost.
// activity is a reader that notes when anything was read through it.
type activity struct {
	r    io.Reader
	seen *atomic.Bool
}

func (a activity) Read(b []byte) (int, error) {
	n, err := a.r.Read(b)
	if n > 0 {
		a.seen.Store(true)
	}
	return n, err
}

// relayCheckEvery is how often an open remote screen checks that its login still holds. A variable for tests.
var relayCheckEvery = 5 * time.Second

func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ck, err := r.Cookie(cookieName)
	if err != nil {
		http.Error(w, "not logged in", http.StatusUnauthorized)
		return
	}
	key := hashToken(ck.Value)
	port, ok := s.be.Target(name)
	if !ok {
		http.Error(w, name+" is not running", http.StatusNotFound)
		return
	}
	srv := websocket.Server{
		Handshake: func(cfg *websocket.Config, req *http.Request) error {
			if !sameOrigin(req) {
				return fmt.Errorf("cross-origin WebSocket refused")
			}
			var proto []string
			for _, p := range cfg.Protocol {
				if p == "binary" {
					proto = []string{"binary"}
				}
			}
			cfg.Protocol = proto
			return nil
		},
		Handler: func(ws *websocket.Conn) {
			defer ws.Close()
			ws.PayloadType = websocket.BinaryFrame
			c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 5*time.Second)
			if err != nil {
				s.opt.Logf("dashboard: %s: %v", name, err)
				return
			}
			defer c.Close()
			done := make(chan struct{}, 2)
			var typed atomic.Bool // the person sent something (a key, the mouse) since the last check
			go func() { _, _ = io.Copy(c, activity{ws, &typed}); done <- struct{}{} }()
			go func() { _, _ = io.Copy(ws, c); done <- struct{}{} }()
			// The screen belongs to a login: when that ends (logging out, expiry, a password change), so does the
			// screen. The console app is a shell, so an open one must not outlive the login that opened it. A
			// screen in use keeps its login alive (the noVNC tab makes no other request); one left alone does not.
			tick := time.NewTicker(relayCheckEvery)
			defer tick.Stop()
			for {
				select {
				case <-done:
					return
				case <-tick.C:
					if !s.sessionAlive(key, typed.Swap(false)) || !stillAllowed(r) {
						s.opt.Logf("dashboard: %s: closed, its login ended", name)
						return
					}
				}
			}
		},
	}
	srv.ServeHTTP(w, r)
}

func (s *Server) noVNCDir() string {
	if s.opt.NoVNCPath != nil {
		return s.opt.NoVNCPath()
	}
	return s.opt.NoVNCDir
}
