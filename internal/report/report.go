// Package report hides what identifies a station or a person in a support report, so it can be attached to a public
// issue: callsigns, grid squares, the account name, the home directory, the computer's name, and any private key.
package report

import (
	"archive/zip"
	"bytes"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Private keys never belong in a report, wherever they came from (a TLS key pasted into the config, a log line).
var privateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)

// Identity is what to hide.
type Identity struct {
	Callsigns []string // with or without an SSID: the base callsign is what is hidden, so every SSID goes with it
	Grids     []string // a 6-character grid also hides its 4-character square
	Home      string   // becomes /home/u
	User      string   // becomes u
	Host      string   // becomes host
}

// A setting whose name says it is secret, in an INI, JSON, YAML or KEY=VALUE line: its value is replaced, whatever
// program wrote it (Data2G's password hash, a token in a unit's environment).
var secretSetting = regexp.MustCompile(`(?im)^(\s*"?(?:[\w.-]+=)?[\w.-]*(?:password|passwd|passphrase|secret|token|hash|totp|api_?key|private_?key)[\w.-]*"?\s*[=:]\s*)("?)[^\n]*?("?)(,?)\s*$`)

// Redact returns text with id hidden and secret settings' values removed.
func Redact(text string, id Identity) string {
	text = privateKey.ReplaceAllString(text, "[private key removed]")
	text = secretSetting.ReplaceAllString(text, "${1}${2}[removed]${3}${4}")
	type rule struct {
		re *regexp.Regexp
		to string
	}
	var rules []rule
	word := func(s, to string) {
		if len(s) < 2 {
			return
		}
		rules = append(rules, rule{regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])` + regexp.QuoteMeta(s) + `($|[^A-Za-z0-9])`), "${1}" + to + "${2}"})
	}
	if id.Home != "" && id.Home != "/" {
		rules = append(rules, rule{regexp.MustCompile(regexp.QuoteMeta(id.Home)), "/home/u"})
	}
	var calls []string
	for _, c := range id.Callsigns {
		if base, _, _ := strings.Cut(strings.TrimSpace(c), "-"); len(base) >= 3 {
			calls = append(calls, base)
		}
	}
	sort.Slice(calls, func(i, j int) bool { return len(calls[i]) > len(calls[j]) })
	for _, c := range calls {
		word(c, "N0CALL")
	}
	for _, g := range id.Grids {
		if g = strings.TrimSpace(g); len(g) >= 6 {
			word(g, "FN31pr")
		}
		if len(g) >= 4 {
			word(g[:4], "FN31")
		}
	}
	// As a whole word anywhere ("by tester(uid=1001)", "/run/user/tester"): a name that is also an ordinary word goes too.
	word(id.User, "u")
	if id.Host != "" && id.Host != "localhost" {
		word(id.Host, "host")
	}
	for _, r := range rules {
		// Twice: a match takes the separator after it, so in "K1ABC K1ABC" the second copy has no boundary of its own
		// left on the first pass (matches do not overlap). Only every other copy can be missed, so twice is enough.
		text = r.re.ReplaceAllString(r.re.ReplaceAllString(text, r.to), r.to)
	}
	return text
}

// File is one file of a report.
type File struct {
	Name string // its path inside the zip: "logs/hamstack-web.service.log"
	Body string
}

// Zip packs the files, names and contents redacted, into a zip.
func Zip(files []File, id Identity) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	used := map[string]bool{}
	for _, f := range files {
		// Names are redacted too (a Pat file is named after its station, often a callsign); two that then
		// read the same are numbered, with a number no other name has taken (even one that ended in -2 already).
		name := Redact(f.Name, id)
		ext := path.Ext(name)
		for i := 2; used[name]; i++ {
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(Redact(f.Name, id), ext), i, ext)
		}
		used[name] = true
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(Redact(f.Body, id))); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// journalTime is what journalctl takes for --since and --until: "2026-12-02 14:30", "yesterday", "-2h", "1 hour ago".
var journalTime = regexp.MustCompile(`^[0-9A-Za-z :+.-]{1,40}$`)

// JournalTime checks a time from a person (or a browser's date-time field, "2026-12-02T14:30") for journalctl.
func JournalTime(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if len(s) >= 16 && s[10] == 'T' {
		s = s[:10] + " " + s[11:]
	}
	if !journalTime.MatchString(s) {
		return "", fmt.Errorf("%q is not a time the journal understands: use 2026-12-02 14:30, today, yesterday or -2h", s)
	}
	return s, nil
}
