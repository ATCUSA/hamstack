package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/install"
	"github.com/ATCUSA/hamstack/internal/ledger"
)

func TestRemovePlan(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no menu entries
	xaraFiles := ledger.Change{Kind: ledger.Files, Role: ledger.App, For: "xara", Names: []string{"/home/u/.local/bin/xara"}}
	fldigiPkgs := ledger.Change{Kind: ledger.Packages, Role: ledger.App, For: "fldigi", Names: []string{"fldigi", "libflxmlrpc1"}}
	buildPkgs := ledger.Change{Kind: ledger.Packages, Role: ledger.Build, For: "xara", Names: []string{"cargo"}}
	rig := func(r config.Rig) config.Config { return config.Config{Rigs: []config.Rig{r}} }
	for _, tc := range []struct {
		name, prog string
		cfg        config.Config
		changes    []ledger.Change
		installed  []string
		errHas     string
		stepsHave  []string
		notesHave  string
	}{
		{name: "hamstack itself", prog: "hamstack", errHas: "hamstack uninstall"},
		{name: "unknown", prog: "ft9", errHas: "no program"},
		{name: "a rig's modem", prog: "xara", cfg: rig(config.Rig{ID: "hf", Modem: "xara"}), changes: []ledger.Change{xaraFiles}, errHas: "rig hf is set up with xara"},
		{name: "a rig's other modem", prog: "xara", cfg: rig(config.Rig{ID: "hf", Modem: "ardopcf", Alt: []string{"xara"}}), changes: []ledger.Change{xaraFiles}, errHas: "rig hf is set up with xara"},
		{name: "hamlib with a CAT rig", prog: "hamlib", cfg: rig(config.Rig{ID: "hf"}), errHas: "rig control uses hamlib"},
		{name: "needed by another installed program", prog: "hamlib", installed: []string{"mercury"}, errHas: "mercury needs hamlib"},
		{name: "no record", prog: "xara", errHas: "no record of installing xara"},
		{name: "a source build", prog: "xara", changes: []ledger.Change{xaraFiles, buildPkgs},
			stepsHave: []string{"Remove hamstack's copy of xara"}, notesHave: "not touched"},
		{name: "packages, one still needed", prog: "fldigi", changes: []ledger.Change{fldigiPkgs},
			stepsHave: []string{"Remove the 1 packages hamstack added for fldigi", "Forget fldigi's packages"}, notesHave: "libflxmlrpc1 stays installed"},
	} {
		f := removeFacts{cfg: tc.cfg, changes: tc.changes, env: install.HostEnv(),
			installed: func(n string) bool {
				for _, i := range tc.installed {
					if i == n {
						return true
					}
				}
				return false
			},
			removal: func(pkgs []string) (install.Removal, error) {
				if strings.Contains(strings.Join(pkgs, " "), "cargo") {
					t.Errorf("%s: a build package was offered for removal: %v", tc.name, pkgs)
				}
				return install.Removal{Remove: []string{"fldigi"}, Needed: map[string][]string{"libflxmlrpc1": {"flrig"}}, Cmds: [][]string{{"sudo", "apt-get", "remove", "fldigi"}}}, nil
			},
			appRunning: func(string) bool { return false }}
		steps, notes, err := removePlan(tc.prog, f)
		if tc.errHas != "" {
			if err == nil || !strings.Contains(err.Error(), tc.errHas) {
				t.Errorf("%s: err %v, want %q", tc.name, err, tc.errHas)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		var descs []string
		for _, s := range steps {
			descs = append(descs, s.Desc)
		}
		all := strings.Join(descs, "\n")
		for _, want := range tc.stepsHave {
			if !strings.Contains(all, want) {
				t.Errorf("%s: no step %q in:\n%s", tc.name, want, all)
			}
		}
		if !strings.Contains(strings.Join(notes, "\n"), tc.notesHave) {
			t.Errorf("%s: notes %q, want %q", tc.name, notes, tc.notesHave)
		}
	}
}

// The app's display is named after the app, which is not always the program's name (wsjtx for wsjtx-improved).
func TestRemoveClosesTheAppsDisplay(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f := removeFacts{env: install.HostEnv(), installed: func(string) bool { return false },
		changes:    []ledger.Change{{Kind: ledger.Files, Role: ledger.App, For: "wsjtx-improved", Names: []string{"/home/u/.local/bin/wsjtx"}}},
		appRunning: func(unit string) bool { return unit == "hamstack-vnc@wsjtx.service" }}
	steps, _, err := removePlan("wsjtx-improved", f)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) == 0 || !strings.Contains(steps[0].Desc, "stop hamstack-vnc@wsjtx.service") {
		t.Errorf("the running display is not closed first: %+v", steps)
	}
}

// "hamstack uninstall xara" must never go on to take out all of hamstack.
func TestUninstallRefusesAProgramName(t *testing.T) {
	for _, args := range [][]string{{"xara"}, {"--yes", "xara"}, {"xara", "--yes"}} {
		if err := cmdUninstall(args); err == nil || !strings.Contains(err.Error(), "hamstack remove xara") {
			t.Errorf("uninstall %v: %v", args, err)
		}
	}
}

// --registered belongs to xara: without xara in the request it is refused before anything is installed.
func TestReinstallRegisteredNeedsXara(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := cmdReinstall([]string{"fldigi", "--registered", "--dry-run"}); err == nil || !strings.Contains(err.Error(), "xara build option") {
		t.Errorf("got %v", err)
	}
}

// A downloaded AppImage (Ragtime on x86-64) is downloaded again; a source build is built again.
func TestReinstallKeepsHowItCame(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := filepath.Join(home, ".local", "share", "hamstack", "apps", "ragtime")
	os.MkdirAll(app, 0o755)
	ledger.Add(home, ledger.Change{Kind: ledger.Files, Role: ledger.App, For: "ragtime", Names: []string{app}})
	if !canBuildFromSource("ragtime") {
		t.Skip("ragtime has no source recipe")
	}
	if !reinstallFromSource("ragtime") {
		t.Error("a source-built Ragtime (no AppRun) is not built again")
	}
	os.WriteFile(filepath.Join(app, "AppRun"), nil, 0o755)
	if reinstallFromSource("ragtime") {
		t.Error("a downloaded Ragtime AppImage would be built from source")
	}
}
