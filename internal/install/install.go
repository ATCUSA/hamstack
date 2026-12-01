package install

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/ledger"
)

// Step is one action in an install plan: either a command to run, or a Go function.
type Step struct {
	Desc string
	Cmd  []string     // command to run (with sudo already prefixed if needed)
	Do   func() error // alternative to Cmd
	Dir  string       // working directory for Cmd; "" for the current one
	Env  []string     // extra environment for Cmd
	// Cleanup, if set, runs once every step is done or one has failed, provided this step was started:
	// a download step removes its temporary build folder here, so a failed build leaves nothing behind.
	Cleanup func()
	// Optional steps only warn when they fail: an uninstall goes on to undo the rest.
	Optional bool
	// Pkgs are the distribution packages a Cmd step installs. Run notes which of them (and of what they pull
	// in) were not installed before, under Role and For, so the uninstaller can remove exactly those.
	Pkgs []string
	Role string // ledger.App or ledger.Support ("" is Support)
	For  string // the program or feature the step is for
	// Track, if set, is called just before the step runs and returns what to call once it has succeeded, which
	// gives the changes to record. Looking first is what tells a change from something that was already so.
	Track func() func() []ledger.Change
	// Refresh marks a package-list refresh (apt-get update): one per plan is enough, so Run drops the later ones.
	Refresh bool
}

// Display is the one-line form shown to the user.
func (s Step) Display() string {
	if len(s.Cmd) > 0 {
		return "$ " + strings.Join(s.Cmd, " ")
	}
	return s.Desc
}

// Options controls Run.
type Options struct {
	Notice string // shown before the plan, for disclaimers
	DryRun bool
	Yes    bool      // do not ask for confirmation
	In     io.Reader // confirmation input; os.Stdin if nil
	Out    io.Writer // os.Stdout if nil
}

// Run shows the steps, asks for confirmation (unless Yes or DryRun), then runs them in order.
func Run(steps []Step, o Options) error {
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.In == nil {
		o.In = os.Stdin
	}
	steps = oneRefresh(steps)
	if len(steps) == 0 {
		fmt.Fprintln(o.Out, "Nothing to install.")
		return nil
	}
	if o.Notice != "" {
		fmt.Fprintln(o.Out, o.Notice)
	}
	fmt.Fprintln(o.Out, "Plan:")
	for i, s := range steps {
		fmt.Fprintf(o.Out, "  %d. %s\n", i+1, s.Desc)
		if len(s.Cmd) > 0 {
			fmt.Fprintf(o.Out, "     %s\n", s.Display())
		}
	}
	if o.DryRun {
		fmt.Fprintln(o.Out, "\n(dry run: nothing was changed)")
		return nil
	}
	if !o.Yes && !Confirm(o.In, o.Out, "\nRun these steps?", false) {
		return fmt.Errorf("cancelled")
	}
	var cleanups []func()
	finished := 0
	defer func() {
		for _, c := range slices.Backward(cleanups) {
			c()
		}
	}()
	for i, s := range steps {
		fmt.Fprintf(o.Out, "\n[%d/%d] %s\n", i+1, len(steps), s.Desc)
		if s.Cleanup != nil {
			cleanups = append(cleanups, s.Cleanup)
		}
		var err error
		done := track(s)
		switch {
		case s.Do != nil:
			err = s.Do()
		case len(s.Cmd) > 0:
			cmd := exec.Command(s.Cmd[0], s.Cmd[1:]...)
			cmd.Dir = s.Dir
			cmd.Env = stepEnv(s.Env)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, o.Out, os.Stderr
			err = withPassword(cmd, s.Cmd, cmd.Run)
		}
		if err != nil && s.Optional {
			fmt.Fprintf(o.Out, "  could not do this (%v); carrying on\n", err)
			continue
		}
		if err == nil {
			finished++
		}
		if err != nil {
			return fmt.Errorf("step %d (%s) failed: %w%s", i+1, s.Desc, err, afterFailure(finished, i, len(steps)))
		}
		if err := done(); err != nil {
			fmt.Fprintf(o.Out, "  note: could not record this change for 'hamstack uninstall': %v\n", err)
		}
	}
	return nil
}

// afterFailure tells someone whose plan stopped at step i (0-based) what it left: how many earlier steps finished
// (optional ones that failed do not count; temporary build folders are removed either way) and which never ran.
func afterFailure(finished, i, n int) string {
	msg := ""
	switch finished {
	case 0:
	case 1:
		msg += "\n  1 earlier step finished: what it installed stays (temporary build files are removed)"
	default:
		msg += fmt.Sprintf("\n  %d earlier steps finished: what they installed stays (temporary build files are removed)", finished)
	}
	switch {
	case n-i-1 == 1:
		msg += fmt.Sprintf("\n  step %d did not run", n)
	case n-i-1 > 1:
		msg += fmt.Sprintf("\n  steps %d-%d did not run", i+2, n)
	}
	return msg + "\n  fix what the output above says, then run it again"
}

// oneRefresh keeps the first package-list refresh of a plan and drops the rest: each program's package step
// carries its own, and installing three programs should not update the lists three times.
func oneRefresh(steps []Step) []Step {
	out := make([]Step, 0, len(steps))
	seen := false
	for _, s := range steps {
		if s.Refresh && seen {
			continue
		}
		seen = seen || s.Refresh
		out = append(out, s)
	}
	return out
}

// Confirm asks a yes/no question. An empty answer returns def.
func Confirm(in io.Reader, out io.Writer, question string, def bool) bool {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Fprintf(out, "%s %s ", question, hint)
	// Reuse a caller's buffered reader: a new one per question would swallow piped input.
	r, ok := in.(*bufio.Reader)
	if !ok {
		r = bufio.NewReader(in)
	}
	line, _ := r.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	case "n", "no":
		return false
	}
	return def
}

// withPassword runs run, first pointing cmd at the system's sudo and its input at the password when argv is a
// command priv built with the password (sudo.go).
func withPassword(cmd *exec.Cmd, argv []string, run func() error) error {
	if !usesPassword(argv) {
		return run()
	}
	path, err := TrustedSudo()
	if err != nil {
		return err
	}
	in, err := passwordInput()
	if err != nil {
		return err
	}
	defer in.Close()
	cmd.Path, cmd.Err, cmd.Stdin = path, nil, in
	return run()
}
