package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/install"
	"github.com/ATCUSA/hamstack/internal/ledger"
	"github.com/ATCUSA/hamstack/internal/units"
	"github.com/ATCUSA/hamstack/internal/web"
)

// Demo mode: two rigs on a simulated radio (hamlib's dummy rig), wired to each other through the kernel's ALSA
// loopback card, so a modem pair can be tried with no radio and nothing transmitted. One substream per end, so each
// end has exactly one partner.
const (
	demoProfile     = "simradio"
	demoFeature     = "demo"
	demoModulesFile = "/etc/modules-load.d/hamstack-demo.conf"
	demoOptionsFile = "/etc/modprobe.d/hamstack-demo.conf"
	demoUsage       = "usage: hamstack demo [status] | demo on --modem xara|ardopcf|mercury|data2g|direwolf [--dry-run] [--yes] | demo off [--yes]"
)

var demoRigs = []string{"sim-a", "sim-b"}

// demoModems are the modems demo mode offers: those that use a sound card. Alphabetical; none is preselected.
var demoModems = []string{config.Ardopcf, config.Data2G, config.Direwolf, config.Mercury, config.Xara}

// demoFacts is what demo mode looks at on the computer; a variable so a test can supply it.
var demoFacts = func() (inContainer, haveModule, loaded bool, substreams string) {
	inContainer = exec.Command("systemd-detect-virt", "-q", "-c").Run() == nil
	haveModule = exec.Command("modinfo", "-n", "snd-aloop").Run() == nil
	b, err := os.ReadFile("/sys/module/snd_aloop/parameters/pcm_substreams")
	loaded = err == nil
	substreams, _, _ = strings.Cut(strings.TrimSpace(string(b)), ",")
	return
}

// demoOnSteps checks that demo mode can be turned on, before anything is written, and plans it.
func demoOnSteps(cfg config.Config, env install.Env, modem string) (steps []install.Step, notice string, notes []string, err error) {
	if !slices.Contains(demoModems, modem) {
		return nil, "", nil, fmt.Errorf("choose the modem for the two simulated radios: one of %s (hamstack demo on --modem MODEM)", strings.Join(demoModems, ", "))
	}
	if st, ok := cfg.ActiveStation(); !ok || st.Callsign == "" {
		return nil, "", nil, fmt.Errorf("demo mode needs a station (the modems identify with its callsign): hamstack station add ID --callsign CALL")
	}
	for _, id := range demoRigs {
		// A demo rig left by a turn-on that failed half way is picked up again; a rig of your own by that name is not.
		if r, ok := cfg.RigByIDValue(id); ok && !isDemoRig(r) {
			return nil, "", nil, fmt.Errorf("you have a rig called %s, which demo mode would use: rename or remove it first", id)
		}
	}
	if env.Helper != "" {
		return nil, "", nil, fmt.Errorf("demo mode is not available on a system install: it loads a kernel module, which the service account may not do")
	}
	inContainer, haveModule, loaded, substreams := demoFacts()
	switch {
	case inContainer: // even with the host's module visible: its boot files would be the container's, not the kernel's
		return nil, "", nil, fmt.Errorf("demo mode needs the kernel's loopback sound card (snd-aloop), and a container cannot load kernel modules: use a VM or a computer")
	case !loaded && !haveModule:
		return nil, "", nil, fmt.Errorf("this kernel has no loopback sound card module (snd-aloop), which demo mode needs")
	case loaded && substreams != "1":
		notes = append(notes, "The loopback card is already loaded with "+substreams+" substreams per device, not 1: two programs on one end may not pair with the other end. Unloading it (sudo modprobe -r snd-aloop) and turning demo mode on again loads it with 1.")
	}
	steps, notice, err = buildInstallStepsSrc([]string{"hamlib", modem}, false, nil)
	if err != nil {
		return nil, "", nil, err
	}
	if !loaded {
		cmd, err := env.Priv("modprobe", "snd-aloop", "pcm_substreams=1")
		if err != nil {
			return nil, "", nil, err
		}
		steps = append(steps, install.Step{Desc: "Load the kernel's loopback sound card (snd-aloop)", Cmd: cmd, Track: func() func() []ledger.Change {
			if _, _, loadedNow, _ := demoFacts(); loadedNow { // loaded by something else since the plan: not demo mode's
				return func() []ledger.Change { return nil }
			}
			return func() []ledger.Change {
				return []ledger.Change{{Kind: ledger.Modules, Role: ledger.Support, For: demoFeature, Names: []string{"snd-aloop"}}}
			}
		}})
	}
	for _, f := range []struct{ path, desc, text string }{
		{demoModulesFile, "Load it at every boot", "snd-aloop\n"},
		{demoOptionsFile, "With one substream per end", "options snd-aloop pcm_substreams=1\n"},
	} {
		if _, err := os.Stat(f.path); err == nil {
			continue
		}
		s, err := install.RootFileStepFor(env, ledger.Support, demoFeature, f.desc+" ("+f.path+")", f.path, f.text)
		if err != nil {
			return nil, "", nil, err
		}
		steps = append(steps, s)
	}
	steps = append(steps, install.Step{Desc: fmt.Sprintf("Add rigs %s and %s (%s on the simulated radio, one on each end of the loopback card) and start them", demoRigs[0], demoRigs[1], modem), Do: func() error {
		return addDemoRigs(modem)
	}})
	return steps, notice, notes, nil
}

func addDemoRigs(modem string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	before := cloneConfig(cfg)
	a := &asker{in: bufio.NewReader(strings.NewReader("")), out: os.Stdout}
	for i, id := range demoRigs {
		if r, ok := cfg.RigByID(id); ok && isDemoRig(*r) {
			r.Modem = modem // there from an earlier try: set it to this modem and go on
			continue
		}
		sp := rigSpec{ID: id, Name: "Demo " + strings.ToUpper(id[len(id)-1:]), Profile: demoProfile, Modem: modem, Audio: fmt.Sprintf("plughw:CARD=Loopback,DEV=%d", i)}
		if _, err := addRigNamed(a, &cfg, sp); err != nil {
			return err
		}
	}
	cfg.SyncSite()
	if err := config.Save(cfg); err != nil {
		return err
	}
	note, err := applyUnits(before)
	if err != nil {
		return err
	}
	if note != "" { // no service files yet (a first run): write them, so the demo rigs can start
		if err := cmdUnits([]string{"install"}); err != nil {
			return err
		}
	}
	return cmdControl("start", demoServices(cfg))
}

func demoServices(cfg config.Config) []string {
	var out []string
	for _, s := range units.ServicesFor(cfg) {
		if slices.Contains(demoRigs, s.Rig) {
			out = append(out, s.Name())
		}
	}
	return out
}

// isDemoRig says a rig is one demo mode made: its name and its radio and sound card are demo mode's, so a rig of
// your own that happens to be called sim-a is never removed.
func isDemoRig(r config.Rig) bool {
	return slices.Contains(demoRigs, r.ID) && r.Profile == demoProfile && strings.Contains(r.Audio, "CARD=Loopback")
}

// demoOffSteps removes the demo rigs and undoes what demo mode did to the system: only what the ledger says it did
// (a loopback card loaded some other way stays).
func demoOffSteps(cfg config.Config, env install.Env, home string) ([]install.Step, error) {
	var steps []install.Step
	var ids []string
	for _, id := range demoRigs {
		if r, ok := cfg.RigByIDValue(id); ok && isDemoRig(r) {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		steps = append(steps, install.Step{Desc: "Stop and remove rigs " + strings.Join(ids, " and "), Do: func() error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			before := cloneConfig(cfg)
			for _, id := range ids {
				if r, ok := cfg.RigByIDValue(id); !ok || !isDemoRig(r) {
					continue // changed since the plan: no longer demo mode's to remove
				}
				if err := cfg.RemoveRig(id); err != nil {
					return err
				}
			}
			if err := config.Save(cfg); err != nil {
				return err
			}
			note, err := applyUnits(before)
			if note != "" {
				fmt.Println(note)
			}
			return err
		}})
	}
	changes, err := ledger.Load(home)
	if err != nil {
		return nil, fmt.Errorf("cannot read hamstack's record of changes (%s), so demo mode's files cannot be removed safely: %w", ledger.Path(home), err)
	}
	for _, c := range changes {
		if c.For != demoFeature {
			continue
		}
		var cmd []string
		var desc string
		switch c.Kind {
		case ledger.RootFile:
			desc, cmd = "Remove "+c.Path, []string{"rm", "-f", c.Path}
		case ledger.Modules:
			desc, cmd = "Unload the loopback sound card", append([]string{"modprobe", "-r"}, c.Names...)
		default:
			continue
		}
		argv, err := env.Priv(cmd...)
		if err != nil {
			return nil, err
		}
		steps = append(steps, install.Step{Desc: desc, Cmd: argv})
	}
	if len(steps) > 0 {
		steps = append(steps, install.Step{Desc: "Forget demo mode's records", Do: func() error {
			return ledger.Drop(home, func(c ledger.Change) bool { return c.For == demoFeature })
		}})
	}
	return steps, nil
}

func cmdDemo(args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	var modem string
	dry, yes := false, false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--modem":
			if i+1 >= len(args) {
				return fmt.Errorf("--modem needs a value\n%s", demoUsage)
			}
			i++
			modem = strings.ToLower(args[i])
		case "--dry-run":
			dry = true
		case "--yes", "-y":
			yes = true
		default:
			return fmt.Errorf("unknown option %s\n%s", args[i], demoUsage)
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	env := install.HostEnv()
	switch sub {
	case "status":
		var on []string
		for _, id := range demoRigs {
			if r, ok := cfg.RigByIDValue(id); ok && isDemoRig(r) {
				on = append(on, id+" ("+orDash(r.Modem)+")")
			}
		}
		if len(on) == 0 {
			fmt.Println("Demo mode is off. To try a modem pair with no radio: hamstack demo on --modem " + strings.Join(demoModems, "|"))
			return nil
		}
		fmt.Println("Demo mode is on: rigs " + strings.Join(on, ", ") + ", wired together through the loopback card. Off: hamstack demo off")
		return nil
	case "on":
		steps, notice, notes, err := demoOnSteps(cfg, env, modem)
		if err != nil {
			return err
		}
		for _, n := range notes {
			fmt.Println("Note:", n)
		}
		if err := install.Run(steps, install.Options{DryRun: dry, Yes: yes, Notice: notice}); err != nil {
			return err
		}
		if !dry {
			fmt.Printf("\nDemo mode is on: %s and %s are two stations on one simulated band. Point a client at each modem's port (hamstack rigs), or open them in the dashboard. Nothing is transmitted.\n", demoRigs[0], demoRigs[1])
		}
		return nil
	case "off":
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		steps, err := demoOffSteps(cfg, env, home)
		if err != nil {
			return err
		}
		if len(steps) == 0 {
			fmt.Println("Demo mode is off already.")
			return nil
		}
		return install.Run(steps, install.Options{DryRun: dry, Yes: yes})
	}
	return fmt.Errorf("%s", demoUsage)
}

// demoJob is the dashboard's demo mode: demo.plan shows what turning it on does, demo.run starts hamstack demo on as
// a job (with the administrator password when loading the module needs it), demo.off shows and then runs demo off.
func demoJob(r web.ManagementRequest) (any, error) {
	cfg := loadCfg()
	env := install.HostEnv()
	var steps []install.Step
	var notice string
	var notes []string
	args := []string{"demo", "off", "--yes"}
	title := "Demo mode off"
	if r.Action == "demo.off" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		if steps, err = demoOffSteps(cfg, env, home); err != nil {
			return nil, err
		}
		if len(steps) == 0 {
			return nil, fmt.Errorf("demo mode is off already")
		}
	} else {
		var err error
		if steps, notice, notes, err = demoOnSteps(cfg, env, r.Value); err != nil {
			return nil, err
		}
		args, title = []string{"demo", "on", "--modem", r.Value, "--yes"}, "Demo mode on"
	}
	var buf bytes.Buffer
	for _, n := range notes {
		buf.WriteString("Note: " + n + "\n")
	}
	if err := install.Run(steps, install.Options{DryRun: true, Yes: true, Out: &buf, In: strings.NewReader(""), Notice: notice}); err != nil {
		return nil, err
	}
	plan := buf.String()
	if r.Action == "demo.plan" || (r.Action == "demo.off" && !r.Confirm) {
		return plan, nil
	}
	if !r.Confirm {
		return nil, fmt.Errorf("review the plan and confirm")
	}
	// The page sends back the plan it showed: if the computer changed since (the module loaded or unloaded, a file
	// written), the job would run steps no one saw.
	if r.Extra != plan {
		return nil, fmt.Errorf("the plan changed since it was shown: review it again")
	}
	spec := jobSpec{Title: title, Kind: "install", Cmds: [][]string{args}, Cancelable: true}
	if sudo := needsSudo(steps); len(sudo) > 0 && !sudoPasswordless() {
		if r.Secret == "" {
			return nil, needSudo("Demo mode loads (or unloads) the kernel's loopback sound card and writes its two settings files, which needs administrator rights (sudo).", sudo, "hamstack "+strings.Join(args, " "))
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

// demoState is the dashboard's view of demo mode: the modem the demo rigs run, "" when it is off.
func demoState(cfg config.Config) string {
	for _, id := range demoRigs {
		if r, ok := cfg.RigByIDValue(id); ok && isDemoRig(r) {
			return orDash(r.Modem)
		}
	}
	return ""
}
