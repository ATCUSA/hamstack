package main

import (
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/install"
)

func TestDemoOnRefusesBeforeWritingAnything(t *testing.T) {
	old := demoFacts
	defer func() { demoFacts = old }()
	station := config.Config{Active: "home", Stations: []config.Station{{ID: "home", Callsign: "K0TEST"}}}
	withRig := station
	withRig.Rigs = []config.Rig{{ID: "sim-a", Profile: "simradio"}}
	for _, tc := range []struct {
		name                      string
		cfg                       config.Config
		env                       install.Env
		modem                     string
		container, module, loaded bool
		errHas                    string
	}{
		{name: "no modem chosen", cfg: station, modem: "", module: true, errHas: "choose the modem"},
		{name: "no station", cfg: config.Config{}, modem: "xara", module: true, errHas: "needs a station"},
		{name: "a rig of your own called sim-a", cfg: withRig, modem: "xara", module: true, errHas: "you have a rig called sim-a"},
		{name: "system install", cfg: station, env: install.Env{Helper: "/usr/local/bin/hamstack"}, modem: "xara", module: true, errHas: "system install"},
		{name: "a container", cfg: station, modem: "xara", container: true, module: true, errHas: "container cannot load"},
		{name: "a container that sees the host's module", cfg: station, modem: "xara", container: true, module: true, loaded: true, errHas: "container cannot load"},
		{name: "no module", cfg: station, modem: "xara", errHas: "no loopback sound card module"},
	} {
		demoFacts = func() (bool, bool, bool, string) { return tc.container, tc.module, tc.loaded, "" }
		steps, _, _, err := demoOnSteps(tc.cfg, tc.env, tc.modem)
		if err == nil || !strings.Contains(err.Error(), tc.errHas) || steps != nil {
			t.Errorf("%s: %v (want %q, no steps)", tc.name, err, tc.errHas)
		}
	}
}

func TestDemoModeWarnsAboutSharedSubstreams(t *testing.T) {
	old := demoFacts
	defer func() { demoFacts = old }()
	demoFacts = func() (bool, bool, bool, string) { return false, true, true, "8" }
	cfg := config.Config{Active: "home", Stations: []config.Station{{ID: "home", Callsign: "K0TEST"}}}
	_, _, notes, err := demoOnSteps(cfg, install.Env{}, "nosuch")
	if err == nil {
		t.Fatal("an unknown modem is refused")
	}
	_ = notes
	env := install.HostEnv() // plans only: nothing is run
	env.Helper = ""          // a user install, whatever account runs the test
	steps, _, notes, err := demoOnSteps(cfg, env, "direwolf")
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "8 substreams") {
		t.Errorf("notes: %v", notes)
	}
	if last := steps[len(steps)-1]; !strings.Contains(last.Desc, "sim-a and sim-b") {
		t.Errorf("the rigs are added last: %q", last.Desc)
	}
}
