package main

import (
	"slices"
	"testing"

	"github.com/ATCUSA/hamstack/internal/config"
)

func TestProfilesOf(t *testing.T) {
	cfg := config.Config{
		Active:   "k0test",
		Stations: []config.Station{{ID: "k0test", Callsign: "K0TEST"}},
		Rigs:     []config.Rig{{ID: "hf", Modem: config.Mercury}, {ID: "packet", Modem: config.Direwolf}},
	}
	for _, c := range []struct {
		kind, name string
		want       []string
	}{
		{"service", "mercury@hf", []string{"rig:hf"}},
		{"service", "direwolf@packet", []string{"rig:packet"}},
		{"service", "rigctld@gone", []string{"*"}}, // a rig that is not there: a grant on everything
		{"service", "pat", []string{"station:k0test"}},
		{"service", "gpsd", nil},
		{"service", "something", []string{"*"}},
		{"app", "wsjtx", []string{"rig:hf"}},                // stops the HF modem only
		{"app", "xastir", []string{"rig:hf", "rig:packet"}}, // not a radio program: every rig
		{"app", "console", nil},
		{"rig", "hf", []string{"rig:hf"}},
		{"rig", "made-up", nil}, // not a rig the station has
	} {
		if got := profilesOf(cfg, c.kind, c.name); !slices.Equal(got, c.want) {
			t.Errorf("%s %s: %v, want %v", c.kind, c.name, got, c.want)
		}
	}
	// FT8 only: no rig with an HF modem, yet WSJT-X still uses the radio.
	ft8 := config.Config{Rigs: []config.Rig{{ID: "hf", Modem: ""}}}
	if got := profilesOf(ft8, "app", "wsjtx"); !slices.Equal(got, []string{"rig:hf"}) {
		t.Errorf("a radio program with no HF modem: %v", got)
	}
	if got := patLockRigs(cfg); !slices.Equal(got, []string{"rig:hf", "rig:packet"}) {
		t.Errorf("Pat can key any rig with a modem: %v", got)
	}
}
