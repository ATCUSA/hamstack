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
	proc1 := func(pid, cgroup, uid string) {
		d := filepath.Join(proc, pid)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(d, "cgroup"), []byte("0::"+cgroup+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(d, "status"), []byte("Name:\tx\nUid:\t"+uid+"\t"+uid+"\t"+uid+"\t"+uid+"\n"), 0o644)
	}
	unit := "/user.slice/user-61234.slice/user@61234.service/app.slice/hamstack-rigctld@hf.service"
	proc1("100", unit, "61234")                                           // someone else's station (its rigctld, not hamstack itself)
	proc1("101", "/system.slice/hamstack-firewall.service", "0")          // root
	proc1("102", "/user.slice/user-61235.slice/session-1.scope", "61235") // not a hamstack unit
	proc1("103", unit, "61234")                                           // the same account twice
	proc1("200", unit, "61236")                                           // this process
	if got := otherHamstacks(proc, 200); !slices.Equal(got, []string{"61234"}) {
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
		"/etc/sudoers.d/hamstack-helper", "runuser --pty -u hamstack", "setup \"$@\" sh winlink --radio dummy"} {
		if !strings.Contains(text, want) {
			t.Errorf("the plan lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "runuser --pty") {
		t.Error("the account's setup gets its own terminal, not the admin's")
	}
	if strings.Contains(text, "NOPASSWD: ALL") {
		t.Error("the account never gets a sudo rule for everything")
	}
}
