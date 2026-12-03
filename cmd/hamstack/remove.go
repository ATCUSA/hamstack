package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/apps"
	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/install"
	"github.com/ATCUSA/hamstack/internal/ledger"
	"github.com/ATCUSA/hamstack/internal/svc"
	"github.com/ATCUSA/hamstack/internal/versions"
	"github.com/ATCUSA/hamstack/internal/web"
)

// removeFacts is what removing one program is planned from, gathered once so the plan can be tested.
type removeFacts struct {
	cfg        config.Config
	changes    []ledger.Change
	env        install.Env
	installed  func(name string) bool                       // is that catalog program installed now
	removal    func(pkgs []string) (install.Removal, error) // which of hamstack's packages nothing else needs
	appRunning func(unit string) bool                       // the program's own display (hamstack-vnc@NAME) is running
}

func gatherRemoveFacts() (removeFacts, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return removeFacts{}, err
	}
	changes, err := ledger.Load(home)
	if err != nil {
		return removeFacts{}, fmt.Errorf("cannot read hamstack's record of what it installed (%s): %w", ledger.Path(home), err)
	}
	cfg, err := config.Load() // not loadCfg: an unreadable config would look empty and skip every guard below
	if err != nil {
		return removeFacts{}, fmt.Errorf("cannot read hamstack's settings, so it cannot tell what still uses the program: %w", err)
	}
	env := install.HostEnv()
	return removeFacts{
		cfg: cfg, changes: changes, env: env,
		installed:  func(n string) bool { p, ok := catalog.ByName(n); return ok && versions.FindInstalled(p) != nil },
		removal:    func(pkgs []string) (install.Removal, error) { return install.PlanRemoval(env, pkgs) },
		appRunning: func(unit string) bool { return svc.Status(unit).Active == "active" },
	}, nil
}

// removePlan takes out one program hamstack installed: its files under ~/.local and the distribution packages it
// added for it that nothing else needs. It refuses while the setup still uses the program, and when hamstack has no
// record of installing it (it will not guess which files or packages are the person's own).
func removePlan(name string, f removeFacts) (steps []install.Step, notes []string, err error) {
	p, ok := catalog.ByName(name)
	switch {
	case name == "hamstack":
		return nil, nil, fmt.Errorf("to remove hamstack itself: hamstack uninstall")
	case !ok:
		return nil, nil, fmt.Errorf("no program %q (hamstack install --list)", name)
	}
	for _, r := range f.cfg.Rigs {
		if r.Modem == name || slices.Contains(r.Alt, name) {
			return nil, nil, fmt.Errorf("rig %s is set up with %s: give it another modem first (hamstack rig set %s modem MODEM, or none)", r.ID, name, r.ID)
		}
		if name == install.Hamlib && !r.NoCAT {
			return nil, nil, fmt.Errorf("rig %s's rig control uses hamlib (rigctld): remove the rig first (hamstack rig remove %s)", r.ID, r.ID)
		}
	}
	if name == install.Pat && !f.cfg.NoPat && len(f.cfg.Stations) > 0 {
		return nil, nil, fmt.Errorf("Winlink (Pat) is part of your setup: turn it off first (hamstack pat off)")
	}
	if name == install.GPSD && f.cfg.RunsGPSD() {
		return nil, nil, fmt.Errorf("gpsd runs for your GPS receiver: turn it off first (hamstack gps off)")
	}
	for _, q := range catalog.All {
		if slices.Contains(q.Requires, name) && f.installed(q.Name) {
			return nil, nil, fmt.Errorf("%s needs %s: remove %s first", q.Name, name, q.Name)
		}
	}

	var files bool
	var pkgs []string
	for _, c := range f.changes {
		switch {
		case c.For != name:
		case c.Kind == ledger.Files && len(c.Names) > 0:
			files = true
		case c.Kind == ledger.Packages && c.Role == ledger.App && len(c.Names) > 0:
			pkgs = append(pkgs, c.Names...)
		}
	}
	if !files && len(pkgs) == 0 {
		return nil, nil, fmt.Errorf("hamstack has no record of installing %s, so it does not guess what to remove: if your package manager installed it, remove it with that", name)
	}

	for _, a := range apps.All { // apps belong to a program through Package; the display is named after the app
		if unit := "hamstack-vnc@" + a.Name + ".service"; a.Package == name && f.appRunning(unit) {
			steps = append(steps, install.Step{Desc: "Close " + a.Name + "'s window in the dashboard (stop " + unit + ")", Optional: true, Do: func() error { return svc.Run("stop", unit) }})
		}
	}
	if files {
		steps = append(steps, install.Step{Desc: "Remove hamstack's copy of " + name + " from " + f.env.Prefix(), Do: func() error {
			msg, err := rollbackProgram(name)
			if msg != "" {
				fmt.Println("  " + msg)
			}
			return err
		}})
	}
	if len(pkgs) > 0 {
		r, err := f.removal(pkgs)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot check which of %s's packages are safe to remove: %w", name, err)
		}
		for _, cmd := range r.Cmds {
			steps = append(steps, install.Step{Desc: fmt.Sprintf("Remove the %d packages hamstack added for %s that nothing else uses", len(r.Remove), name), Cmd: cmd})
		}
		for _, q := range slices.Sorted(func(yield func(string) bool) {
			for k := range r.Needed {
				if !yield(k) {
					return
				}
			}
		}) {
			notes = append(notes, q+" stays installed: "+strings.Join(r.Needed[q], ", ")+" now needs it.")
		}
		steps = append(steps, install.Step{Desc: "Forget " + name + "'s packages in hamstack's record of changes", Do: func() error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			return ledger.Drop(home, func(c ledger.Change) bool { return c.Kind == ledger.Packages && c.Role == ledger.App && c.For == name })
		}})
	}
	if len(installedLaunchers()) > 0 {
		steps = append(steps, install.Step{Desc: "Refresh the menu entries (" + name + "'s goes)", Optional: true, Do: func() error {
			self, _ := os.Executable()
			_, err := installLaunchers(loadCfg(), self)
			return err
		}})
	}
	notes = append(notes, name+"'s own data (settings, logs, mail) is not touched. To install it again: hamstack install "+p.Name)
	return steps, notes, nil
}

func cmdRemove(args []string) error {
	flags, names := splitArgs(args)
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "show the plan, change nothing")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := fs.Parse(flags); err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("usage: hamstack remove PROGRAM... [--dry-run] [--yes]   (what is installed: hamstack versions)")
	}
	f, err := gatherRemoveFacts()
	if err != nil {
		return err
	}
	var steps []install.Step
	var notes []string
	for _, n := range names {
		s, ns, err := removePlan(strings.ToLower(n), f)
		if err != nil {
			return err
		}
		steps, notes = append(steps, s...), append(notes, ns...)
	}
	for _, n := range notes {
		fmt.Println("Note: " + n)
	}
	return install.Run(steps, install.Options{DryRun: *dry, Yes: *yes, Out: os.Stdout, In: bufioStdin()})
}

// cmdReinstall installs programs again the way they are installed now: one hamstack built from source is built again
// (with the build options set since, such as xara's registered speeds), anything else is installed again.
func cmdReinstall(args []string) error {
	flags, names := splitArgs(args)
	if len(names) == 0 {
		return fmt.Errorf("usage: hamstack reinstall PROGRAM... [--dry-run] [--yes]")
	}
	var src, plain, common, xaraOnly []string
	for _, n := range names {
		n = strings.ToLower(n)
		if reinstallFromSource(n) {
			src = append(src, n)
		} else {
			plain = append(plain, n)
		}
	}
	for _, f := range flags { // --registered is xara's: it goes only with the group xara is in
		if f == "--registered" || strings.HasPrefix(f, "--registered=") || f == "-registered" || strings.HasPrefix(f, "-registered=") {
			xaraOnly = append(xaraOnly, f)
		} else {
			common = append(common, f)
		}
	}
	if len(xaraOnly) > 0 && !slices.Contains(src, config.Xara) && !slices.Contains(plain, config.Xara) {
		return fmt.Errorf("--registered is a xara build option: hamstack reinstall xara --registered")
	}
	for _, g := range []struct {
		names []string
		extra []string
	}{{src, []string{"--force", "--from-source"}}, {plain, []string{"--force"}}} {
		if len(g.names) == 0 {
			continue
		}
		args := append(append(slices.Clone(g.names), common...), g.extra...)
		if slices.Contains(g.names, config.Xara) {
			args = append(args, xaraOnly...)
		}
		if err := cmdInstall(args); err != nil {
			return err
		}
	}
	fmt.Println("Services already running keep the old copy until they restart: hamstack restart")
	return nil
}

// reinstallFromSource: hamstack's copy of a program it can build is built again, unless that copy is a downloaded
// AppImage (Ragtime on x86-64), which is downloaded again. Pat, with no source recipe, is downloaded again too.
func reinstallFromSource(name string) bool {
	return builtByHamstack(name) && canBuildFromSource(name) && !recordedAppImage(name)
}

// recordedAppImage: one of the folders hamstack recorded for the program is an unpacked AppImage (it has AppRun).
func recordedAppImage(name string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	changes, _ := ledger.Load(home)
	for _, c := range changes {
		if c.Kind == ledger.Files && c.For == name {
			for _, p := range c.Names {
				if fileExists(filepath.Join(p, "AppRun")) {
					return true
				}
			}
		}
	}
	return false
}

// removeJob shows (Confirm unset) or runs the removal of one program from the dashboard. The page sends back the
// plan it showed, and the job runs only that plan.
func removeJob(r web.ManagementRequest) (any, error) {
	f, err := gatherRemoveFacts()
	if err != nil {
		return nil, err
	}
	steps, notes, err := removePlan(r.ID, f)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	for _, n := range notes {
		buf.WriteString("Note: " + n + "\n")
	}
	if err := install.Run(steps, install.Options{DryRun: true, Yes: true, Out: &buf, In: strings.NewReader("")}); err != nil {
		return nil, err
	}
	plan := buf.String()
	if !r.Confirm {
		return plan, nil
	}
	if r.Extra != plan {
		return nil, fmt.Errorf("the plan changed since it was shown: review it again")
	}
	args := []string{"remove", r.ID, "--yes"}
	spec := jobSpec{Title: "Remove " + r.ID, Kind: "install", Cmds: [][]string{args}, Cancelable: true}
	if sudo := needsSudo(steps); len(sudo) > 0 && !sudoPasswordless() {
		if r.Secret == "" {
			return nil, needSudo("Removing "+r.ID+"'s packages needs administrator rights (sudo).", sudo, "hamstack "+strings.Join(args, " "))
		}
		if err := verifySudoPassword(r.Secret); err != nil {
			return nil, err
		}
		spec.Secret = r.Secret
	}
	id, err := startJob(spec)
	if err != nil {
		return nil, err
	}
	return map[string]string{"job": id}, nil
}
