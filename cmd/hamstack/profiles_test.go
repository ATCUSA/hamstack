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
	} {
		if got := profilesOf(cfg, c.kind, c.name); !slices.Equal(got, c.want) {
			t.Errorf("%s %s: %v, want %v", c.kind, c.name, got, c.want)
		}
	}
}
