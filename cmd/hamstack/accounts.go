package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/web"
	"github.com/charmbracelet/x/term"
)

const userUsage = `usage:
  hamstack dashboard user list                         the dashboard's accounts and their levels
  hamstack dashboard user add NAME [--level LEVEL] [--stdin]
                                               a new account (member by default; the password is asked, or one line with --stdin)
  hamstack dashboard user level NAME LEVEL             member (uses the station), admin (also changes settings) or owner
  hamstack dashboard user password NAME [--stdin]      a new password for an account (ends its logins)
  hamstack dashboard user remove NAME                  remove an account (ends its logins)
  hamstack dashboard user 2fa NAME [off]               set up two-factor sign-in (an authenticator app's codes), or turn it off

The owner account is the dashboard password ('hamstack dashboard password'); log in with no name, or as "owner".`

func cmdDashboardUser(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", userUsage)
	}
	pwf, err := webPasswordFile()
	if err != nil {
		return err
	}
	stdin := slices.Contains(args, "--stdin")
	args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--stdin" })
	if len(args) > 1 {
		args[1] = strings.ToLower(args[1]) // names are not case-sensitive
	}
	switch {
	case args[0] == "list" && len(args) == 1:
		all, err := web.LoadAccounts(pwf)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tLEVEL")
		for _, a := range all {
			fmt.Fprintf(tw, "%s\t%s\n", a.Name, a.Level)
		}
		return tw.Flush()
	case args[0] == "add" && (len(args) == 2 || len(args) == 4 && args[2] == "--level"):
		level := web.Member
		if len(args) == 4 {
			level = web.Level(args[3])
		}
		pw, err := newAccountPassword(stdin, os.Stdin)
		if err != nil {
			return err
		}
		if err := web.AddAccount(pwf, strings.ToLower(args[1]), level, pw); err != nil {
			return err
		}
		cliAudit(pwf, "accounts.add", args[1]+" "+string(level))
		fmt.Printf("account %s added (%s); it logs in with its name and password\n", strings.ToLower(args[1]), level)
		return nil
	case args[0] == "level" && len(args) == 3:
		if err := web.SetAccountLevel(pwf, args[1], web.Level(args[2])); err != nil {
			return err
		}
		cliAudit(pwf, "accounts.level", args[1]+" "+args[2])
		fmt.Printf("%s is now %s\n", args[1], args[2])
		return nil
	case args[0] == "password" && len(args) == 2:
		pw, err := newAccountPassword(stdin, os.Stdin)
		if err != nil {
			return err
		}
		if err := web.SetAccountPassword(pwf, args[1], pw); err != nil {
			return err
		}
		cliAudit(pwf, "accounts.password", args[1])
		fmt.Printf("password changed for %s (its logins end within seconds)\n", args[1])
		return nil
	case args[0] == "2fa" && len(args) == 3 && args[2] == "off":
		if cfg, err := config.Load(); err == nil && cfg.Web != nil && cfg.Web.TwoFactor {
			fmt.Printf("note: two-factor sign-in is required on this station, so %s cannot log in to the dashboard until it sets it up again (hamstack dashboard user 2fa %s)\n", args[1], args[1])
		}
		if err := web.SetAccountTwoFactor(pwf, args[1], "", nil); err != nil {
			return err
		}
		cliAudit(pwf, "accounts.2fa-off", args[1])
		fmt.Printf("two-factor sign-in is off for %s\n", args[1])
		return nil
	case args[0] == "2fa" && len(args) == 2:
		secret, err := web.NewTOTPSecret()
		if err != nil {
			return err
		}
		return enrollTwoFactor(pwf, strings.ToLower(args[1]), secret, bufio.NewReader(os.Stdin), os.Stdout, time.Now)
	case args[0] == "remove" && len(args) == 2:
		if err := web.RemoveAccount(pwf, args[1]); err != nil {
			return err
		}
		cliAudit(pwf, "accounts.remove", args[1])
		fmt.Printf("account %s removed (its logins end within seconds)\n", args[1])
		return nil
	}
	return fmt.Errorf("%s", userUsage)
}

// newAccountPassword reads a new password: one line from r with --stdin (for a script or password manager, so it
// never sits in a command line), otherwise asked twice on the terminal.
func newAccountPassword(stdin bool, r io.Reader) (string, error) {
	if stdin {
		line, err := bufio.NewReader(r).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("no password on standard input")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	if !stdinIsTerminal() {
		return "", fmt.Errorf("the password is asked for on the terminal: run this in one, or pass it on standard input with --stdin")
	}
	read := func(prompt string) (string, error) {
		fmt.Print(prompt)
		b, err := term.ReadPassword(os.Stdin.Fd())
		fmt.Println()
		return string(b), err
	}
	pw, err := read("New password: ")
	if err != nil {
		return "", err
	}
	again, err := read("Again: ")
	if err != nil {
		return "", err
	}
	if pw != again {
		return "", fmt.Errorf("the two did not match; nothing was changed")
	}
	return pw, nil
}

// enrollTwoFactor sets up two-factor sign-in for an account: it shows a new secret, asks for a code from the
// authenticator app (which proves the app and this computer's clock agree), and only then saves it and shows the
// recovery codes, once.
func enrollTwoFactor(pwf, name, secret string, in *bufio.Reader, out io.Writer, now func() time.Time) error {
	all, err := web.LoadAccounts(pwf)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(all, func(a web.Account) bool { return a.Name == name }) {
		return fmt.Errorf("there is no account named %s ('hamstack dashboard user list' shows them)", name)
	}
	host, _ := os.Hostname()
	fmt.Fprintf(out, "In your authenticator app, add an account with this key (time-based, 6 digits, 30 seconds):\n\n  %s\n\n", secret)
	fmt.Fprintf(out, "or open this address on the phone (some apps take it pasted):\n\n  %s\n\n", web.TOTPURI(secret, name, "hamstack "+host))
	for try := 0; try < 3; try++ {
		fmt.Fprint(out, "Code the app shows now: ")
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return fmt.Errorf("no code given; nothing was changed")
		}
		code := strings.ReplaceAll(strings.TrimSpace(line), " ", "")
		ok := false
		for _, d := range []time.Duration{-30 * time.Second, 0, 30 * time.Second} {
			if want, _ := web.TOTPCode(secret, now().Add(d)); want == code {
				ok = true
			}
		}
		if !ok {
			fmt.Fprintln(out, "That is not the code for this key (check the key, and that the phone's and this computer's clocks are right).")
			continue
		}
		codes, hashes, err := web.NewRecoveryCodes(8)
		if err != nil {
			return err
		}
		if err := web.SetAccountTwoFactor(pwf, name, secret, hashes); err != nil {
			return err
		}
		fmt.Fprintf(out, "\nTwo-factor sign-in is on for %s. Recovery codes, each works once if the phone is lost (keep them somewhere safe; they are not shown again):\n\n", name)
		for _, c := range codes {
			fmt.Fprintf(out, "  %s\n", c)
		}
		return nil
	}
	return fmt.Errorf("three wrong codes; nothing was changed")
}

const accessUsage = `usage:
  hamstack dashboard access list                          groups, and what each account and group may operate
  hamstack dashboard access grant WHO PROFILE operate|compose
                                                 WHO is an account or @group; PROFILE is rig:ID, station:ID or * (all);
                                                 compose (a station only): read and write its Pat mail, never connect
  hamstack dashboard access revoke WHO PROFILE           take a grant away
  hamstack dashboard access group NAME [ACCOUNT...]      make a group or set its members (none: remove it and its grants)

Owners and admins may do everything. A member watches until granted "operate" on a rig (its radio, modems and
programs) or a station (its Pat); a radio program needs it on every rig, since opening one stops every rig's modem.`

func cmdDashboardAccess(args []string) error {
	pwf, err := webPasswordFile()
	if err != nil {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "list":
		groups, grants, err := web.LoadAccess(pwf)
		if err != nil {
			return err
		}
		for _, g := range groups {
			fmt.Printf("group %s: %s\n", g.Name, strings.Join(g.Members, ", "))
		}
		if len(grants) == 0 {
			fmt.Println("no grants: members only watch (owners and admins may do everything)")
		}
		for _, g := range grants {
			fmt.Printf("%s may %s %s\n", g.To, g.Level, g.Profile)
		}
		return nil
	case len(args) == 4 && args[0] == "grant":
		if err := web.SetGrant(pwf, strings.ToLower(args[1]), args[2], web.Access(args[3])); err != nil {
			return err
		}
		cliAudit(pwf, "access.grant", strings.ToLower(args[1])+" "+args[2]+" "+args[3])
		fmt.Printf("%s may now %s %s\n", strings.ToLower(args[1]), args[3], args[2])
		return nil
	case len(args) == 3 && args[0] == "revoke":
		if err := web.RemoveGrant(pwf, strings.ToLower(args[1]), args[2]); err != nil {
			return err
		}
		cliAudit(pwf, "access.revoke", strings.ToLower(args[1])+" "+args[2])
		fmt.Printf("%s's grant on %s is taken away\n", strings.ToLower(args[1]), args[2])
		return nil
	case len(args) >= 2 && args[0] == "group":
		members := make([]string, 0, len(args)-2)
		for _, m := range args[2:] {
			members = append(members, strings.ToLower(m))
		}
		if err := web.SetGroup(pwf, strings.ToLower(args[1]), members); err != nil {
			return err
		}
		cliAudit(pwf, "access.group", strings.ToLower(args[1])+" "+strings.Join(members, ","))
		if len(members) == 0 {
			fmt.Printf("group %s removed, with its grants\n", strings.ToLower(args[1]))
		} else {
			fmt.Printf("group %s: %s\n", strings.ToLower(args[1]), strings.Join(members, ", "))
		}
		return nil
	}
	return fmt.Errorf("%s", accessUsage)
}

// cliAudit writes the command line's account and grant changes to the dashboard's audit log, beside its accounts.
func cliAudit(pwf, event, detail string) {
	who := "command line"
	if u, err := user.Current(); err == nil {
		who += " (" + u.Username + ")"
	}
	web.AppendAudit(filepath.Join(filepath.Dir(pwf), "audit.log"), who, event, detail)
}
