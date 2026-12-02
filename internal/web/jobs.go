package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// JobInfo is a long-running operation (an update, a build, a system upgrade) as the pages show it: a title, how far
// it has got, and whether it worked. Its output is read separately, from where the page left off.
type JobInfo struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Kind       string    `json:"kind"`  // install, self, system, launch
	State      string    `json:"state"` // running, done, failed, cancelled
	Error      string    `json:"error,omitempty"`
	Started    time.Time `json:"started"`
	Ended      time.Time `json:"ended,omitempty"`
	Cmd        int       `json:"cmd"`  // which command of the job is running (1-based)
	Cmds       int       `json:"cmds"` // how many it has
	Step       int       `json:"step"` // the step the current command says it is on, and of how many
	Steps      int       `json:"steps"`
	StepDesc   string    `json:"stepDesc,omitempty"`
	Cancelable bool      `json:"cancelable"`
	Restart    bool      `json:"restart,omitempty"` // what it did needs a restart to take effect (the dashboard was updated)
	Service    string    `json:"service,omitempty"` // the service whose log belongs with this job's terminal
}

// JobDetail is a job with the lines of its output from a given point.
type JobDetail struct {
	JobInfo
	Lines []string `json:"lines"`
	Next  int      `json:"next"` // ask for lines from here next time
}

// JobControl is the part of the backend that runs jobs. A backend without it has no jobs, and the pages say so.
type JobControl interface {
	Jobs() []JobInfo
	Job(id string, since int) (JobDetail, bool)
	JobCancel(id string) error
}

// LogSource reads the log of a service or app by the name the pages use ("pat", "rigctld@ftdx10", "vnc@wsjtx").
type LogSource interface {
	ServiceLogs(name string, lines int) (string, error)
}

// AppAutostart turns an app's start at login on or off.
type AppAutostart interface {
	SetAppAutostart(name string, on bool) error
}

func (s *Server) jobList(w http.ResponseWriter, r *http.Request) {
	jc, ok := s.be.(JobControl)
	if !ok {
		writeJSON(w, http.StatusOK, []JobInfo{})
		return
	}
	jobs := jc.Jobs()
	if jobs == nil {
		jobs = []JobInfo{}
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) jobGet(w http.ResponseWriter, r *http.Request) {
	jc, ok := s.be.(JobControl)
	if !ok {
		http.NotFound(w, r)
		return
	}
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	d, found := jc.Job(r.PathValue("id"), max(since, 0))
	if !found {
		replyErr(w, http.StatusNotFound, fmt.Errorf("no such job"))
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) jobCancel(w http.ResponseWriter, r *http.Request) {
	jc, ok := s.be.(JobControl)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := jc.JobCancel(r.PathValue("id")); err != nil {
		replyErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ReportRequest is what the Support form sends: the logs' time range and the person's own account of the problem.
type ReportRequest struct {
	Since    string `json:"since"` // as journalctl takes it, or a browser's date-time; "" for the last lines only
	Until    string `json:"until"`
	What     string `json:"what"`     // what happened
	Expected string `json:"expected"` // what should have happened
	Steps    string `json:"steps"`    // how to make it happen
	Comments string `json:"comments"`
}

// Reporter makes the support report (a zip: logs, configs, checks, devices; callsigns and names hidden) that
// "hamstack report" writes.
type Reporter interface {
	Report(ReportRequest) ([]byte, error)
}

func (s *Server) reportPost(w http.ResponseWriter, r *http.Request) {
	rp, ok := s.be.(Reporter)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var req ReportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		replyErr(w, http.StatusBadRequest, fmt.Errorf("the report form could not be read: %w", err))
		return
	}
	b, err := rp.Report(req)
	if err != nil {
		replyErr(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="hamstack-report-`+time.Now().Format("20060102-1504")+`.zip"`)
	_, _ = w.Write(b)
}

func (s *Server) logsGet(w http.ResponseWriter, r *http.Request) {
	ls, ok := s.be.(LogSource)
	if !ok {
		http.NotFound(w, r)
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if n <= 0 || n > 1000 {
		n = 300
	}
	text, err := ls.ServiceLogs(r.PathValue("name"), n)
	if err != nil {
		replyErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

func (s *Server) appVerb(w http.ResponseWriter, r *http.Request) {
	name, verb := r.PathValue("name"), r.PathValue("verb")
	if (verb == "enable" || verb == "disable") && !requestAccount(r).Level.AtLeast(Admin) {
		replyErr(w, http.StatusForbidden, fmt.Errorf("the %s account cannot change what starts at login: it needs an admin or owner account", requestAccount(r).Name))
		return
	}
	switch verb {
	case "enable", "disable":
		as, ok := s.be.(AppAutostart)
		if !ok {
			http.NotFound(w, r)
			return
		}
		reply(w, as.SetAppAutostart(name, verb == "enable"))
	case "start":
		reply(w, s.be.OpenApp(name))
	case "stop":
		reply(w, s.be.CloseApp(name))
	default:
		reply(w, fmt.Errorf("unknown action %q", verb))
	}
}
