package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"syscall"

	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/install"
)

// The root helper of a system install (docs/multi-user.md): the one command the hamstack service account may run as
// root, through sudo without a password, from a root-owned copy of hamstack (install.RootHelper). A sudo rule that
// allowed the package manager with any arguments would allow anything (apt and pacman take options that run
// commands), so the account asks for a fixed operation and the helper builds the command: it checks every package
// name, and passes nothing else through.

var pkgName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._-]{0,99}$`)

// helperPackages are the packages the helper installs on a family: what hamstack's plans can ask for, nothing else.
// A name pattern alone is not enough: dnf installs a local file for a name ending in .rpm, and apt removes a package
// for a name ending in "-".
func helperPackages(fam distro.Family) map[string]bool {
	ok := map[string]bool{}
	add := func(names ...string) {
		for _, n := range names {
			ok[n] = true
		}
	}
	for _, p := range catalog.All {
		add(p.Distro[string(fam)]...)
		if p.Source != nil {
			add(p.Source.Deps[string(fam)]...)
		}
	}
	add(install.KnownPackages(fam)...)
	// The dashboard's remote access (web.go, remote.go), the browser console, and the firewall helper's tools.
	add("tigervnc-standalone-server", "tigervnc", "tigervnc-server-minimal", "tigervnc-scraping-server", "tigervnc-server",
		"novnc", "icewm", "wayvnc", "xterm", "nftables", "python3", "python", "iproute2", "iproute")
	return ok
}

// rootHelperCommand is the command one helper request runs, or why it is refused.
func rootHelperCommand(fam distro.Family, args []string) ([][]string, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("usage: hamstack root-helper pkg-refresh | pkg-install PACKAGE... | web-port N")
	}
	switch args[0] {
	case "pkg-refresh":
		if len(args) != 1 {
			return nil, fmt.Errorf("pkg-refresh takes nothing more")
		}
		if fam == distro.Debian {
			return [][]string{{"apt-get", "update"}}, nil
		}
		return nil, nil
	case "pkg-install":
		names := args[1:]
		if len(names) == 0 {
			return nil, fmt.Errorf("pkg-install needs package names")
		}
		known := helperPackages(fam)
		for _, n := range names {
			if !pkgName.MatchString(n) || !known[n] {
				return nil, fmt.Errorf("%q is not a package hamstack installs", n)
			}
		}
		switch fam {
		case distro.Debian:
			return [][]string{append([]string{"apt-get", "install", "-y"}, names...)}, nil
		case distro.Fedora:
			return [][]string{append([]string{"dnf", "install", "-y"}, names...)}, nil
		case distro.Arch:
			return [][]string{append([]string{"pacman", "-S", "--needed", "--noconfirm", "--disable-download-timeout"}, names...)}, nil
		}
		return nil, fmt.Errorf("hamstack does not know this distribution's package manager")
	case "web-port":
		if len(args) != 2 {
			return nil, fmt.Errorf("web-port takes one port")
		}
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("web-port is a port from 1 to 65535")
		}
		v := strconv.Itoa(n)
		conf := "# Written by hamstack: lets its web dashboard (a user service) listen on port " + v + ".\nnet.ipv4.ip_unprivileged_port_start = " + v + "\n"
		// The value before is kept in the file, the first time only, so taking the system install out puts it back.
		keep := `[ -e ` + systemWebSysctl + ` ] && p=$(sed -n 's/^# previous: //p' ` + systemWebSysctl + `); [ -n "$p" ] || p=$(cat /proc/sys/net/ipv4/ip_unprivileged_port_start); `
		return [][]string{
			{"sh", "-c", keep + "printf '%s# previous: %s\\n' " + shq(conf) + ` "$p" > ` + systemWebSysctl},
			{"sysctl", "-w", "net.ipv4.ip_unprivileged_port_start=" + v},
		}, nil
	}
	return nil, fmt.Errorf("unknown request %q", args[0])
}

func cmdRootHelper(args []string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("the root helper runs as root, through sudo, for a system install's service account")
	}
	cmds, err := rootHelperCommand(distro.Detect().Family, args)
	if err != nil {
		return err
	}
	for _, c := range cmds {
		bin, err := systemProgram(c[0])
		if err != nil {
			return err
		}
		cmd := exec.Command(bin, c[1:]...)
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "DEBIAN_FRONTEND=noninteractive"} // nothing from the caller
		cmd.Dir = "/"                                                                                              // not the caller's folder
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", c[0], err)
		}
	}
	return nil
}

// systemWebSysctl is the system install's own file for the dashboard's low port, so uninstalling it takes out only
// its own (a person's install writes 60-hamstack-web.conf).
const systemWebSysctl = "/etc/sysctl.d/60-hamstack-system-web.conf"

// systemProgram is a program from the system's own folders, owned by root: never one found on the caller's PATH.
func systemProgram(name string) (string, error) {
	for _, dir := range []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"} {
		p := dir + "/" + name
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid == 0 && fi.Mode().Perm()&0o022 == 0 {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("%s is not installed in the system's own folders", name)
}
