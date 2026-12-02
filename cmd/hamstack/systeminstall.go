package main

import (
	"fmt"
	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/ledger"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/groups"
	"github.com/ATCUSA/hamstack/internal/install"
)

// The system install (docs/multi-user.md, owner's decision 2026-12-01): one station for the whole computer, run by a
// "hamstack" service account. It is the ordinary install, as that account: no login shell, its home in
// /var/lib/hamstack, in the serial and audio groups, its services started at boot (lingering). People use it through
// the dashboard's accounts; an admin on the computer runs "sudo -u hamstack hamstack ...".

const (
	systemUser = "hamstack"
	systemHome = "/var/lib/hamstack"
	// systemHelperRule lets the service account run the root helper, and nothing else, as root.
	systemHelperRule = "/etc/sudoers.d/hamstack-helper"
	// systemSetupRule was a setup-time rule of an earlier version; uninstall still removes it if it is there.
	systemSetupRule = "/etc/sudoers.d/hamstack-setup"
)

var systemBin = filepath.Join(systemHome, ".local", "bin", "hamstack")

// lookupUser finds an account: a variable, so a test does not depend on this computer's accounts.
var lookupUser = user.Lookup

// nologin is the distribution's shell that refuses a login.
func nologin() string {
	for _, p := range []string{"/usr/sbin/nologin", "/usr/bin/nologin", "/sbin/nologin"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "/usr/sbin/nologin"
}

// systemSetupSteps make the service account and run the ordinary setup as it. setupArgs go to "hamstack setup".
func systemSetupSteps(env install.Env, self string, setupArgs []string) ([]install.Step, error) {
	steps, err := systemAccountSteps(env, self)
	if err != nil {
		return nil, err
	}
	run, err := asAccount(env, "Set the station up as the "+systemUser+" account (the usual guided setup)", append([]string{"setup"}, setupArgs...)...)
	if err != nil {
		return nil, err
	}
	return append(steps, run), nil
}

// asAccount is a step that runs the account's hamstack with args, as that account, in its own service manager's
// environment. Its own terminal when there is one (a source build is downloaded code: it must not reach the
// admin's); with no terminal (a script) none, or it would wait for an answer that never comes.
func asAccount(env install.Env, desc string, args ...string) (install.Step, error) {
	script := `u=$(id -u ` + systemUser + `); for i in $(seq 30); do systemctl is-active -q user@$u.service && break; sleep 1; done; ` +
		`pty=; [ -t 0 ] && pty=--pty; exec runuser $pty -u ` + systemUser + ` -- env HOME=` + systemHome + ` XDG_RUNTIME_DIR=/run/user/$u DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$u/bus ` +
		systemBin + ` "$@"`
	argv, err := env.Priv(append([]string{"sh", "-c", script, "sh"}, args...)...)
	return install.Step{Desc: desc, Cmd: argv}, err
}

// systemAccountSteps make (or bring up to date) the service account, its programs' folder, its rules and helper.
func systemAccountSteps(env install.Env, self string) ([]install.Step, error) {
	priv := func(desc string, cmd ...string) (install.Step, error) {
		argv, err := env.Priv(cmd...)
		return install.Step{Desc: desc, Cmd: argv}, err
	}
	var steps []install.Step
	// Asked of systemd, as root, for every account with a service manager: a unit restarting has no process for a
	// moment, but systemd still knows it is meant to run.
	check := `bad=; for u in $(loginctl list-users --no-legend | awk '{print $2}'); do [ "$u" = ` + systemUser + ` ] && continue; ` +
		`if systemctl --user -M "$u@" list-units --no-legend --state=active,activating,reloading 'hamstack-*' 2>/dev/null | grep -q .; then ` +
		`echo "hamstack is running for $u: stop it there first (as that account: hamstack stop; hamstack linger off), then run this again" >&2; bad=1; fi; done; [ -z "$bad" ]`
	c, err := priv("Check that no other account runs hamstack (its services would hold the radios)", "sh", "-c", check)
	if err != nil {
		return nil, err
	}
	steps = append(steps, c)
	serial := groups.SerialGroupName(env.Distro.Family, "")
	grp := serial + ",audio"
	if _, err := lookupUser(systemUser); err != nil {
		s, err := priv("Create the "+systemUser+" service account (no login, home "+systemHome+", groups "+grp+")",
			"useradd", "--system", "--create-home", "--home-dir", systemHome, "--shell", nologin(), "--groups", grp, systemUser)
		if err != nil {
			return nil, err
		}
		steps = append(steps, s)
	} else {
		s, err := priv("Put the "+systemUser+" account in the "+grp+" groups", "usermod", "-aG", grp, systemUser)
		if err != nil {
			return nil, err
		}
		steps = append(steps, s)
	}
	for _, c := range []struct {
		desc string
		cmd  []string
	}{
		// A home kept by an earlier uninstall was handed to root, and useradd leaves an existing home as it is.
		{"Make its home " + systemHome + " its own", []string{"chown", "-R", systemUser + ":" + systemUser, systemHome}},
		{"Start its services at boot, with nobody logged in", []string{"loginctl", "enable-linger", systemUser}},
		{"Copy hamstack into its own programs (so it can update itself): " + systemBin, []string{"sh", "-c",
			"install -d -o " + systemUser + " -g " + systemUser + " " + systemHome + "/.local " + filepath.Dir(systemBin) + // its folders, not root's
				" && install -o " + systemUser + " -g " + systemUser + " -m 0755 " + shq(self) + " " + systemBin}},
	} {
		s, err := priv(c.desc, c.cmd...)
		if err != nil {
			return nil, err
		}
		steps = append(steps, s)
	}
	// Its system updates, reboot and shut down from the dashboard: the same exact-commands rule "hamstack system
	// allow" writes for a person.
	rule, err := systemRule(systemUser, env.Distro.Family)
	if err != nil {
		return nil, fmt.Errorf("the dashboard's system update and restart rule cannot be written (%w): install what it names, then run this again", err)
	}
	{
		s, err := sudoersFileStep(env, "Let it update and restart this computer from the dashboard, these commands only (checked with visudo first)", systemSudoersPrefix+systemUser, rule, "system")
		if err != nil {
			return nil, err
		}
		steps = append(steps, s)
	}
	// Program installs (and the dashboard's low port) go through a root-owned copy of hamstack whose root-helper
	// command checks what it is asked: the account may run that and nothing else as root.
	helper, err := priv("Put a root-owned copy of hamstack at "+install.RootHelper+" (its root-helper installs packages, names checked)",
		"install", "-D", "-o", "root", "-g", "root", "-m", "0755", self, install.RootHelper)
	if err != nil {
		return nil, err
	}
	steps = append(steps, helper)
	helperRule, err := sudoersFileStep(env, "Let it run that helper, and only that, as root (checked with visudo first)", systemHelperRule,
		"# Written by hamstack setup --system: the hamstack account installs programs through this helper, which checks\n"+
			"# every package name. Removed by hamstack uninstall --system.\n"+
			systemUser+" ALL=(root) NOPASSWD: "+install.RootHelper+" root-helper *\n", "system")
	if err != nil {
		return nil, err
	}
	steps = append(steps, helperRule)
	return steps, nil
}

func systemSetup(setupArgs []string, dry, yes bool) error {
	if env := install.HostEnv(); env.Distro.Family == distro.Unknown {
		return fmt.Errorf("hamstack does not know this distribution: the system install needs Debian, Ubuntu, Fedora or Arch")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	steps, err := systemSetupSteps(install.HostEnv(), self, setupArgs)
	if err != nil {
		return err
	}
	notice := "System install: one station for this whole computer, run by the " + systemUser + " service account.\n" +
		"  - People use it through the dashboard's accounts (hamstack dashboard user, as that account).\n" +
		"  - On this computer, run hamstack as it: sudo -u " + systemUser + " " + systemBin + " ...\n" +
		"  - Whole-desktop sharing and desktop menu entries need someone's own login: not part of a system install.\n"
	if err := install.Run(steps, install.Options{DryRun: dry, Yes: yes, Notice: notice}); err != nil {
		return err
	}
	if !dry {
		fmt.Printf("\nThe station runs as %s. On this computer: sudo -u %s %s status\n", systemUser, systemUser, systemBin)
	}
	return nil
}

// systemUninstallSteps take the system install out again: its services, the account, its rules; its home (settings,
// mailboxes, logs) only when removeHome is set, after the backup the caller offers.
func systemUninstallSteps(env install.Env, removeHome bool) ([]install.Step, error) {
	if _, err := lookupUser(systemUser); err != nil {
		return nil, fmt.Errorf("there is no system install here (no %s account)", systemUser)
	}
	stop := `u=$(id -u ` + systemUser + `); loginctl disable-linger ` + systemUser + `; systemctl stop user@$u.service 2>/dev/null || true`
	// Its dashboard's low port, if it had one: its own file, then the system's settings as they are without it.
	port := `if [ -e ` + systemWebSysctl + ` ]; then p=$(sed -n 's/^# previous: //p' ` + systemWebSysctl + `); rm -f ` + systemWebSysctl +
		` && sysctl --system >/dev/null; [ -n "$p" ] && sysctl -w net.ipv4.ip_unprivileged_port_start="$p" >/dev/null; fi`
	del := []string{"userdel", systemUser}
	if removeHome {
		del = []string{"userdel", "--remove", systemUser}
	}
	var steps []install.Step
	for _, c := range []struct {
		desc string
		cmd  []string
		opt  bool
	}{
		{"Stop the " + systemUser + " account's services and its start at boot", []string{"sh", "-c", stop}, false},
		{"Remove its dashboard's low-port setting, if it has one (" + systemWebSysctl + ")", []string{"sh", "-c", port}, true},
		{"Remove its rules and its root helper: " + systemSudoersPrefix + systemUser + ", " + systemHelperRule + ", " + install.RootHelper,
			[]string{"rm", "-f", systemSudoersPrefix + systemUser, systemHelperRule, systemSetupRule, install.RootHelper, // and the copies of
				systemSudoersPrefix + systemUser + ".hamstack-bak", systemHelperRule + ".hamstack-bak"}, true}, // its own rules a re-run kept
		{map[bool]string{true: "Remove the account and its home " + systemHome + " (its settings, mailboxes and logs)", false: "Remove the account (its home " + systemHome + " is kept)"}[removeHome], del, false},
	} {
		argv, err := env.Priv(c.cmd...)
		if err != nil {
			return nil, err
		}
		steps = append(steps, install.Step{Desc: c.desc, Cmd: argv, Optional: c.opt})
	}
	if !removeHome { // kept: hand it to root, not to whichever account gets the freed uid next (Pat's settings are in it)
		argv, err := env.Priv("chown", "-R", "root:root", systemHome)
		if err != nil {
			return nil, err
		}
		steps = append(steps, install.Step{Desc: "Give the kept " + systemHome + " to root", Cmd: argv})
	}
	return steps, nil
}

func systemUninstall(a *asker, backup string, removeData, dry, yes bool) error {
	env := install.HostEnv()
	if !removeData && !yes && isTerminal() && stdinIsTerminal() {
		removeData = a.confirm("Also remove "+systemHome+", the station's settings, mailboxes and logs? (No keeps them.)", false)
	}
	if removeData && backup == "" && !yes && isTerminal() && stdinIsTerminal() &&
		a.confirm("Back up its settings and data to a folder first?", true) {
		backup = filepath.Join(os.Getenv("HOME"), "hamstack-system-backup")
		if dir, ok := a.line("Backup folder [" + backup + "]: "); ok && dir != "" {
			backup = dir
		}
	}
	steps, err := systemUninstallSteps(env, removeData)
	if err != nil {
		return err
	}
	if backup != "" {
		dir, err := filepath.Abs(backup)
		if err != nil {
			return err
		}
		b, err := systemBackupSteps(env, dir)
		if err != nil {
			return err
		}
		steps = append(b, steps...)
	}
	return install.Run(steps, install.Options{DryRun: dry, Yes: yes, Notice: "Taking out the system install (the " + systemUser + " service account).\n"})
}

// systemBackupSteps copy the service account's settings and data to dir, as root (its home is its own, 0700), from
// the same list a person's backup uses, then hand the copy to whoever asked. A shown cp, so Pat's config (with the
// Winlink password) is never opened by hamstack.
func systemBackupSteps(env install.Env, dir string) ([]install.Step, error) {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s already holds files: pick a new or empty folder for the backup", dir)
	}
	if within(resolved(dir), resolved(systemHome)) { // followed through links too
		return nil, fmt.Errorf("%s is inside %s, which the uninstall can remove: pick a folder elsewhere", dir, systemHome)
	}
	list := append([]string{".config/hamstack"}, backupPaths...)
	script := "set -e; mkdir -p -m 0700 " + shq(dir) + "; cd " + systemHome + "; for p in " + strings.Join(list, " ") +
		`; do if [ -e "$p" ]; then cp -a --parents "$p" ` + shq(dir) + `; fi; done`
	me, err := user.Current()
	if err != nil {
		return nil, err
	}
	cp, err := env.Priv("sh", "-c", script)
	if err != nil {
		return nil, err
	}
	chown, err := env.Priv("chown", "-R", me.Uid+":"+me.Gid, dir)
	if err != nil {
		return nil, err
	}
	return []install.Step{
		{Desc: "Back up the station's settings and data to " + dir + " (Pat's settings include the Winlink password: keep it private)", Cmd: cp},
		{Desc: "Make the copy yours", Cmd: chown},
	}, nil
}

// systemHelperRefresh puts this hamstack in place as a system install's root helper. The helper is a copy taken at
// setup and stays as it was when the account updates itself, so a program added later is refused until an admin
// refreshes it: "hamstack system helper", run by an admin with their own hamstack (updated first).
func systemHelperRefresh(env install.Env, dry, yes bool) error {
	if _, err := lookupUser(systemUser); err != nil {
		return fmt.Errorf("there is no system install here (no %s account)", systemUser)
	}
	// From the admin's own hamstack, never the account's: the account can write its copy, and this one runs as root.
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	if within(resolved(self), resolved(systemHome)) {
		return fmt.Errorf("run this with your own hamstack (for example ~/.local/bin/hamstack, updated first), not the %s account's: its copy is writable by that account, and the helper runs as root", systemUser)
	}
	argv, err := env.Priv("install", "-D", "-o", "root", "-g", "root", "-m", "0755", self, install.RootHelper)
	if err != nil {
		return err
	}
	return install.Run([]install.Step{{Desc: "Refresh the root helper from " + self, Cmd: argv}}, install.Options{DryRun: dry, Yes: yes})
}

// systemMoveSteps move this account's station into a system install: its own services stop (its files stay), the
// account is made as for setup, its settings and data are copied to the account (as root, so Pat's config, with the
// Winlink password, is copied and never opened), and the account adopts them: paths into the old home are rewritten,
// the programs this account had installed are installed again for it (theirs pointed at the old home), and its
// services are written and started.
// cfgDir is this account's hamstack settings folder (wherever XDG_CONFIG_HOME puts it); files are the other files its
// settings point at in its home (a custom Pat config, the dashboard's certificate), relative to that home, copied too
// so that the rewritten paths lead somewhere.
func systemMoveSteps(env install.Env, self, oldHome, cfgDir string, files, programs []string) ([]install.Step, error) {
	steps := []install.Step{{Desc: "Stop this account's station: remove its services (its settings and programs stay where they are)",
		Cmd: []string{self, "units", "remove"}}}
	acct, err := systemAccountSteps(env, self)
	if err != nil {
		return nil, err
	}
	steps = append(steps, acct...)
	list := slices.Clone(backupPaths)
	for _, f := range files {
		list = append(list, shq(f))
	}
	copyScript := "set -e; mkdir -p " + systemHome + "/.config/hamstack; cp -a " + shq(cfgDir) + "/. " + systemHome + "/.config/hamstack/; cd " + shq(oldHome) +
		"; for p in " + strings.Join(list, " ") +
		`; do if [ -e "$p" ]; then cp -a --parents "$p" ` + systemHome + `; fi; done; chown -R ` + systemUser + ":" + systemUser + " " + systemHome
	cp, err := env.Priv("sh", "-c", copyScript)
	if err != nil {
		return nil, err
	}
	steps = append(steps, install.Step{Desc: "Copy this account's station settings and data (hamstack's, Pat's, the programs') to " + systemHome, Cmd: cp})
	for _, c := range []struct {
		desc string
		args []string
	}{
		{"Let the account adopt them: paths into " + oldHome + " now point into " + systemHome, []string{"system", "adopt", oldHome}},
		// What the station needs first (an older hamstack kept no record of everything it installed), then the rest.
		{"Install, for the account, what its station needs", []string{"install", "--yes"}},
		{"Install, for the account, the other programs this account had installed: " + strings.Join(programs, " "), append([]string{"install", "--yes"}, programs...)},
		{"Write its services", []string{"units", "install"}},
		{"Start them", []string{"start"}},
		{"Start them at boot", []string{"enable"}},
	} {
		if len(c.args) > 2 && c.args[0] == "install" && len(programs) == 0 {
			continue
		}
		st, err := asAccount(env, c.desc, c.args...)
		if err != nil {
			return nil, err
		}
		steps = append(steps, st)
	}
	return steps, nil
}

// movedPrograms are the programs an account had hamstack install for it: its app folders and its install records.
func movedPrograms(home string) []string {
	seen := map[string]bool{}
	if entries, err := os.ReadDir(filepath.Join(home, ".local", "share", "hamstack", "apps")); err == nil {
		for _, e := range entries {
			if _, ok := catalog.ByName(e.Name()); ok && e.IsDir() {
				seen[e.Name()] = true
			}
		}
	}
	if changes, err := ledger.Load(home); err == nil {
		for _, c := range changes {
			if _, ok := catalog.ByName(c.For); ok && c.Kind == ledger.Files && c.Role == ledger.App {
				seen[c.For] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// rehome rewrites a config's paths into oldHome to point into newHome: each station's Pat config and the
// dashboard's own certificate and key. It returns what it changed.
func rehome(cfg *config.Config, oldHome, newHome string) []string {
	var changed []string
	move := func(p *string) {
		if rest, ok := strings.CutPrefix(*p, oldHome+"/"); ok {
			changed = append(changed, *p)
			*p = filepath.Join(newHome, rest)
		}
	}
	for i := range cfg.Stations {
		move(&cfg.Stations[i].PatConfig)
	}
	if cfg.Web != nil {
		move(&cfg.Web.Cert)
		move(&cfg.Web.Key)
	}
	return changed
}

// systemAdopt is "hamstack system adopt OLDHOME", run as the service account by a move: its config's paths into the
// old home now point into its own.
func systemAdopt(oldHome string) error {
	if u, err := user.Current(); err != nil || u.Username != systemUser {
		return fmt.Errorf("this is run as the %s account, by hamstack setup --system --move", systemUser)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	changed := rehome(&cfg, filepath.Clean(oldHome), home)
	if err := config.Save(cfg); err != nil {
		return err
	}
	fmt.Printf("rewrote %d paths from %s to %s\n", len(changed), oldHome, home)
	return nil
}

func systemMove(dry, yes bool) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	cfgDir, err := config.Dir()
	if err != nil || !fileExists(filepath.Join(cfgDir, "config.json")) {
		return fmt.Errorf("there is no hamstack station in this account to move: set the system install up instead (hamstack setup --system winlink)")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var files []string
	for _, f := range rehome(&cfg, home, systemHome) { // the files its paths point at, on a copy: adopt rewrites the real one
		files = append(files, strings.TrimPrefix(f, home+"/"))
	}
	progs := movedPrograms(home)
	steps, err := systemMoveSteps(install.HostEnv(), self, home, cfgDir, files, progs)
	if err != nil {
		return err
	}
	notice := "Moving this account's station into a system install, run by the " + systemUser + " service account.\n" +
		"  - This account's services stop; its settings and programs stay where they are (hamstack uninstall removes them later).\n" +
		"  - The station's settings, Pat's settings and mailboxes and the programs' settings are copied to the account.\n"
	if err := install.Run(steps, install.Options{DryRun: dry, Yes: yes, Notice: notice}); err != nil {
		return err
	}
	if !dry {
		fmt.Printf("\nThe station runs as %s. On this computer: sudo -u %s %s status\n", systemUser, systemUser, systemBin)
	}
	return nil
}
