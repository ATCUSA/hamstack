package main

import (
	"bytes"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/activity"
	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/install"
	"github.com/ATCUSA/hamstack/internal/profile"
	"github.com/ATCUSA/hamstack/internal/web"
)

// setupArgs reads the dashboard's guided setup (r.Value, form-encoded: radio, activities, modem, programs, call,
// grid), checks every value, and returns the hamstack setup command it stands for, what it installs, and a summary.
func setupArgs(value string) (args, names []string, summary string, err error) {
	q, err := url.ParseQuery(value)
	if err != nil {
		return nil, nil, "", fmt.Errorf("invalid setup request")
	}
	radio := q.Get("radio")
	var prof *profile.Profile
	if radio != "" {
		profs, err := profile.All(userProfileDir())
		if err != nil {
			return nil, nil, "", err
		}
		if prof = findProfile(profs, radio); prof == nil {
			return nil, nil, "", fmt.Errorf("unknown radio %q", radio)
		}
		// Setup sets up one radio: with more already, it keeps them as they are, so it must not promise this one.
		if n := len(loadCfg().Rigs); n > 1 {
			return nil, nil, "", fmt.Errorf("this station already has %d radios, which setup leaves as they are: change them on the Rigs tab (or Radios), or choose No radio here", n)
		}
	}
	acts := strings.Split(q.Get("activities"), ",")
	plan, err := activity.Resolve(acts, radio != "", q.Get("modem"))
	if err != nil {
		return nil, nil, "", err
	}
	if prof != nil && config.IsHFModem(plan.Modem) && !prof.HasCAT() { // setup would put Direwolf in its place (reconcileModem)
		return nil, nil, "", fmt.Errorf("%s has no CAT control, and %s is keyed through CAT: choose VHF/UHF packet (Direwolf) for this radio, or a radio with CAT for HF", prof.Name, plan.Modem)
	}
	programs := plan.Programs
	if q.Has("programs") {
		if programs, err = splitNames(q.Get("programs")); err != nil {
			return nil, nil, "", err
		}
	}
	call := config.NormalizeCallsign(q.Get("call"))
	needCall := plan.Pat || plan.Modem != ""
	switch {
	case call == "" && needCall:
		return nil, nil, "", fmt.Errorf("a callsign is needed: Winlink and the modems identify the station with it")
	case call != "" && !config.ValidCallsign(call):
		return nil, nil, "", fmt.Errorf("%q does not look like a callsign", call)
	}
	grid := strings.TrimSpace(q.Get("grid"))
	if grid != "" && !config.ValidGrid(grid) {
		return nil, nil, "", fmt.Errorf("%q is not a grid square (like FN31pr)", grid)
	}

	progArg := strings.Join(programs, ",")
	if progArg == "" {
		progArg = "none" // every program unticked: not the activities' own
	}
	args = []string{"setup", "--activities", strings.Join(slices.DeleteFunc(acts, func(s string) bool { return strings.TrimSpace(s) == "" }), ","),
		"--programs", progArg, "--yes", "--skip-groups"}
	if radio == "" {
		args = append(args, "--no-radio")
	} else {
		args = append(args, "--radio", radio)
	}
	if m := q.Get("modem"); m != "" {
		args = append(args, "--winlink-modem", m)
	}
	if call != "" {
		args = append(args, "--callsign", call)
	}
	if grid != "" {
		args = append(args, "--grid", grid)
	}

	if plan.Rig {
		names = append(names, install.Hamlib)
	}
	if plan.Modem != "" {
		names = append(names, plan.Modem)
	}
	if plan.Pat {
		names = append(names, config.Pat)
	}
	for _, p := range programs {
		if !slices.Contains(names, p) {
			names = append(names, p)
		}
	}
	names, _ = catalog.Closure(names)

	var b strings.Builder
	if radio == "" {
		b.WriteString("Radio: none\n")
	} else {
		fmt.Fprintf(&b, "Radio: %s\n", radio)
	}
	if plan.Modem != "" {
		fmt.Fprintf(&b, "Its modem: %s\n", plan.Modem)
	}
	if plan.Pat {
		b.WriteString("Winlink: Pat\n")
	}
	if call != "" {
		fmt.Fprintf(&b, "Station: %s\n", call)
	}
	for _, n := range plan.Notes {
		fmt.Fprintf(&b, "Note: %s\n", n)
	}
	return args, names, b.String(), nil
}

// setupJob shows (setup.plan) or starts (setup.run) the dashboard's guided setup: the same hamstack setup the
// terminal runs, as a job, with the administrator password when installing needs one.
func setupJob(r web.ManagementRequest) (any, error) {
	args, names, summary, err := setupArgs(r.Value)
	if err != nil {
		return nil, err
	}
	steps, notice, err := buildInstallStepsSrc(names, false, nil)
	if err != nil {
		return nil, err
	}
	if r.Action == "setup.plan" {
		var buf bytes.Buffer
		buf.WriteString(summary)
		if len(steps) == 0 {
			buf.WriteString("\nEvery program it needs is installed.\n")
		} else {
			buf.WriteString("\nTo install:\n")
			if err := install.Run(steps, install.Options{DryRun: true, Yes: true, Out: &buf, In: strings.NewReader(""), Notice: notice}); err != nil {
				return nil, err
			}
		}
		return buf.String(), nil
	}
	if !r.Confirm {
		return nil, fmt.Errorf("review the setup and confirm")
	}
	spec := jobSpec{Title: "Guided setup", Kind: "install", Cmds: [][]string{args}, Cancelable: true}
	if sudo := needsSudo(steps); len(sudo) > 0 && !sudoPasswordless() {
		if r.Secret == "" {
			return nil, needSudo("The setup installs programs, which needs administrator rights (sudo) for the system packages they use.", sudo, "hamstack "+strings.Join(args, " "))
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
