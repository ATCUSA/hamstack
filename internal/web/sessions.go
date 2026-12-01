package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Logins survive a restart of the dashboard (an update, a reboot of the service), so the person is not asked to sign in
// again each time. They are kept in a file only the owner can read. What is stored is a hash of each login cookie, not
// the cookie itself, so reading the file does not let anyone sign in. All logins end when the password is changed.

// saveEvery limits how often the sliding expiry is written: it moves on every request.
const saveEvery = time.Minute

type sessionFile struct {
	Password string             `json:"password"`      // fingerprint of the owner's password file, for logins with no account below
	Sessions map[string]int64   `json:"sessions"`      // hash of cookie -> expiry (unix seconds)
	Who      map[string]loginOf `json:"who,omitempty"` // hash of cookie -> its account
}

// loginOf is whose a login is, and the fingerprint of the password it was made with.
type loginOf struct {
	Name  string `json:"name"`
	Print string `json:"print"`
}

// hashToken is what is kept for a login cookie, in memory and on disk.
func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// passwordPrint identifies the current password, so changing it ends every login. Empty if there is none yet.
func (s *Server) passwordPrint() string {
	if s.opt.PasswordFile == "" {
		return ""
	}
	b, err := os.ReadFile(s.opt.PasswordFile)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// loadSessions restores the saved logins that are still valid and were made under the current password.
func (s *Server) loadSessions() {
	if s.opt.SessionFile == "" {
		return
	}
	b, err := os.ReadFile(s.opt.SessionFile)
	if err != nil {
		return
	}
	var f sessionFile
	if json.Unmarshal(b, &f) != nil {
		return
	}
	ownerSame := f.Password != "" && f.Password == s.passwordPrint()
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, exp := range f.Sessions {
		w, named := f.Who[k]
		if t := time.Unix(exp, 0); t.After(now) && (named || ownerSame) {
			s.sessions[k] = t
			if named {
				s.who[k] = w
			}
		}
	}
	s.pwPrint = s.passwordPrint()
	s.dropStaleLoginsLocked() // a login whose account was removed, or whose password changed, while stopped
}

// saveSessionsLocked writes the logins; s.mu must be held. A failure is logged and otherwise ignored: the dashboard
// still works, the logins just will not outlive a restart.
func (s *Server) saveSessionsLocked() {
	if s.opt.SessionFile == "" {
		return
	}
	now := time.Now()
	f := sessionFile{Password: s.passwordPrint(), Sessions: map[string]int64{}, Who: map[string]loginOf{}}
	for k, exp := range s.sessions {
		if exp.After(now) {
			f.Sessions[k] = exp.Unix()
			if w, ok := s.who[k]; ok {
				f.Who[k] = w
			}
		}
	}
	b, _ := json.Marshal(f)
	tmp := s.opt.SessionFile + ".tmp"
	if err := os.MkdirAll(filepath.Dir(s.opt.SessionFile), 0o755); err == nil {
		err = os.WriteFile(tmp, b, 0o600)
		if err == nil {
			err = os.Rename(tmp, s.opt.SessionFile)
		}
		if err != nil {
			s.opt.Logf("dashboard: could not save logins: %v", err)
		}
	}
	s.lastSave = now
}

// dropStaleLoginsLocked ends the logins whose account is gone or whose password has changed since; s.mu must be
// held. A login with no account recorded is the owner's from before accounts: it ends when the owner's password
// changes, as every login did then.
func (s *Server) dropStaleLoginsLocked() {
	all, err := LoadAccounts(s.opt.PasswordFile)
	if err != nil {
		s.opt.Logf("dashboard: %v", err) // the owner alone is left: other accounts' logins end until it is fixed
	}
	prints := map[string]string{}
	for _, a := range all {
		prints[a.Name] = a.print()
	}
	owner := s.passwordPrint()
	changed := false
	for k := range s.sessions {
		w, named := s.who[k]
		stale := named && (prints[w.Name] == "" || prints[w.Name] != w.Print) || !named && owner != s.pwPrint
		if stale {
			delete(s.sessions, k)
			delete(s.who, k)
			changed = true
		}
	}
	s.pwPrint = owner
	if changed {
		s.saveSessionsLocked()
	}
}

type accountKey struct{}

// accountOf is the account of a logged-in request's login.
func (s *Server) accountOf(r *http.Request) Account {
	name := OwnerName
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		if w, ok := s.who[hashToken(c.Value)]; ok {
			name = w.Name
		}
		s.mu.Unlock()
	}
	all, _ := LoadAccounts(s.opt.PasswordFile)
	for _, a := range all {
		if a.Name == name {
			return a
		}
	}
	return Account{Name: name} // gone since: no level, so nothing that needs one is allowed
}

// requestAccount is the account auth put on the request.
func requestAccount(r *http.Request) Account {
	a, _ := r.Context().Value(accountKey{}).(Account)
	return a
}

// needs lets a request through only for an account of at least level min; auth must run first.
func needs(min Level, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a := requestAccount(r); !a.Level.AtLeast(min) {
			replyErr(w, http.StatusForbidden, fmt.Errorf("the %s account cannot do this: it needs an account with the %s level or higher (ask the station's owner)", a.Name, min))
			return
		}
		next(w, r)
	}
}

// ownerScreens keeps the browser console (a shell as this computer's user, who owns the password and account files)
// and the whole desktop to owner accounts: with either, any account could make itself the owner.
func ownerScreens(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if n := r.PathValue("name"); n == "console" || n == "desktop" {
			needs(Owner, next)(w, r)
			return
		}
		next(w, r)
	}
}
