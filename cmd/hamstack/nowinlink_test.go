package main

import (
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/config"
)

// A setup without Winlink (a callsign for the modems, Pat off) does not mention Pat where Pat plays no part.
func TestNoWinlinkLeavesPatOut(t *testing.T) {
	cfg := config.Config{NoPat: true, Active: "k0test", Stations: []config.Station{{ID: "k0test", Callsign: "K0TEST"}},
		Rigs: []config.Rig{{ID: "vhf", Profile: "digirig", Modem: config.Direwolf, NoCAT: true}}}
	note := func(c config.Config) string {
		for _, r := range networkRows(c, nil) {
			if r.What == "packet TNC: AGW" {
				return r.Note
			}
		}
		t.Fatal("no AGW row")
		return ""
	}
	if n := note(cfg); strings.Contains(n, "Pat") {
		t.Errorf("Pat off: %q", n)
	}
	if p := radioPat(cfg); !p.Off {
		t.Errorf("the Radios page's Pat section must be left out: %+v", p)
	}
	cfg.NoPat = false
	if n := note(cfg); !strings.HasPrefix(n, "Pat and ") {
		t.Errorf("Pat on: %q", n)
	}
}

// Mercury UI in the dashboard: Mercury's UI port is listed even before Mercury UI is installed (so a firewall install
// approves it), and held to this computer only while Mercury UI is installed.
func TestMercuryUIPortIsHeldToThisComputer(t *testing.T) {
	old, oldOK := mercuryUIInstalled, firewallApproves
	defer func() { mercuryUIInstalled, firewallApproves = old, oldOK }()
	approved := false
	firewallApproves = func(int) bool { return approved }
	cfg := config.Config{Rigs: []config.Rig{{ID: "hf", Profile: "dummy", Modem: config.Mercury, ArqPort: config.ArqPortBase, RigPort: 4532}}}
	held := func() bool {
		for _, p := range firewallPolicy(cfg) {
			if p.Port == 10000 {
				return p.Mode == config.AccessLocal
			}
		}
		return false
	}
	mercuryUIInstalled = func() bool { return false }
	if held() {
		t.Error("no Mercury UI: no rule (a firewall from before this port must not start refusing)")
	}
	mercuryUIInstalled = func() bool { return true }
	if held() {
		t.Error("a port the helper has not approved is left out: it would refuse the whole policy")
	}
	approved = true
	if !held() {
		t.Errorf("Mercury UI installed: port 10000 this computer only: %+v", firewallPolicy(cfg))
	}
}
