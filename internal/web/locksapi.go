package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

type locksState struct {
	Locks       []lockView `json:"locks"`
	Me          string     `json:"me"`
	Admin       bool       `json:"admin"`       // may release anyone's lock
	RequestTime int        `json:"requestTime"` // seconds a holder has to answer
	Shared      bool       `json:"shared"`      // more than one account: with one, locks are nothing to show
}

func (s *Server) locksGet(w http.ResponseWriter, r *http.Request) {
	a := requestAccount(r)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	all, _ := LoadAccounts(s.opt.PasswordFile)
	_ = json.NewEncoder(w).Encode(locksState{Locks: s.locksFor(a), Me: a.Name, Admin: a.Level.AtLeast(Admin), RequestTime: int(s.requestTime().Seconds()), Shared: len(all) > 1})
}

type lockRequestBody struct {
	Accept  bool   `json:"accept"`
	Message string `json:"message"`
	Current string `json:"current"` // the admin's own password, for force
}

func (s *Server) locksPost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	a, id, verb := requestAccount(r), r.PathValue("rig"), r.PathValue("verb")
	var body lockRequestBody
	if r.ContentLength != 0 {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			replyErr(w, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
			return
		}
	}
	switch verb {
	case "request":
		if !s.mayOperateNow(a, []string{"rig:" + id}) {
			replyErr(w, http.StatusForbidden, fmt.Errorf("the %s account may only watch %s: asking for it needs a grant to operate it", a.Name, id))
			return
		}
	case "force":
		// Taking a rig from someone is not done with a borrowed browser: the admin's own password again.
		if body.Current == "" {
			w.WriteHeader(http.StatusPreconditionRequired)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "dashboard-password-needed", "error": "Type your password again to release someone else's radio."})
			return
		}
		if _, ok, _ := s.tryAccount(clientIP(r), a.Name, body.Current); !ok {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "dashboard-password-rejected", "error": "That is not your password."})
			return
		}
	}
	msg, err := s.lockAction(a, id, verb, body.Accept, body.Message)
	if err == nil {
		s.audit(a.Name, clientIP(r), "lock."+verb+".asked", id) // the address of whoever did it; the lock's own lines say what came of it
	}
	if err != nil {
		replyErr(w, http.StatusBadRequest, err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"result": msg})
}

// auditGet is the last lines of the audit log, newest last.
func (s *Server) auditGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	var lines []json.RawMessage
	if f, err := os.Open(s.opt.AuditFile); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if t := strings.TrimSpace(sc.Text()); t != "" && json.Valid([]byte(t)) {
				lines = append(lines, json.RawMessage(t))
			}
		}
	}
	if len(lines) > 500 {
		lines = lines[len(lines)-500:]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"entries": lines})
}
