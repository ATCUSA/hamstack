package main

import (
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/install"
)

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
		"systemctl --user -M \"$u@\" list-units", "--state=active,activating,reloading 'hamstack-*'", "visudo -cf", "install -D -o root -g root -m 0755 /home/u/.local/bin/hamstack /usr/local/lib/hamstack/hamstack-root",
		"/etc/sudoers.d/hamstack-helper", "runuser $pty -u hamstack", "setup \"$@\" sh winlink --radio dummy"} {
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
}
