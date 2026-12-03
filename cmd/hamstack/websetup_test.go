package main

import (
	"slices"
	"strings"
	"testing"
)

// The dashboard's guided setup becomes the same hamstack setup the terminal runs, every value checked first.
func TestSetupArgs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	args, names, summary, err := setupArgs("radio=dummy&activities=ft8,winlink&modem=ardopcf&call=k0test&grid=FN31pr")
	if err != nil {
		t.Fatal(err)
	}
	want := "setup --activities ft8,winlink --programs wsjtx-improved --yes --skip-groups --radio dummy --winlink-modem ardopcf --callsign K0TEST --grid FN31pr"
	if got := strings.Join(args, " "); got != want {
		t.Errorf("args:\n got %s\nwant %s", got, want)
	}
	for _, n := range []string{"hamlib", "ardopcf", "pat", "wsjtx-improved"} {
		if !slices.Contains(names, n) {
			t.Errorf("installs %v, missing %s", names, n)
		}
	}
	if !strings.Contains(summary, "Its modem: ardopcf") {
		t.Errorf("summary: %q", summary)
	}
	if args, _, _, _ := setupArgs("activities=ft8&programs="); !slices.Contains(args, "none") || !slices.Contains(args, "--no-radio") {
		t.Errorf("no radio, every program unticked: %v", args)
	}
	for v, why := range map[string]string{
		"radio=dummy&activities=winlink&call=K0TEST":             "choose how",
		"radio=dummy&activities=winlink&modem=ardopcf":           "callsign is needed",
		"radio=nosuch&activities=ft8":                            "unknown radio",
		"activities=ft8&call=not a call":                         "does not look like a callsign",
		"activities=ft8&grid=nowhere":                            "not a grid",
		"activities=ft8&programs=wsjtx,rm":                       "unknown program",
		"radio=dummy&activities=winlink&modem=--yes&call=K0TEST": "not one of",
	} {
		if _, _, _, err := setupArgs(v); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, want %q", v, err, why)
		}
	}
}
