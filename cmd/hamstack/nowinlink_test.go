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
