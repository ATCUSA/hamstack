package web

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Radio locks (docs/multi-user.md, phase 3): a rig has at most one holder, the account that took it to operate it.
// The first action that operates a rig takes its lock when it is free; anyone else is told who has it and may ask for
// it. The holder accepts or declines; an unanswered request hands the rig over after the request time, and the
// holder's logins end (the owner's decision). A handover waits while the rig transmits, and never unkeys it: rigctld
// is shared, and hamstack unkeys only what it keyed. Admins can release any lock. The terminal interface and the
// command line on the radio computer itself are not held by these locks.

type radioLock struct {
	Holder  string        `json:"holder"`
	Since   time.Time     `json:"since"`
	Request *lockRequest  `json:"request,omitempty"`
	Notes   []lockDecline `json:"notes,omitempty"` // declined requests, for the asker to read
}

type lockRequest struct {
	By         string    `json:"by"`
	At         time.Time `json:"at"`
	Deadline   time.Time `json:"deadline"`
	Accepted   bool      `json:"accepted,omitempty"` // accepted, waiting for the rig to stop transmitting
	AcceptedAt time.Time `json:"acceptedAt,omitempty"`
}

type lockDecline struct {
	To   string    `json:"to"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// handoverWait is how long a handover waits for a transmitting rig before it goes ahead anyway (without unkeying).
var handoverWait = 2 * time.Minute

// defaultRequestTime is how long a holder has to answer a request when no setting says otherwise.
const defaultRequestTime = 5 * time.Minute

// LockedError is an action refused because another account holds the rig.
type LockedError struct{ Rig, Holder string }

func (e *LockedError) Error() string {
	return fmt.Sprintf("%s is being operated by %s: ask for it (Radios, Request access), or wait until it is released", e.Rig, e.Holder)
}

// rigsOf are the rigs among profiles ("rig:hf" -> "hf"); other profiles have no lock.
func rigsOf(profiles []string) []string {
	var out []string
	for _, p := range profiles {
		if id, ok := strings.CutPrefix(p, "rig:"); ok {
			out = append(out, id)
		}
	}
	return out
}

// takeLocks takes the locks of the rigs among profiles for an account, or says which one someone else holds.
func (s *Server) takeLocks(a Account, profiles []string) error {
	rigs := rigsOf(profiles)
	if len(rigs) == 0 {
		return nil
	}
	s.lockMu.Lock()
	defer s.lockMu.Unlock()
	s.sweepLocksLocked()
	for _, id := range rigs {
		if l := s.locks[id]; l != nil && l.Holder != a.Name {
			return &LockedError{Rig: id, Holder: l.Holder}
		}
	}
	changed := false
	for _, id := range rigs {
		if s.locks[id] == nil {
			s.locks[id] = &radioLock{Holder: a.Name, Since: time.Now()}
			s.audit(a.Name, "", "lock.take", id)
			changed = true
		}
	}
	if changed {
		s.saveLocksLocked()
	}
	return nil
}

// sweepLocksLocked does what time has decided; s.lockMu must be held. A lock whose holder has no login left is
// released; a request past its time, or accepted, hands the rig over once it stops transmitting (or after
// handoverWait, still without unkeying it), and an unanswered one also ends the old holder's logins.
func (s *Server) sweepLocksLocked() {
	now := time.Now()
	changed := false
	for id, l := range s.locks {
		if rq := l.Request; rq != nil && (!s.hasLogin(rq.By) || !s.mayOperateName(rq.By, id)) {
			l.Request = nil // the asker logged out, or may no longer operate it
			changed = true
		}
		if !s.mayOperateName(l.Holder, id) { // the holder lost its grant (or its account)
			delete(s.locks, id)
			s.audit(l.Holder, "", "lock.release", id+" (no longer allowed to operate it)")
			changed = true
			continue
		}
		rq := l.Request
		if !s.hasLogin(l.Holder) { // nobody left to answer or to operate it
			if rq == nil {
				delete(s.locks, id)
				s.audit(l.Holder, "", "lock.release", id+" (no login left)")
				changed = true
				continue
			}
			if !rq.Accepted { // as good as accepted; it still waits while the rig transmits
				rq.Accepted, rq.AcceptedAt = true, now
				changed = true
			}
		}
		if rq == nil || !rq.Accepted && now.Before(rq.Deadline) {
			continue
		}
		since := rq.Deadline // when the handover became due
		if rq.Accepted {
			since = rq.AcceptedAt
		}
		if s.transmitting(id) && now.Before(since.Add(handoverWait)) {
			continue // not mid-transmission; after handoverWait it goes ahead, still without unkeying
		}
		if rq.Accepted {
			s.handOverLocked(id, l, "lock.handover", "accepted")
		} else {
			s.endLoginsOf(l.Holder) // unanswered: the old holder is logged out (owner's decision 2026-12-01)
			s.handOverLocked(id, l, "lock.handover", "unanswered for "+rq.Deadline.Sub(rq.At).Round(time.Second).String())
		}
		changed = true
	}
	if changed {
		s.saveLocksLocked()
	}
}

func (s *Server) handOverLocked(id string, l *radioLock, event, why string) {
	s.audit(l.Request.By, "", event, id+" from "+l.Holder+" ("+why+")")
	s.locks[id] = &radioLock{Holder: l.Request.By, Since: time.Now()} // declines were the old holder's: they go
}

// transmitting reports whether a rig's PTT is on, as far as hamstack can read it.
func (s *Server) transmitting(id string) bool {
	rc, ok := s.rigs()
	if !ok {
		return false
	}
	for _, st := range rc.RigStates() {
		if st.ID == id {
			return st.PTT
		}
	}
	return false
}

// hasLogin reports whether an account has a login that is still valid.
func (s *Server) hasLogin(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, exp := range s.sessions {
		if exp.Before(now) {
			continue
		}
		w, named := s.who[k]
		if named && w.Name == name || !named && name == OwnerName {
			return true
		}
	}
	return false
}

// endLoginsOf ends every login of an account.
func (s *Server) endLoginsOf(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.sessions {
		w, named := s.who[k]
		if named && w.Name == name || !named && name == OwnerName {
			delete(s.sessions, k)
			delete(s.who, k)
		}
	}
	s.saveSessionsLocked()
}

// requestTime is how long a holder has to answer.
func (s *Server) requestTime() time.Duration {
	if s.opt.LockRequestTime != nil {
		if d := s.opt.LockRequestTime(); d > 0 {
			return d
		}
	}
	return defaultRequestTime
}

// lockAction is one of the lock actions: release, request, answer (accept or decline), force.
func (s *Server) lockAction(a Account, id, action string, accept bool, message string) (string, error) {
	s.lockMu.Lock()
	defer s.lockMu.Unlock()
	s.sweepLocksLocked()
	l := s.locks[id]
	defer s.saveLocksLocked()
	switch action {
	case "release":
		if l == nil || l.Holder != a.Name {
			return "", fmt.Errorf("you do not hold %s", id)
		}
		if l.Request != nil { // someone was waiting: it is theirs, once the rig is not transmitting
			l.Request.Accepted, l.Request.AcceptedAt = true, time.Now()
			s.audit(a.Name, "", "lock.release", id+" (to "+l.Request.By+", who asked)")
			if !s.transmitting(id) {
				s.handOverLocked(id, l, "lock.handover", "released")
				return id + " is released, and handed to " + l.Request.By + ", who asked for it.", nil
			}
			return id + " goes to " + l.Request.By + ", who asked for it, as soon as it stops transmitting.", nil
		}
		delete(s.locks, id)
		s.audit(a.Name, "", "lock.release", id)
		return id + " is released.", nil
	case "request":
		if l == nil {
			return "", fmt.Errorf("%s is free: just operate it", id)
		}
		if l.Holder == a.Name {
			return "", fmt.Errorf("you already hold %s", id)
		}
		if l.Request != nil && l.Request.By != a.Name {
			return "", fmt.Errorf("%s has already asked for %s; try again when that is settled", l.Request.By, id)
		}
		d := s.requestTime()
		l.Request = &lockRequest{By: a.Name, At: time.Now(), Deadline: time.Now().Add(d)}
		s.audit(a.Name, "", "lock.request", id+" from "+l.Holder)
		return fmt.Sprintf("Asked %s for %s. If there is no answer in %s, it is handed to you.", l.Holder, id, d.Round(time.Second)), nil
	case "answer":
		if l == nil || l.Holder != a.Name || l.Request == nil {
			return "", fmt.Errorf("there is no request for %s to answer", id)
		}
		if accept {
			l.Request.Accepted, l.Request.AcceptedAt = true, time.Now()
			s.audit(a.Name, "", "lock.accept", id+" to "+l.Request.By)
			if !s.transmitting(id) {
				s.handOverLocked(id, l, "lock.handover", "accepted")
				return id + " is handed to " + l.Request.By + ".", nil
			}
			return id + " goes to " + l.Request.By + " as soon as it stops transmitting.", nil
		}
		text := strings.TrimSpace(message)
		if len(text) > 300 {
			text = text[:300]
		}
		l.Notes = append(l.Notes, lockDecline{To: l.Request.By, Text: text, At: time.Now()})
		s.audit(a.Name, "", "lock.decline", id+" to "+l.Request.By)
		l.Request = nil
		return "Declined.", nil
	case "force":
		if !a.Level.AtLeast(Admin) {
			return "", fmt.Errorf("releasing someone else's lock needs an admin or owner account")
		}
		if l == nil {
			return "", fmt.Errorf("%s is not held", id)
		}
		delete(s.locks, id)
		s.audit(a.Name, "", "lock.force", id+" from "+l.Holder)
		return id + " is released (it was " + l.Holder + "'s).", nil
	}
	return "", fmt.Errorf("unknown lock action %q", action)
}

// lockView is a lock as an account sees it.
type lockView struct {
	Rig      string       `json:"rig"`
	Holder   string       `json:"holder"`
	Since    time.Time    `json:"since"`
	Mine     bool         `json:"mine"`
	Request  *lockRequest `json:"request,omitempty"`
	Declined []string     `json:"declined,omitempty"` // messages for this account
}

func (s *Server) locksFor(a Account) []lockView {
	s.lockMu.Lock()
	defer s.lockMu.Unlock()
	s.sweepLocksLocked()
	var out []lockView
	for id, l := range s.locks {
		v := lockView{Rig: id, Holder: l.Holder, Since: l.Since, Mine: l.Holder == a.Name}
		if l.Request != nil { // a copy: the response is written after the lock is let go
			rq := *l.Request
			v.Request = &rq
		}
		for _, n := range l.Notes {
			if n.To == a.Name {
				v.Declined = append(v.Declined, n.Text)
			}
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(x, y lockView) int { return strings.Compare(x.Rig, y.Rig) })
	return out
}

// loadLocks and saveLocksLocked keep the locks across a restart of the dashboard.
func (s *Server) loadLocks() {
	if s.opt.LockFile == "" {
		return
	}
	b, err := os.ReadFile(s.opt.LockFile)
	if err != nil {
		return
	}
	var m map[string]*radioLock
	if json.Unmarshal(b, &m) == nil {
		for id, l := range m {
			if l != nil && l.Holder != "" {
				s.locks[id] = l
			}
		}
	}
}

func (s *Server) saveLocksLocked() {
	if s.opt.LockFile == "" {
		return
	}
	b, _ := json.Marshal(s.locks)
	tmp := s.opt.LockFile + ".tmp"
	if err := os.MkdirAll(filepath.Dir(s.opt.LockFile), 0o755); err == nil {
		if err := os.WriteFile(tmp, b, 0o600); err == nil {
			_ = os.Rename(tmp, s.opt.LockFile)
		}
	}
}

// audit adds a line to the audit log: who, from where, what. Read by admins and owners (docs/multi-user.md).
func (s *Server) audit(who, ip, event, detail string) {
	if s.opt.AuditFile == "" {
		return
	}
	line, _ := json.Marshal(map[string]string{"at": time.Now().UTC().Format(time.RFC3339), "who": who, "from": ip, "event": event, "detail": detail})
	if err := os.MkdirAll(filepath.Dir(s.opt.AuditFile), 0o755); err != nil {
		return
	}
	// One writer at a time, the command line's included: two rotating at once would lose the older lines.
	if lf, err := os.OpenFile(s.opt.AuditFile+".lock", os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		defer lf.Close()
		if syscall.Flock(int(lf.Fd()), syscall.LOCK_EX) == nil {
			defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
		}
	}
	if fi, err := os.Stat(s.opt.AuditFile); err == nil && fi.Size() > auditMax {
		_ = os.Rename(s.opt.AuditFile, s.opt.AuditFile+".1")
	}
	f, err := os.OpenFile(s.opt.AuditFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		s.opt.Logf("dashboard: audit log: %v", err)
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// mayOperateName reports whether the named account may still operate a rig (owners and admins always).
func (s *Server) mayOperateName(name, rig string) bool {
	all, _ := LoadAccounts(s.opt.PasswordFile)
	for _, a := range all {
		if a.Name == name {
			return s.mayOperateNow(a, []string{"rig:" + rig})
		}
	}
	return false
}

// auditMax is the audit log's size before it is moved aside to audit.log.1 (one older file is kept).
const auditMax = 1 << 20

// AppendAudit adds a line to an audit log from outside the dashboard (the command line's account and grant changes).
func AppendAudit(file, who, event, detail string) {
	(&Server{opt: Options{AuditFile: file, Logf: func(string, ...any) {}}}).audit(who, "", event, detail)
}

// holdsAll reports whether an account holds every rig among profiles already (it takes none).
func (s *Server) holdsAll(a Account, profiles []string) bool {
	s.lockMu.Lock()
	defer s.lockMu.Unlock()
	s.sweepLocksLocked()
	for _, id := range rigsOf(profiles) {
		if l := s.locks[id]; l == nil || l.Holder != a.Name {
			return false
		}
	}
	return true
}
