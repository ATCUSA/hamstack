package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/netinfo"
	"github.com/ATCUSA/hamstack/internal/tui"
	"github.com/ATCUSA/hamstack/internal/web"
)

// Each radio's switches show at their level: safe ones in the normal list, what changes the air or the network under
// Advanced, licence-level under Expert.
func TestRadioSwitchesAreAtTheirLevels(t *testing.T) {
	old := ardopFirewallReady
	ardopFirewallReady = func(config.Rig) bool { return false }
	defer func() { ardopFirewallReady = old }()
	cfg := config.Config{Rigs: []config.Rig{{ID: "hf", Profile: "dummy", Modem: config.Xara, Alt: []string{config.Ardopcf}, SharedAudio: true}}}
	got := map[string]tui.Setting{}
	for _, s := range rigSettings(cfg) {
		got[s.Key] = s
	}
	want := map[string]struct{ level, value string }{
		"rig:hf:xara-gui":        {"", "on"},  // on by default
		"rig:hf:xara-monitor":    {"", "off"}, // off by default (owner, 2026-11-26)
		"rig:hf:shared-audio":    {tui.SettingAdvanced, "on"},
		"rig:hf:ardop-gui":       {tui.SettingAdvanced, "off"}, // no firewall helper here
		"rig:hf:xara-registered": {tui.SettingExpert, "off"},
		"rig:hf:radio-auto-tx":   {tui.SettingAdvanced, "off"},
	}
	for k, w := range want {
		s, ok := got[k]
		if !ok || s.Level != w.level || s.Value != w.value || s.Kind != tui.SettingToggle {
			t.Errorf("%s: %+v, want level %q value %q", k, s, w.level, w.value)
		}
	}
	if len(got) != len(want) {
		t.Errorf("extra switches: %v", got)
	}
}

func TestRigSwitchOnFollowsTheDefaults(t *testing.T) {
	r := config.Rig{ID: "hf", Modem: config.Xara}
	if !rigSwitchOn(r, "xara-gui") || rigSwitchOn(r, "xara-monitor") || rigSwitchOn(r, "xara-registered") {
		t.Error("defaults: screen on, monitor and registered off")
	}
	r.XaraGUI = config.Set(false)
	if rigSwitchOn(r, "xara-gui") {
		t.Error("turned off stays off")
	}
}

// Turning on a shell, a carrier or VARA licence speeds is an Expert setting; turning them off never is.
func TestExpertOnlyRequests(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // start from no saved settings, not the developer's
	for _, r := range []web.ManagementRequest{
		{Action: "dashboard.console", Value: "on"}, {Action: "dashboard.tune", Value: "on"},
		{Action: "setting.set", ID: "rig:hf:xara-registered", Value: "on"}, {Action: "rig.set", Value: "xara-registered", Extra: "on"},
		// an empty value flips a toggle, so it can turn one on
		{Action: "setting.set", ID: "rig:hf:xara-registered"}, {Action: "setting.set", ID: "xara-registered-build"},
		{Action: "setting.set", ID: "xara-registered-build", Value: "on"},
	} {
		if !expertOnly(r) {
			t.Errorf("%+v must need Expert mode", r)
		}
	}
	for _, r := range []web.ManagementRequest{
		{Action: "dashboard.console", Value: "off"}, {Action: "dashboard.tune", Value: "off"},
		{Action: "setting.set", ID: "rig:hf:xara-registered", Value: "off"}, {Action: "setting.set", ID: "rig:hf:xara-gui", Value: "on"},
		{Action: "setting.set", ID: "xara-registered-build", Value: "off"}, {Action: "setting.set", ID: "xara-registered-build", Value: "default"},
	} {
		if expertOnly(r) {
			t.Errorf("%+v must not", r)
		}
	}
}

// A radio's page has its own switches, from the same list Settings uses, named without the radio, with their defaults;
// and the Tune button for a radio with CAT control.
func TestRadioPageHasItsOwnSwitches(t *testing.T) {
	old := ardopFirewallReady
	ardopFirewallReady = func(config.Rig) bool { return false }
	defer func() { ardopFirewallReady = old }()
	cfg := config.Config{Web: &config.WebSettings{RigTune: true}, Rigs: []config.Rig{
		{ID: "hf", Profile: "dummy", Modem: config.Xara, SharedAudio: true, XaraMonitor: config.Set(true)},
		{ID: "vhf", Profile: "digirig", Modem: config.Direwolf, NoCAT: true},
	}}
	got := map[string]web.RadioSetting{}
	for _, s := range radioSettings(cfg, cfg.Rigs[0]) {
		got[s.Key] = s
	}
	if s := got["rig:hf:xara-monitor"]; s.Label != "xara's monitor" || !s.Changed || s.Default != "off" {
		t.Errorf("monitor: %+v", s)
	}
	if s := got["rig:hf:xara-gui"]; s.Changed || s.Value != "on" {
		t.Errorf("screen at its default: %+v", s)
	}
	if s := got["rig-tune"]; !s.Changed || s.Level != tui.SettingAdvanced {
		t.Errorf("Tune: %+v", s)
	}
	for k := range got {
		if strings.HasPrefix(k, "rig:vhf:") {
			t.Errorf("another radio's switch on hf's page: %s", k)
		}
	}
	if s := radioSettings(cfg, cfg.Rigs[1]); slices.ContainsFunc(s, func(s web.RadioSetting) bool { return s.Key == "rig-tune" }) {
		t.Error("no Tune button without CAT control")
	}
}

// Who can reach a port is where its program listens, narrowed by a firewall rule; the setting alone is not it (the
// Radios page showed xara's loopback ports as reachable by anyone).
func TestEffectiveReach(t *testing.T) {
	for _, tc := range []struct {
		open     bool
		scope    netinfo.Scope
		enforced string
		want     string
	}{
		{false, netinfo.Network, "", ""},
		{true, netinfo.Local, "", config.AccessLocal}, // xara on loopback: this computer, whatever the setting
		{true, netinfo.Local, config.AccessAll, config.AccessLocal},
		{true, netinfo.Network, "", config.AccessAll}, // every address, no rule
		{true, netinfo.Network, config.AccessLocal, config.AccessLocal},
		{true, netinfo.Network, config.AccessNetwork, config.AccessNetwork},
		{true, netinfo.Address, "", config.AccessNetwork},
		{true, netinfo.Address, config.AccessAll, config.AccessNetwork}, // a rule never widens it
	} {
		if got := effectiveReach(tc.open, tc.scope, tc.enforced); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

// Demo mode is gated by its action names, whatever the value: no empty or odd value gets past Expert mode.
func TestDemoModeIsExpertOnly(t *testing.T) {
	if expertOnly(web.ManagementRequest{Action: "demo.off"}) {
		t.Error("turning demo mode off only removes things: it is not kept for Expert mode")
	}
	for _, a := range []string{"demo.plan", "demo.run"} {
		for _, v := range []string{"", "off", "default", "xara"} {
			if !expertOnly(web.ManagementRequest{Action: a, Value: v}) {
				t.Errorf("%s %q is not kept for Expert mode", a, v)
			}
		}
	}
}
