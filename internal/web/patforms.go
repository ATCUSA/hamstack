package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// Pat serves its form windows with "Content-Security-Policy: sandbox", so that a form's scripts (some arrive over the
// air) cannot use Pat's API. A browser treats such a window as another site: neither the dashboard's login cookie
// (SameSite=Strict) nor Pat's forminstance cookie comes with the form's files or, after two minutes in Chrome, with
// its submit. When a logged-in browser opens a form, the relay therefore makes a pass that lasts as long as that
// login and does two things only: its value in the form's address lets the form be submitted, and as a cookie it
// lets the form's stylesheets and scripts be read.

const (
	formCookie    = "hamstack_form"
	formParam     = "hsform"
	maxFormPasses = 64 // each compose window needs one; the oldest goes first
)

type formPass struct {
	login    string // hash of the login cookie; the pass ends with that login
	page     string
	instance string // Pat's forminstance: which compose window the submit belongs to
	used     uint64
}

type formPassKey struct{} // on a request whose answer needs the pass written into its form's address

// opensForm is a logged-in request whose answer is a sandboxed window that may hold a form.
func opensForm(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if r.URL.Path == "/api/forms" {
		return r.URL.Query().Get("template") != ""
	}
	html, _ := strconv.ParseBool(r.URL.Query().Get("rendertohtml"))
	return html && strings.HasPrefix(r.URL.Path, "/api/mailbox/")
}

// giveFormPass makes (or renews) the pass for a form being opened. It answers the request itself, with a redirect
// that puts the pass in the address, when the form's own address is built from it; done says so.
func (s *Server) giveFormPass(w http.ResponseWriter, r *http.Request, p ModemPage) (out *http.Request, done bool) {
	login, err := r.Cookie(cookieName)
	if err != nil {
		return r, false
	}
	pass := formPass{login: hashToken(login.Value), page: p.Name}
	if c, err := r.Cookie("forminstance"); err == nil {
		pass.instance = c.Value
	}
	q := r.URL.Query()
	tok := s.keepFormPass(q.Get(formParam), pass)
	http.SetCookie(w, &http.Cookie{Name: formCookie, Value: tok, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode})
	if r.URL.Path != "/api/forms" { // a message's reply form: Pat writes its address, so it is edited in the answer
		return r.WithContext(context.WithValue(r.Context(), formPassKey{}, tok)), false
	}
	if q.Get(formParam) == tok {
		return r, false
	}
	q.Set(formParam, tok)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, r.URL.Path+"?"+q.Encode(), http.StatusSeeOther)
	return r, true
}

// keepFormPass stores pass and returns its value: asked (the one in the address) if it is this login's, else the one
// this compose window already has, else a new one.
func (s *Server) keepFormPass(asked string, pass formPass) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.formPasses == nil {
		s.formPasses = map[string]formPass{}
	}
	tok := ""
	if old, ok := s.formPasses[asked]; ok && old.login == pass.login && old.page == pass.page {
		tok = asked
	}
	for k, old := range s.formPasses {
		if _, live := s.sessions[old.login]; !live {
			delete(s.formPasses, k)
		} else if tok == "" && old.login == pass.login && old.page == pass.page && old.instance == pass.instance {
			tok = k
		}
	}
	if tok == "" {
		tok = rand.Text()
		if len(s.formPasses) >= maxFormPasses {
			oldest := ""
			for k, old := range s.formPasses {
				if oldest == "" || old.used < s.formPasses[oldest].used {
					oldest = k
				}
			}
			delete(s.formPasses, oldest)
		}
	}
	s.formUses++
	pass.used = s.formUses
	s.formPasses[tok] = pass
	return tok
}

// formRequest is a request from a sandboxed form window that its pass allows, made ready for Pat.
func (s *Server) formRequest(r *http.Request, p ModemPage) (*http.Request, bool) {
	var tok string
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/form":
		tok = r.URL.Query().Get(formParam)
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && !isUpgrade(r) && path.Clean(r.URL.Path) == r.URL.Path &&
		(strings.HasPrefix(r.URL.Path, "/dist/") || strings.HasPrefix(r.URL.Path, "/api/forms/")):
		if c, err := r.Cookie(formCookie); err == nil {
			tok = c.Value
		}
	}
	if tok == "" {
		return nil, false
	}
	s.mu.Lock()
	pass, ok := s.formPasses[tok]
	s.mu.Unlock()
	if !ok || pass.page != p.Name || !s.sessionAlive(pass.login, false) || s.pageAllowed(s.accountByLogin(pass.login), r, needMail, rule{}, p.Profiles) != nil {
		return nil, false
	}
	as := r.Clone(r.Context())
	as.Header.Del("Cookie")
	if r.Method == http.MethodPost && pass.instance != "" {
		as.AddCookie(&http.Cookie{Name: "forminstance", Value: pass.instance})
	}
	return as, true
}

// addFormPass writes the pass into the address of a reply form in a message Pat has rendered.
func addFormPass(res *http.Response) error {
	tok, ok := res.Request.Context().Value(formPassKey{}).(string)
	if !ok || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	res.Body.Close()
	if err != nil {
		return err
	}
	b = bytes.ReplaceAll(b, []byte("/api/form?"), []byte("/api/form?"+formParam+"="+tok+"&"))
	res.Body = io.NopCloser(bytes.NewReader(b))
	res.ContentLength = int64(len(b))
	res.Header.Set("Content-Length", strconv.Itoa(len(b)))
	return nil
}
