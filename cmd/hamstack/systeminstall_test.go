package main

import (
	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/ledger"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/install"
)

func TestSystemSetupPlan(t *testing.T) {
	old, oldLook := lookupUser, lookPath
	defer func() { lookupUser, lookPath = old, oldLook }()
	lookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }                 // the rule's commands, as on Debian
	lookupUser = func(string) (*user.User, error) { return nil, user.UnknownUserError("hamstack") } // a new account
	env := install.Env{Distro: distro.Info{ID: "debian", Family: distro.Debian}, Root: true}
	steps, err := systemSetupSteps(env, "/home/u/.local/bin/hamstack", []string{"winlink", "--radio", "dummy"})
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, s := range steps {
		all = append(all, s.Desc+" | "+strings.Join(s.Cmd, " "))
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"useradd --system --create-home --home-dir /var/lib/hamstack", "--groups dialout,audio hamstack",
		"loginctl enable-linger hamstack", "install -d -o hamstack -g hamstack /var/lib/hamstack/.local /var/lib/hamstack/.local/bin", "install -o hamstack -g hamstack -m 0755 '/home/u/.local/bin/hamstack' /var/lib/hamstack/.local/bin/hamstack",
		"systemctl --user -M \"$u@\" list-units", "--state=active,activating,reloading 'hamstack-*'", "visudo -cf", "install -D -o root -g root -m 0755 /home/u/.local/bin/hamstack /usr/local/lib/hamstack/hamstack-root",
		"/etc/sudoers.d/hamstack-helper", "runuser $pty -u hamstack", "hamstack \"$@\" sh setup winlink --radio dummy"} {
		if !strings.Contains(text, want) {
			t.Errorf("the plan lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "[ -t 0 ] && pty=--pty") {
		t.Error("the account's setup gets its own terminal, not the admin's")
	}
	if strings.Contains(text, "NOPASSWD: ALL") {
		t.Error("the account never gets a sudo rule for everything")
	}
	// An account that is already there is put in the groups, not created again.
	lookupUser = func(string) (*user.User, error) { return &user.User{Username: "hamstack"}, nil }
	steps, err = systemSetupSteps(env, "/home/u/.local/bin/hamstack", nil)
	if err != nil {
		t.Fatal(err)
	}
	all = nil
	for _, s := range steps {
		all = append(all, strings.Join(s.Cmd, " "))
	}
	if text := strings.Join(all, "\n"); strings.Contains(text, "useradd") || !strings.Contains(text, "usermod -aG dialout,audio hamstack") {
		t.Errorf("an existing account:\n%s", text)
	}
}

func TestRehomeRewritesOnlyPathsIntoTheOldHome(t *testing.T) {
	cfg := config.Config{
		Stations: []config.Station{{ID: "k0test", PatConfig: "/home/u/.config/hamstack/pat/k0test.json"}, {ID: "k0eoc", PatConfig: "/etc/pat/k0eoc.json"}},
		Web:      &config.WebSettings{Cert: "/home/u/certs/station.pem", Key: "/home/u/certs/station.key"},
	}
	changed := rehome(&cfg, "/home/u", "/var/lib/hamstack")
	if len(changed) != 3 || cfg.Stations[0].PatConfig != "/var/lib/hamstack/.config/hamstack/pat/k0test.json" ||
		cfg.Stations[1].PatConfig != "/etc/pat/k0eoc.json" || cfg.Web.Cert != "/var/lib/hamstack/certs/station.pem" {
		t.Errorf("%v %+v %+v", changed, cfg.Stations, cfg.Web)
	}
	if again := rehome(&cfg, "/home/u2", "/x"); len(again) != 0 {
		t.Error("a home that is only a prefix of another is not rewritten")
	}
}

func TestMovedPrograms(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"pat", "ragtime", "not-a-program"} {
		if err := os.MkdirAll(filepath.Join(home, ".local", "share", "hamstack", "apps", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := ledger.Add(home, ledger.Change{Kind: ledger.Files, Role: ledger.App, For: "mercury", Names: []string{home + "/.local/bin/mercury"}}); err != nil {
		t.Fatal(err)
	}
	if got := movedPrograms(home); !slices.Equal(got, []string{"mercury", "pat", "ragtime"}) {
		t.Errorf("%v", got)
	}
}

func TestSystemMovePlan(t *testing.T) {
	old, oldLook := lookupUser, lookPath
	defer func() { lookupUser, lookPath = old, oldLook }()
	lookupUser = func(string) (*user.User, error) { return nil, user.UnknownUserError("hamstack") }
	lookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	env := install.Env{Distro: distro.Info{ID: "debian", Family: distro.Debian}, Root: true}
	steps, err := systemMoveSteps(env, "/home/u/.local/bin/hamstack", "/home/u", "/home/u/settings/hamstack", []string{"certs/station.pem"}, []string{"pat", "mercury"})
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, s := range steps {
		all = append(all, strings.Join(s.Cmd, " "))
	}
	if all[0] != "/home/u/.local/bin/hamstack units remove" {
		t.Errorf("this account's station stops first: %s", all[0])
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"cd '/home/u'", "cp -a --parents", ".config/pat", "cp -a '/home/u/settings/hamstack'/. /var/lib/hamstack/.config/hamstack/", "'certs/station.pem'", "chown -R hamstack:hamstack /var/lib/hamstack",
		"sh system adopt /home/u", "sh install --yes\n", "sh install --yes pat mercury", "sh units install", "sh start", "sh enable"} {
		if !strings.Contains(text, want) {
			t.Errorf("the move lacks %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "useradd") > strings.Index(text, "cp -a --parents") {
		t.Error("the account comes before the copy")
	}
}
