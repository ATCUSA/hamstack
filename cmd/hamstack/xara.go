package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ATCUSA/hamstack/internal/audio"
	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/profile"
	"github.com/ATCUSA/hamstack/internal/versions"
)

// xara is a VARA-compatible HF and FM modem for Linux (MIT licence), from github.com/anelson/xara. No distribution
// packages it and its releases are source only: hamstack install xara builds it with the distribution's own Rust.
// A xara built some other way (on PATH or in ~/.local/bin) is used just the same.
const xaraWhere = "xara is not installed: run hamstack install xara (it builds xara from https://github.com/anelson/xara " +
	"with your distribution's Rust, 1.85 or newer)"

// xaraArgv is the command line of one rig's xara. It keys the radio through this rig's rigctld, listens for Pat on
// localhost only, and starts at 2300 Hz, which Pat's VARA connection changes with BW500 or BW2300 as it wants. KISS
// is left off (Pat does not use it). Its web page and the speeds of a registered copy of VARA are only turned on by
// the rig's settings (xara-gui, xara-registered).
func xaraArgv(rig config.Rig, callsign, in, out string) []string {
	command, _ := config.XaraPorts(rig)
	argv := []string{"xara"}
	if callsign != "" {
		argv = append(argv, "--call", callsign)
	}
	argv = append(argv,
		"--hf", "2300",
		"--audio", "alsa", "--capture", in, "--playback", out,
		"--radio", "--ptt", "rigctld:127.0.0.1:"+strconv.Itoa(rig.RigPort),
		"--addr", "127.0.0.1", "--port", strconv.Itoa(command),
		"--kiss-port", "off")
	if strings.Contains(out, "CARD=Loopback") {
		// The kernel's loopback card (a simulated radio): at xara's 40 ms default its playback ran dry about ten
		// times a second in the Pop!_OS VM; 200 ms gave none. A real sound card keeps xara's default.
		argv = append(argv, "--tx-buffer-ms", "200")
	}
	if rig.XaraScreenOn() {
		// localhost (xara's default address) and view-only (no --ui-control): the dashboard shows it behind its login.
		argv = append(argv, "--ui-port", strconv.Itoa(config.XaraGUIPort(rig)))
	}
	if rig.XaraRegistered {
		argv = append(argv, "--registered")
	}
	if rig.XaraMonitorOn() {
		argv = append(argv, "--monitor")
	}
	return argv
}

func runXara(cfg config.Config, rig config.Rig, prof profile.Profile) error {
	path, err := versions.Which("xara")
	if err != nil {
		fmt.Fprintln(os.Stderr, "hamstack: "+xaraWhere)
		os.Exit(exitRadioMissing)
	}
	st, _ := cfg.ActiveStation()
	if st.Callsign == "" {
		return fmt.Errorf("xara needs your callsign: set up a station first (hamstack station add)")
	}
	if rig.XaraMonitorOn() {
		// Not every xara has --monitor: anelson's ships the monitor as its own program, xara-monitor, and a xara
		// given an option it does not know does not start. The modem matters more than the monitor.
		if help, _ := exec.Command(path, "--help").CombinedOutput(); !strings.Contains(string(help), "--monitor") {
			fmt.Fprintf(os.Stderr, "hamstack: rig %s: this xara has no --monitor (its monitor is the separate xara-monitor, which hamstack does not run yet): starting it without\n", rig.ID)
			rig.XaraMonitor = config.Set(false)
		}
	}
	snap, _ := scanDevices()
	in, out := modemAudio(rig, prof, snap)
	if in == "" && prof.Audio.Null {
		// ALSA's null device would do, but it has no clock: the modem reads silence as fast as it can (xara used a
		// whole processor in the Pop!_OS VM). Exit as a missing radio, so systemd does not restart it in a loop.
		fmt.Fprintf(os.Stderr, "hamstack: rig %s is the \"No radio\" profile, which has no sound card, and xara needs one: choose the radio (hamstack rig set %s profile ID), or, to test, a profile with a sound card on the kernel's loopback card (docs/radios-and-sites.md, A simulated radio)\n", rig.ID, rig.ID)
		os.Exit(exitRadioMissing)
	}
	if in == "" {
		return fmt.Errorf("rig %s has no sound card for xara: set the radio's sound card (hamstack rig set %s audio CARD)", rig.ID, rig.ID)
	}
	if err := waitPort(rig.RigPort, 15*time.Second); err != nil {
		return fmt.Errorf("rig %s: rig control is not running: %w", rig.ID, err)
	}
	if holders := audio.WaitFree(out, 8*time.Second); len(holders) > 0 {
		fmt.Fprintf(os.Stderr, "hamstack: rig %s: the sound card %s is in use by %s: xara may not be able to open it\n", rig.ID, out, strings.Join(holders, ", "))
	}
	argv := xaraArgv(rig, st.Callsign, in, out)
	command, _ := config.XaraPorts(rig)
	fmt.Fprintf(os.Stderr, "hamstack: rig %s: xara on port %d (audio in %s, out %s)\n", rig.ID, command, in, out)
	return superviseModem(rig, "xara", path, argv)
}
