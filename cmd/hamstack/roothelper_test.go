package main

import (
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/distro"
)

func TestTheRootHelperBuildsOnlyItsOwnCommands(t *testing.T) {
	for _, bad := range [][]string{
		{}, {"rm", "-rf", "/"}, {"pkg-install"}, {"pkg-install", "-o", "APT::Update::Pre-Invoke::=sh"}, {"pkg-install", "--allow-unauthenticated", "x"},
		{"pkg-install", "a;b"}, {"pkg-install", "a b"}, {"pkg-install", "../x"}, {"pkg-refresh", "extra"},
		{"web-port", "0"}, {"web-port", "65536"}, {"web-port", "443;x"}, {"web-port"},
		{"pkg-install", "evil.rpm"}, {"pkg-install", "hamlib-"}, {"pkg-install", "openssh-server"}, // only what hamstack installs
	} {
		if _, err := rootHelperCommand(distro.Debian, bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	cmds, err := rootHelperCommand(distro.Debian, []string{"pkg-install", "libhamlib-utils", "qt6-base-dev"})
	if err != nil || strings.Join(cmds[0], " ") != "apt-get install -y libhamlib-utils qt6-base-dev" {
		t.Errorf("%v %v", cmds, err)
	}
	if cmds, _ := rootHelperCommand(distro.Arch, []string{"pkg-install", "hamlib"}); cmds[0][0] != "pacman" {
		t.Errorf("%v", cmds)
	}
}

// Every package the catalog can ask for passes the helper's name check, on every distribution.
func TestEveryCatalogPackageIsANameTheHelperTakes(t *testing.T) {
	for _, p := range catalog.All {
		var names []string
		for _, ns := range p.Distro {
			names = append(names, ns...)
		}
		if p.Source != nil {
			for _, ns := range p.Source.Deps {
				names = append(names, ns...)
			}
		}
		for _, n := range names {
			if !pkgName.MatchString(n) {
				t.Errorf("%s: %q would be refused by the root helper", p.Name, n)
			}
		}
	}
}
