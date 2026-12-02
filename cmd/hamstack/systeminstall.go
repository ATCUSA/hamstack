package main

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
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

// nologin is the distribution's shell that refuses a login.
func nologin() string {
	for _, p := range []string{"/usr/sbin/nologin", "/usr/bin/nologin", "/sbin/nologin"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "/usr/sbin/nologin"
}

// otherHamstacks are the accounts, other than root and those in allow, with hamstack services running: they hold
// the radios and ports a system install needs. It reads each process's cgroup (a systemd unit named hamstack-...) and
// its owner, which anyone may read, unlike another account's program path. procDir is /proc (a test gives its own).
func otherHamstacks(procDir string, self int, allow ...string) []string {
	entries, _ := os.ReadDir(procDir)
	var out []string
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		cg, err := os.ReadFile(filepath.Join(procDir, e.Name(), "cgroup"))
		if err != nil || !strings.Contains(string(cg), "/hamstack-") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(procDir, e.Name(), "status"))
		if err != nil {
			continue
		}
		uid := ""
		for _, l := range strings.Split(string(b), "\n") {
			if f := strings.Fields(l); len(f) > 1 && f[0] == "Uid:" {
				uid = f[1]
			}
		}
		name := uid
		if u, err := user.LookupId(uid); err == nil {
			name = u.Username
		}
		if uid == "0" || slices.Contains(allow, name) || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// systemSetupSteps make the service account and run the ordinary setup as it. setupArgs go to "hamstack setup".
func systemSetupSteps(env install.Env, self string, setupArgs []string) ([]install.Step, error) {
	priv := func(desc string, cmd ...string) (install.Step, error) {
		argv, err := env.Priv(cmd...)
		return install.Step{Desc: desc, Cmd: argv}, err
	}
	var steps []install.Step
	steps = append(steps, install.Step{Desc: "Check that no other account runs hamstack (its services would hold the radios)", Do: func() error {
		if others := otherHamstacks("/proc", os.Getpid(), systemUser); len(others) > 0 {
			return fmt.Errorf("hamstack is running for %s: stop it there first (as that account: hamstack stop; hamstack linger off), then run this again", strings.Join(others, ", "))
		}
		return nil
	}})
	serial := groups.SerialGroupName(env.Distro.Family, "")
	grp := serial + ",audio"
	if _, err := user.Lookup(systemUser); err != nil {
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
	if rule, err := systemRule(systemUser, env.Distro.Family); err == nil {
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
	script := `u=$(id -u ` + systemUser + `); for i in $(seq 30); do systemctl is-active -q user@$u.service && break; sleep 1; done; ` +
		`exec runuser --pty -u ` + systemUser + ` -- env HOME=` + systemHome + ` XDG_RUNTIME_DIR=/run/user/$u DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$u/bus ` +
		systemBin + ` setup "$@"`
	run, err := priv("Set the station up as the "+systemUser+" account (the usual guided setup)", append([]string{"sh", "-c", script, "sh"}, setupArgs...)...)
	if err != nil {
		return nil, err
	}
	steps = append(steps, run)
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
	if _, err := user.Lookup(systemUser); err != nil {
		return nil, fmt.Errorf("there is no system install here (no %s account)", systemUser)
	}
	stop := `u=$(id -u ` + systemUser + `); loginctl disable-linger ` + systemUser + `; systemctl stop user@$u.service 2>/dev/null || true`
	// Its dashboard's low port, if it had one: its own file, then the system's settings as they are without it.
	port := `if [ -e ` + systemWebSysctl + ` ]; then rm -f ` + systemWebSysctl + ` && sysctl --system >/dev/null; fi`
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
			[]string{"rm", "-f", systemSudoersPrefix + systemUser, systemHelperRule, systemSetupRule, install.RootHelper}, true},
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
	if strings.HasPrefix(dir+"/", systemHome+"/") {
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
