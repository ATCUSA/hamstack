package web

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// The status screen (docs/multi-user.md): what the station is doing, for anyone who can reach the dashboard, with no
// login. Frequencies, modes, who is operating each radio and whether it is transmitting, and the services' state;
// never mail, settings, logs, account names or anything that changes something. Off unless turned on (Settings).

type statusRig struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Online       bool   `json:"online"`
	Freq         int64  `json:"freq,omitempty"`
	Mode         string `json:"mode,omitempty"`
	Transmitting bool   `json:"transmitting"`
	InUse        bool   `json:"inUse"` // a dashboard account holds it (who is not shown: names are not for people who have not logged in)
}

type statusService struct {
	Name  string `json:"name"`
	What  string `json:"what"`
	State string `json:"state"`
}

type statusView struct {
	Station  string          `json:"station"`
	Site     string          `json:"site,omitempty"`
	Rigs     []statusRig     `json:"rigs"`
	Services []statusService `json:"services"`
	At       time.Time       `json:"at"`
}

// statusCache keeps the last answer briefly: the screen needs no login, so it must not let anyone make the
// radio computer read every radio as fast as they can ask.
var statusCache struct {
	sync.Mutex
	v  statusView
	at time.Time
}

func (s *Server) statusOn() bool { return s.opt.PublicStatus != nil && s.opt.PublicStatus() }

func (s *Server) statusData() statusView {
	statusCache.Lock()
	defer statusCache.Unlock()
	if time.Since(statusCache.at) < 2*time.Second {
		return statusCache.v
	}
	st := s.be.State()
	v := statusView{Station: st.Station, Site: st.Site, At: time.Now()}
	for _, sv := range st.Services {
		v.Services = append(v.Services, statusService{Name: sv.Name, What: sv.What, State: sv.State})
	}
	holders := map[string]string{}
	s.lockMu.Lock()
	s.sweepLocksLocked()
	for id, l := range s.locks {
		holders[id] = l.Holder
	}
	s.lockMu.Unlock()
	if rc, ok := s.rigs(); ok {
		for _, r := range rc.RigStates() {
			v.Rigs = append(v.Rigs, statusRig{ID: r.ID, Name: r.Name, Online: r.Online, Freq: r.Freq, Mode: r.Mode, Transmitting: r.PTT, InUse: holders[r.ID] != ""})
		}
	}
	statusCache.v, statusCache.at = v, time.Now()
	return v
}

func (s *Server) statusPage(w http.ResponseWriter, r *http.Request) {
	if !s.statusOn() {
		http.NotFound(w, r)
		return
	}
	render(w, "status.html", nil)
}

func (s *Server) statusAPI(w http.ResponseWriter, r *http.Request) {
	if !s.statusOn() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.statusData())
}
