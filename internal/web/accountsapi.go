package web

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"rsc.io/qr"
)

// The Accounts tab: everyone manages their own password and two-factor sign-in; admins and owners manage other
// accounts. Every change asks for the person's own password again (a borrowed browser or a stolen cookie is not
// enough), checked within the login limits.

type accountView struct {
	Name         string `json:"name"`
	Level        Level  `json:"level"`
	TwoFactor    bool   `json:"twoFactor"`
	RecoveryLeft int    `json:"recoveryLeft,omitempty"`
}

type accountsState struct {
	Me       accountView   `json:"me"`
	Accounts []accountView `json:"accounts,omitempty"` // admins and owners only, as are the three below
	Groups   []Group       `json:"groups,omitempty"`
	Grants   []Grant       `json:"grants,omitempty"`
	Profiles []string      `json:"profiles,omitempty"` // what can be granted: the station's rigs and stations
	Required bool          `json:"required"`           // two-factor sign-in is required on this station
}

// ProfileList is implemented by a backend that can list the station's rigs and stations ("rig:ID", "station:ID").
type ProfileList interface {
	ProfileList() []string
}

type accountRequest struct {
	Action   string   `json:"action"`
	Name     string   `json:"name"`
	Level    Level    `json:"level"`
	Password string   `json:"password"`
	Code     string   `json:"code"`
	To       string   `json:"to"`      // grant, revoke: an account or "@group"
	Access   Access   `json:"access"`  // grant: operate (the default) or compose
	Profile  string   `json:"profile"` // grant, revoke: "rig:ID", "station:ID" or "*"
	Members  []string `json:"members"` // group: its accounts (none removes it)
	Current  string   `json:"current"` // the person's own password, for every change
}

func viewOf(a Account) accountView {
	return accountView{Name: a.Name, Level: a.Level, TwoFactor: a.TOTP != "", RecoveryLeft: len(a.Recovery)}
}

// mayManage says whether actor may change target: an admin manages members and admins, an owner everyone. Nobody
// manages their own account from here except through the self actions (password, two-factor).
func mayManage(actor, target Account) bool {
	return actor.Level.AtLeast(Admin) && (target.Level != Owner || actor.Level == Owner)
}

func (s *Server) accountsGet(w http.ResponseWriter, r *http.Request) {
	me := requestAccount(r)
	st := accountsState{Me: viewOf(me), Required: s.opt.RequireTwoFactor != nil && s.opt.RequireTwoFactor()}
	if me.Level.AtLeast(Admin) {
		all, _ := LoadAccounts(s.opt.PasswordFile)
		for _, a := range all {
			st.Accounts = append(st.Accounts, viewOf(a))
		}
		st.Groups, st.Grants, _ = LoadAccess(s.opt.PasswordFile)
		if pl, ok := s.be.(ProfileList); ok {
			st.Profiles = pl.ProfileList()
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(st)
}

func (s *Server) accountsPost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	var req accountRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		replyErr(w, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return
	}
	me := requestAccount(r)
	if req.Current == "" {
		w.WriteHeader(http.StatusPreconditionRequired)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "dashboard-password-needed", "error": "Type your password again to confirm."})
		return
	}
	if _, ok, locked := s.tryAccount(clientIP(r), me.Name, req.Current); !ok {
		msg := "That is not your password."
		if locked {
			msg = "Too many wrong passwords. Try again in a few minutes."
		}
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "dashboard-password-rejected", "error": msg})
		return
	}
	result, target, err := s.accountAction(me, req)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, errNotAllowed) {
			code = http.StatusForbidden
		}
		replyErr(w, code, err)
		return
	}
	s.opt.Logf("dashboard: %s: accounts %s %s", me.Name, req.Action, req.Name)
	s.audit(me.Name, clientIP(r), "accounts."+req.Action, target)
	_ = json.NewEncoder(w).Encode(map[string]any{"result": result})
}

var errNotAllowed = errors.New("not allowed")

func notAllowed(why string) error { return fmt.Errorf("%w: %s", errNotAllowed, why) }

// accountAction does one change and says which account (or group, or grant) it changed, for the audit log.
func (s *Server) accountAction(me Account, req accountRequest) (any, string, error) {
	res, err := s.accountChange(me, req)
	name := strings.ToLower(strings.TrimSpace(req.Name))
	target := name
	switch req.Action {
	case "2fa-begin", "2fa-confirm":
		target = me.Name // these only ever change one's own account
	case "password", "2fa-off":
		if name == "" {
			target = me.Name
		}
	case "grant", "revoke":
		target = strings.ToLower(strings.TrimSpace(req.To)) + " " + req.Profile
	}
	return res, target, err
}

func (s *Server) accountChange(me Account, req accountRequest) (any, error) {
	pwf := s.opt.PasswordFile
	name := strings.ToLower(strings.TrimSpace(req.Name))
	target := func() (Account, error) {
		all, err := LoadAccounts(pwf)
		if err != nil {
			return Account{}, err
		}
		i := slices.IndexFunc(all, func(a Account) bool { return a.Name == name })
		if i < 0 {
			return Account{}, fmt.Errorf("there is no account named %s", name)
		}
		return all[i], nil
	}
	switch req.Action {
	case "password":
		if name == "" || name == me.Name {
			return "Your password is changed. Log in again with the new one.", SetAccountPassword(pwf, me.Name, req.Password)
		}
		t, err := target()
		if err != nil {
			return nil, err
		}
		if !mayManage(me, t) || t.Name == OwnerName {
			return nil, notAllowed("you cannot change " + name + "'s password")
		}
		return name + "'s password is changed; its logins end.", SetAccountPassword(pwf, name, req.Password)
	case "add":
		if !me.Level.AtLeast(Admin) || req.Level == Owner && me.Level != Owner {
			return nil, notAllowed("adding this account needs a higher level than yours")
		}
		return "Account " + name + " added.", AddAccount(pwf, name, req.Level, req.Password)
	case "level", "remove":
		t, err := target()
		if err != nil {
			return nil, err
		}
		if t.Name == me.Name {
			return nil, notAllowed("you cannot change your own level or remove yourself here")
		}
		if !mayManage(me, t) || req.Action == "level" && req.Level == Owner && me.Level != Owner {
			return nil, notAllowed("that needs an owner account")
		}
		if req.Action == "remove" {
			return "Account " + name + " removed; its logins end.", RemoveAccount(pwf, name)
		}
		return name + " is now " + string(req.Level) + ".", SetAccountLevel(pwf, name, req.Level)
	case "grant", "revoke", "group":
		if !me.Level.AtLeast(Admin) {
			return nil, notAllowed("grants and groups are set by admins and owners")
		}
		switch req.Action {
		case "grant":
			to := strings.ToLower(strings.TrimSpace(req.To))
			level := req.Access
			if level == "" {
				level = Operate
			}
			return to + " may now " + string(level) + " " + req.Profile + ".", SetGrant(pwf, to, req.Profile, level)
		case "revoke":
			to := strings.ToLower(strings.TrimSpace(req.To))
			return to + "'s grant on " + req.Profile + " is taken away (open screens close within seconds).", RemoveGrant(pwf, to, req.Profile)
		}
		members := make([]string, 0, len(req.Members))
		for _, m := range req.Members {
			if m = strings.ToLower(strings.TrimSpace(m)); m != "" {
				members = append(members, m)
			}
		}
		if len(members) == 0 {
			return "Group " + name + " removed, with its grants.", SetGroup(pwf, name, nil)
		}
		return "Group " + name + ": " + strings.Join(members, ", ") + ".", SetGroup(pwf, name, members)
	case "2fa-begin":
		s.enrollMu.Lock() // one setup step at a time: a new key cannot replace one being confirmed
		defer s.enrollMu.Unlock()
		secret, err := NewTOTPSecret()
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.enrolling[me.Name] = enrolling{secret: secret, until: time.Now().Add(10 * time.Minute)}
		s.mu.Unlock()
		host, _ := os.Hostname()
		uri := TOTPURI(secret, me.Name, "hamstack "+host)
		out := map[string]string{"secret": secret, "uri": uri}
		if c, err := qr.Encode(uri, qr.M); err == nil { // drawn here: the page loads no outside code
			c.Scale = 6
			out["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(c.PNG())
		}
		return out, nil
	case "2fa-confirm":
		s.enrollMu.Lock() // two confirmations at once would hand out two sets of recovery codes, one of them dead
		defer s.enrollMu.Unlock()
		s.mu.Lock()
		e, ok := s.enrolling[me.Name]
		s.mu.Unlock()
		if !ok || time.Now().After(e.until) {
			return nil, errors.New("start the two-factor setup again: the key shown is no longer waiting")
		}
		if checkTOTP(e.secret, req.Code, time.Now(), 0) == 0 {
			return nil, errors.New("that is not the code for this key (check the key, and that the phone's clock is right)")
		}
		codes, hashes, err := NewRecoveryCodes(8)
		if err != nil {
			return nil, err
		}
		if err := SetAccountTwoFactor(pwf, me.Name, e.secret, hashes); err != nil {
			return nil, err
		}
		s.mu.Lock()
		delete(s.enrolling, me.Name)
		s.mu.Unlock()
		return map[string]any{"recovery": codes}, nil
	case "2fa-off":
		if name == "" || name == me.Name {
			if s.opt.RequireTwoFactor != nil && s.opt.RequireTwoFactor() {
				return nil, notAllowed("two-factor sign-in is required on this station: you would be locked out")
			}
			return "Two-factor sign-in is off for your account.", SetAccountTwoFactor(pwf, me.Name, "", nil)
		}
		t, err := target()
		if err != nil {
			return nil, err
		}
		if me.Level != Owner || t.Name == OwnerName {
			return nil, notAllowed("resetting another account's two-factor sign-in needs an owner account (and the main owner's own is reset from the radio computer)")
		}
		msg := name + "'s two-factor sign-in is reset: it can log in with its password and set it up again."
		if s.opt.RequireTwoFactor != nil && s.opt.RequireTwoFactor() {
			msg = name + "'s two-factor sign-in is reset. This station requires it, so " + name + " cannot log in until it is set up again on the station computer: hamstack dashboard user 2fa " + name
		}
		return msg, SetAccountTwoFactor(pwf, name, "", nil)
	}
	return nil, fmt.Errorf("unknown accounts action %q", req.Action)
}

type enrolling struct {
	secret string
	until  time.Time
}
