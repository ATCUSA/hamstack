package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/patcfg"
	"github.com/ATCUSA/hamstack/internal/report"
	"github.com/ATCUSA/hamstack/internal/svc"
	"github.com/ATCUSA/hamstack/internal/units"
	"github.com/ATCUSA/hamstack/internal/web"
)

const reportUsage = "usage: hamstack report [--since TIME] [--until TIME] [--lines N] [FILE]\n" +
	"  TIME as the journal takes it: \"2026-12-02 14:30\", today, yesterday, -2h\n" +
	"  default: the last 200 lines of each service's log, written to hamstack-report-DATE.zip here"

// cmdReport writes a zip for a bug report: what hamstack sees (rigs, devices, doctor, services), each service's log,
// and the configs hamstack writes, with callsigns, grids, names and secrets hidden.
func cmdReport(args []string) error {
	var req web.ReportRequest
	lines, out := 0, ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value\n%s", a, reportUsage)
			}
			i++
			return args[i], nil
		}
		var err error
		switch {
		case a == "--since":
			req.Since, err = val()
		case a == "--until":
			req.Until, err = val()
		case a == "--lines":
			var v string
			if v, err = val(); err == nil {
				if lines, err = strconv.Atoi(v); err != nil || lines < 1 {
					err = fmt.Errorf("--lines takes a number of lines, not %q", v)
				}
			}
		case strings.HasPrefix(a, "-"):
			err = fmt.Errorf("unknown option %s\n%s", a, reportUsage)
		default:
			out = a
		}
		if err != nil {
			return err
		}
	}
	if out == "" {
		out = "hamstack-report-" + time.Now().Format("20060102-1504") + ".zip"
	}
	b, err := buildReport(req, lines)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, b, 0o600); err != nil {
		return fmt.Errorf("writing the report: %w", err)
	}
	fmt.Printf("Report written: %s\n", out)
	fmt.Println("Callsigns, grid squares, your account and computer names are replaced (N0CALL, FN31pr, u, host), and passwords,")
	fmt.Println("keys and tokens are removed. Fill in issue.md inside it, or describe the problem in the issue.")
	fmt.Println("Look it over before you share it: a program's own log can still mention something personal.")
	return nil
}

func (webBackend) Report(req web.ReportRequest) ([]byte, error) { return buildReport(req, 0) }

// buildReport is the report's zip. lines 0: 200 lines of each log, or up to 5000 within a time range.
func buildReport(req web.ReportRequest, lines int) ([]byte, error) {
	since, err := report.JournalTime(req.Since)
	if err != nil {
		return nil, err
	}
	until, err := report.JournalTime(req.Until)
	if err != nil {
		return nil, err
	}
	if lines == 0 {
		lines = 200
		if since != "" || until != "" {
			lines = 5000
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("reading hamstack's config: %w", err)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	run := func(name string, argv ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		o, err := exec.CommandContext(ctx, name, argv...).CombinedOutput()
		if err != nil && len(o) == 0 {
			return "(" + err.Error() + ")"
		}
		return string(o)
	}
	var files []report.File
	add := func(name, body string) { files = append(files, report.File{Name: name, Body: body}) }

	var sum strings.Builder
	section := func(title, body string) {
		fmt.Fprintf(&sum, "\n===== %s =====\n%s\n", title, strings.TrimRight(body, "\n"))
	}
	system := run("sh", "-c", `. /etc/os-release 2>/dev/null; echo "$PRETTY_NAME"; uname -srm; echo "desktop: ${XDG_CURRENT_DESKTOP:-none} (${XDG_SESSION_TYPE:-no session})"`)
	version := run(self, "version")
	fmt.Fprintf(&sum, "hamstack report, %s\nlogs: %s\n", time.Now().Format(time.RFC3339), logRange(since, until, lines))
	section("system", system)
	section("hamstack version", version)
	for _, c := range [][]string{{"rigs"}, {"stations"}, {"devices"}, {"config", "changed"}, {"doctor"}, {"versions", "--offline"}} {
		section("hamstack "+strings.Join(c, " "), run(self, c...))
	}
	unitNames := []string{"hamstack-web.service"}
	for _, s := range units.ServicesFor(cfg) {
		if !slices.Contains(unitNames, s.Unit()) {
			unitNames = append(unitNames, s.Unit())
		}
	}
	section("services", run("systemctl", append([]string{"--user", "list-units", "--all", "--no-pager", "--plain"}, append(unitNames, "vnc@*", "hamstack-*")...)...))
	add("summary.txt", sum.String())
	add("issue.md", issueText(req, version, system))

	for _, u := range unitNames {
		t, err := svc.LogsRange(u, lines, since, until)
		if err != nil && t == "" {
			t = "(" + err.Error() + ")"
		}
		add("logs/"+u+".log", t)
	}

	// The configs hamstack writes. Not its password and account files, not TLS keys, and not Pat's config file:
	// only the Pat settings hamstack manages, so the Winlink password is never read.
	if dir, err := config.Dir(); err == nil {
		addFile(add, "config/hamstack/config.json", filepath.Join(dir, "config.json"))
		rigFiles, _ := filepath.Glob(filepath.Join(dir, "rigs", "*", "*"))
		for _, f := range rigFiles {
			rel, _ := filepath.Rel(dir, f)
			addFile(add, "config/hamstack/"+filepath.ToSlash(rel), f)
		}
	}
	if ud, err := units.Dir(); err == nil {
		unitFiles, _ := filepath.Glob(filepath.Join(ud, "hamstack-*"))
		for _, f := range unitFiles {
			addFile(add, "config/systemd/"+filepath.Base(f), f)
		}
	}
	keys := []string{"mycall", "locator", "http_addr"}
	for _, f := range patFields {
		keys = append(keys, f.Key)
	}
	var shownCalls, shownGrids []string // what the body below prints, hidden even if Pat's file changes before the end
	for _, st := range cfg.Stations {
		if st.PatConfig == "" || !fileExists(st.PatConfig) {
			continue
		}
		vals, err := patcfg.Fields(st.PatConfig, keys)
		shownCalls, shownGrids = append(shownCalls, vals["mycall"]), append(shownGrids, vals["locator"])
		var b strings.Builder
		fmt.Fprintf(&b, "# The Pat settings hamstack manages, from %s (nothing else in the file is read)\n", st.PatConfig)
		if err != nil {
			fmt.Fprintf(&b, "(%v)\n", err)
		}
		for _, k := range keys {
			fmt.Fprintf(&b, "%s = %q\n", k, vals[k])
		}
		add("config/pat/"+st.ID+".txt", b.String())
	}
	id := reportIdentity(cfg)
	id.Callsigns, id.Grids = append(id.Callsigns, shownCalls...), append(id.Grids, shownGrids...)
	if now, err := config.Load(); err == nil { // changed while the report was being made: hide both versions
		later := reportIdentity(now)
		id.Callsigns, id.Grids = append(id.Callsigns, later.Callsigns...), append(id.Grids, later.Grids...)
	}
	return report.Zip(files, id)
}

// addFile adds a text file of a sensible size; anything else is named and skipped.
func addFile(add func(string, string), name, path string) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return
	}
	if st.Size() > 512<<10 {
		add(name, fmt.Sprintf("(skipped: %d bytes)\n", st.Size()))
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		add(name, "("+err.Error()+")\n")
		return
	}
	if !utf8.Valid(b) {
		add(name, "(skipped: not text)\n")
		return
	}
	add(name, string(b))
}

func logRange(since, until string, lines int) string {
	r := fmt.Sprintf("the last %d lines of each service", lines)
	if since != "" {
		r += ", since " + since
	}
	if until != "" {
		r += ", until " + until
	}
	return r
}

// issueText is the bug report form's own layout (.github/ISSUE_TEMPLATE/bug_report.yml), filled in with what the
// person wrote in the dashboard and what hamstack knows; paste it into the issue.
func issueText(req web.ReportRequest, version, system string) string {
	or := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "(describe it here)"
		}
		return strings.TrimSpace(s)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### What happened\n\n%s\n\n### What you expected\n\n%s\n\n### Steps to reproduce\n\n%s\n\n", or(req.What), or(req.Expected), or(req.Steps))
	fmt.Fprintf(&b, "### hamstack version\n\n%s\n\n### Distribution\n\n%s\n\n", strings.TrimSpace(version), strings.TrimSpace(system))
	if c := strings.TrimSpace(req.Comments); c != "" {
		fmt.Fprintf(&b, "### Comments\n\n%s\n\n", c)
	}
	b.WriteString("### Doctor, logs and configs\n\nIn the attached report: summary.txt, logs/, config/.\n")
	return b.String()
}

func reportIdentity(cfg config.Config) report.Identity {
	id := report.Identity{Grids: []string{cfg.Grid}}
	for _, s := range cfg.Stations {
		id.Callsigns = append(id.Callsigns, s.Callsign)
		// Pat's own callsign and locator can differ from anything in hamstack's config.
		if vals, err := patcfg.Fields(s.PatConfig, []string{"mycall", "locator"}); err == nil {
			id.Callsigns = append(id.Callsigns, vals["mycall"])
			id.Grids = append(id.Grids, vals["locator"])
		}
	}
	for _, r := range cfg.Rigs {
		id.Callsigns = append(id.Callsigns, r.Packet.Call)
	}
	for _, s := range cfg.Sites {
		id.Grids = append(id.Grids, s.Grid)
	}
	id.Home, _ = os.UserHomeDir()
	if u, err := user.Current(); err == nil {
		id.User = u.Username
	}
	id.Host, _ = os.Hostname()
	return id
}
