package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/install"
)

func TestOtherHamstacksFindsOtherAccountsOnly(t *testing.T) {
	proc := t.TempDir()
	proc1 := func(pid, exe, uid string) {
		d := filepath.Join(proc, pid)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Symlink(exe, filepath.Join(d, "exe"))
		_ = os.WriteFile(filepath.Join(d, "status"), []byte("Name:\tx\nUid:\t"+uid+"\t"+uid+"\t"+uid+"\t"+uid+"\n"), 0o644)
	}
	proc1("100", "/home/u/.local/bin/hamstack", "61234")   // someone else's (an unknown uid shows as a number)
	proc1("101", "/usr/local/bin/hamstack (deleted)", "0") // root: not an account's station
	proc1("102", "/usr/bin/bash", "61235")                 // not hamstack
	proc1("103", "/home/u/.local/bin/hamstack", "61234")   // the same account twice
	proc1("200", "/home/u/.local/bin/hamstack", "61236")   // this process
	got := otherHamstacks(proc, 200)
	if !slices.Equal(got, []string{"61234"}) {
		t.Errorf("%v", got)
	}
}

func TestSystemSetupPlan(t *testing.T) {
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
		"visudo -cf", "install -D -o root -g root -m 0755 /home/u/.local/bin/hamstack /usr/local/lib/hamstack/hamstack-root",
		"/etc/sudoers.d/hamstack-helper", "runuser -u hamstack", "setup \"$@\" sh winlink --radio dummy"} {
		if !strings.Contains(text, want) {
			t.Errorf("the plan lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "NOPASSWD: ALL") {
		t.Error("the account never gets a sudo rule for everything")
	}
}
