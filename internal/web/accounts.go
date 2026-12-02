package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Accounts (docs/multi-user.md, phase 2). The owner account, named "owner", is the dashboard password a single-user
// install always had: its hash stays in the password file, so nothing changes for a station with one person. Other
// accounts are kept in accounts.json beside it, readable by its owner only, with their own password hashes.

// Level is what an account may do: a member uses the station (views, opens programs, operates the radio), an admin
// also changes settings and manages members and admins, the owner also makes the changes only an owner may (ownerOnly).
type Level string

const (
	Member Level = "member"
	Admin  Level = "admin"
	Owner  Level = "owner"
)

// OwnerName is the account whose password is the dashboard password file.
const OwnerName = "owner"

func (l Level) rank() int { return map[Level]int{Member: 1, Admin: 2, Owner: 3}[l] }

// AtLeast reports whether l allows what min does.
func (l Level) AtLeast(min Level) bool { return l.rank() >= min.rank() && min.rank() > 0 }

// Account is one dashboard login.
type Account struct {
	Name  string `json:"name"`
	Level Level  `json:"level"`
	Hash  string `json:"hash,omitempty"` // empty for the owner account: its hash is the password file
	// TOTP is the two-factor secret, when the account has set it up; Recovery the hashes of its unused recovery codes.
	TOTP     string   `json:"totp,omitempty"`
	TOTPStep int64    `json:"totp_step,omitempty"` // the last code's time step accepted: a code works once, across restarts too
	Recovery []string `json:"recovery,omitempty"`
}

type accountsFile struct {
	Accounts []Account `json:"accounts"`
	Groups   []Group   `json:"groups,omitempty"`
	Grants   []Grant   `json:"grants,omitempty"`
}

// Group is a named set of accounts, so access can be given to all of them at once.
type Group struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

// Grant gives an account, or a group ("@name"), access to a profile: "rig:ID", "station:ID", or "*" for all of them.
// Owners and admins have every access already; a member has view access alone until granted more.
type Grant struct {
	To      string `json:"to"`
	Profile string `json:"profile"`
	Level   Access `json:"level"`
}

// Access is what a grant allows on its profile. "view" is what every member has; "compose" (a station only) lets it
// read and write the station's Winlink mail in Pat without connecting; "operate" lets it take the radio: connect,
// transmit, tune, change frequency, start and stop its modems and programs. Operate includes compose.
type Access string

const (
	View    Access = "view"
	Compose Access = "compose"
	Operate Access = "operate"
)

func (l Access) rank() int { return map[Access]int{Compose: 1, Operate: 2}[l] }

// lockAccounts takes the accounts lock, which the dashboard and the command line share (they are separate processes):
// every change reads the file, edits it and writes it back under it, so two changes at once cannot undo each other.
func lockAccounts(pwFile string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(pwFile), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(accountsPath(pwFile)+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("locking the accounts file: %w", err)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// readAccountsFile is the whole file, or an empty one when it does not exist.
func readAccountsFile(pwFile string) (accountsFile, error) {
	var f accountsFile
	b, err := os.ReadFile(accountsPath(pwFile))
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return accountsFile{}, fmt.Errorf("%s is not valid: %w (fix or remove it; the owner's password still works)", accountsPath(pwFile), err)
	}
	return f, nil
}

var accountName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

func accountsPath(pwFile string) string { return filepath.Join(filepath.Dir(pwFile), "accounts.json") }

// LoadAccounts returns every account, the owner first. A missing accounts.json is a station with the owner alone.
func LoadAccounts(pwFile string) ([]Account, error) {
	owner := Account{Name: OwnerName, Level: Owner, Hash: readPasswordHash(pwFile)}
	f, err := readAccountsFile(pwFile)
	if err != nil {
		return []Account{owner}, err // the owner alone: its password keeps working while the file is fixed
	}
	out := []Account{owner}
	for _, a := range f.Accounts {
		if a.Name == OwnerName { // only its second factor is kept here: its password is the password file
			out[0].TOTP, out[0].TOTPStep, out[0].Recovery = a.TOTP, a.TOTPStep, a.Recovery
			continue
		}
		if !accountName.MatchString(a.Name) || a.Level.rank() == 0 {
			continue // a broken entry signs no one in
		}
		out = append(out, a)
	}
	return out, nil
}

// saveAccounts writes every account but the owner, privately and atomically.
func saveAccounts(pwFile string, all []Account) error {
	f, err := readAccountsFile(pwFile)
	if err != nil {
		return err // never written over: it would lose what it holds
	}
	f.Accounts = nil
	for _, a := range all {
		if a.Name == OwnerName {
			if a.TOTP != "" || len(a.Recovery) > 0 {
				f.Accounts = append(f.Accounts, Account{Name: OwnerName, Level: Owner, TOTP: a.TOTP, TOTPStep: a.TOTPStep, Recovery: a.Recovery})
			}
			continue
		}
		f.Accounts = append(f.Accounts, a)
	}
	return writeAccountsFile(pwFile, f)
}

// writeAccountsFile writes the file privately and atomically.
func writeAccountsFile(pwFile string, f accountsFile) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	p := accountsPath(pwFile)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".accounts-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// AddAccount creates an account with a password of at least 8 characters.
func AddAccount(pwFile, name string, level Level, password string) error {
	if !accountName.MatchString(name) || name == OwnerName {
		return fmt.Errorf("%q cannot be an account name: use up to 32 lowercase letters, digits, dots, dashes or underscores (and not %q)", name, OwnerName)
	}
	if level.rank() == 0 {
		return fmt.Errorf("%q is not a level: use member, admin or owner", level)
	}
	unlock, err := lockAccounts(pwFile)
	if err != nil {
		return err
	}
	defer unlock()
	all, err := LoadAccounts(pwFile)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(all, func(a Account) bool { return a.Name == name }) {
		return fmt.Errorf("there is already an account named %s", name)
	}
	hash, err := hashNew(password)
	if err != nil {
		return err
	}
	return saveAccounts(pwFile, append(all, Account{Name: name, Level: level, Hash: hash}))
}

// RemoveAccount deletes an account; its logins end within seconds. The owner account cannot be removed.
func RemoveAccount(pwFile, name string) error {
	if name == OwnerName {
		return fmt.Errorf("the %s account is the dashboard password: it cannot be removed", OwnerName)
	}
	// One write: the account, its grants and its group places go together, or none of them does.
	return editAccess(pwFile, func(f *accountsFile) error {
		n := len(f.Accounts)
		f.Accounts = slices.DeleteFunc(f.Accounts, func(a Account) bool { return a.Name == name })
		if len(f.Accounts) == n {
			return fmt.Errorf("there is no account named %s ('hamstack dashboard user list' shows them)", name)
		}
		f.Grants = slices.DeleteFunc(f.Grants, func(g Grant) bool { return g.To == name })
		for i := range f.Groups {
			f.Groups[i].Members = slices.DeleteFunc(f.Groups[i].Members, func(m string) bool { return m == name })
		}
		return nil
	})
}

// SetAccountLevel changes what an account may do. The owner account stays the owner.
func SetAccountLevel(pwFile, name string, level Level) error {
	if level.rank() == 0 {
		return fmt.Errorf("%q is not a level: use member, admin or owner", level)
	}
	return changeAccount(pwFile, name, func(all []Account, i int) ([]Account, error) {
		all[i].Level = level
		return all, nil
	})
}

// SetAccountPassword changes an account's password, which ends its logins. For the owner it is the password file.
func SetAccountPassword(pwFile, name, password string) error {
	hash, err := hashNew(password)
	if err != nil {
		return err
	}
	if name == OwnerName {
		return SavePasswordHash(pwFile, hash)
	}
	return changeAccount(pwFile, name, func(all []Account, i int) ([]Account, error) {
		all[i].Hash = hash
		return all, nil
	})
}

func changeAccount(pwFile, name string, change func([]Account, int) ([]Account, error)) error {
	if name == OwnerName {
		return fmt.Errorf("the %s account is the dashboard password: change it with 'hamstack dashboard password'; it cannot be removed or lowered", OwnerName)
	}
	unlock, err := lockAccounts(pwFile)
	if err != nil {
		return err
	}
	defer unlock()
	all, err := LoadAccounts(pwFile)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(a Account) bool { return a.Name == name })
	if i < 0 {
		return fmt.Errorf("there is no account named %s ('hamstack dashboard user list' shows them)", name)
	}
	all, err = change(all, i)
	if err != nil {
		return err
	}
	return saveAccounts(pwFile, all)
}

func hashNew(password string) (string, error) {
	if utf8.RuneCountInString(password) < 8 {
		return "", errors.New("use at least 8 characters: the dashboard can key your transmitter")
	}
	return HashPassword(password)
}

// print identifies an account's current password, so a login made under another one (or a removed account) ends.
func (a Account) print() string {
	if a.Hash == "" {
		return ""
	}
	h := sha256.Sum256([]byte(a.Name + "\x00" + a.Hash))
	return hex.EncodeToString(h[:])
}

// SetAccountTwoFactor sets an account's two-factor secret and recovery code hashes; an empty secret turns it off.
// It works for the owner account too.
func SetAccountTwoFactor(pwFile, name, secret string, recovery []string) error {
	return editAccount(pwFile, name, func(a *Account) { a.TOTP, a.TOTPStep, a.Recovery = secret, 0, recovery })
}

// useRecoveryCode takes a recovery code off an account if it is one of its unused codes.
func useRecoveryCode(pwFile, name, code string) bool {
	h, used := recoveryHash(code), false
	err := editAccount(pwFile, name, func(a *Account) {
		if i := slices.Index(a.Recovery, h); i >= 0 {
			a.Recovery, used = slices.Delete(a.Recovery, i, i+1), true
		}
	})
	return err == nil && used
}

// editAccount changes one account, the owner's included (its second factor only: its password is the password file).
func editAccount(pwFile, name string, edit func(*Account)) error {
	unlock, err := lockAccounts(pwFile)
	if err != nil {
		return err
	}
	defer unlock()
	all, err := LoadAccounts(pwFile)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(a Account) bool { return a.Name == name })
	if i < 0 {
		return fmt.Errorf("there is no account named %s ('hamstack dashboard user list' shows them)", name)
	}
	edit(&all[i])
	return saveAccounts(pwFile, all)
}

// LoadAccess is the groups and grants.
func LoadAccess(pwFile string) ([]Group, []Grant, error) {
	f, err := readAccountsFile(pwFile)
	return f.Groups, f.Grants, err
}

func editAccess(pwFile string, edit func(*accountsFile) error) error {
	unlock, err := lockAccounts(pwFile)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := readAccountsFile(pwFile)
	if err != nil {
		return err
	}
	if err := edit(&f); err != nil {
		return err
	}
	return writeAccountsFile(pwFile, f)
}

var profileName = regexp.MustCompile(`^(\*|(rig|station):[A-Za-z0-9._-]{1,32})$`)

// SetGrant gives to (an account, or "@group") access on profile, replacing what it had there.
func SetGrant(pwFile, to, profile string, level Access) error {
	if level != Operate && level != Compose {
		return fmt.Errorf("%q is not an access level to grant: use operate, or compose for a station (every member can already view)", level)
	}
	if level == Compose && !strings.HasPrefix(profile, "station:") {
		return fmt.Errorf("compose is for a station (its Pat mail): use station:ID, or operate for a rig")
	}
	if !profileName.MatchString(profile) {
		return fmt.Errorf("%q is not a profile: use rig:ID, station:ID or * (all of them)", profile)
	}
	all, err := LoadAccounts(pwFile)
	if err != nil {
		return err
	}
	return editAccess(pwFile, func(f *accountsFile) error {
		if g, ok := strings.CutPrefix(to, "@"); ok {
			if !slices.ContainsFunc(f.Groups, func(x Group) bool { return x.Name == g }) {
				return fmt.Errorf("there is no group named %s", g)
			}
		} else if !slices.ContainsFunc(all, func(a Account) bool { return a.Name == to }) {
			return fmt.Errorf("there is no account named %s", to)
		}
		f.Grants = slices.DeleteFunc(f.Grants, func(g Grant) bool { return g.To == to && g.Profile == profile })
		f.Grants = append(f.Grants, Grant{To: to, Profile: profile, Level: level})
		return nil
	})
}

// RemoveGrant takes away what to was given on profile.
func RemoveGrant(pwFile, to, profile string) error {
	return editAccess(pwFile, func(f *accountsFile) error {
		n := len(f.Grants)
		f.Grants = slices.DeleteFunc(f.Grants, func(g Grant) bool { return g.To == to && g.Profile == profile })
		if len(f.Grants) == n {
			return fmt.Errorf("%s has no grant on %s", to, profile)
		}
		return nil
	})
}

// SetGroup creates a group or replaces its members; with no members it removes the group and its grants.
func SetGroup(pwFile, name string, members []string) error {
	if !accountName.MatchString(name) {
		return fmt.Errorf("%q cannot be a group name: use up to 32 lowercase letters, digits, dots, dashes or underscores", name)
	}
	all, err := LoadAccounts(pwFile)
	if err != nil {
		return err
	}
	for _, m := range members {
		if !slices.ContainsFunc(all, func(a Account) bool { return a.Name == m }) {
			return fmt.Errorf("there is no account named %s", m)
		}
	}
	return editAccess(pwFile, func(f *accountsFile) error {
		f.Groups = slices.DeleteFunc(f.Groups, func(g Group) bool { return g.Name == name })
		if len(members) == 0 {
			f.Grants = slices.DeleteFunc(f.Grants, func(g Grant) bool { return g.To == "@"+name })
			return nil
		}
		f.Groups = append(f.Groups, Group{Name: name, Members: members})
		return nil
	})
}

// mayOperate reports whether an account may operate every one of profiles: owners and admins always; a member when a
// grant to it, or to a group it is in, covers each one ("*" covers all). No profiles affected needs nothing.
func mayOperate(a Account, groups []Group, grants []Grant, profiles []string) bool {
	return mayAccess(a, groups, grants, profiles, Operate)
}

// mayAccess is mayOperate for any access level: a grant of that level or a higher one covers it.
func mayAccess(a Account, groups []Group, grants []Grant, profiles []string, level Access) bool {
	if a.Level.AtLeast(Admin) {
		return true
	}
	if a.Level.rank() == 0 {
		return false
	}
	mine := map[string]bool{a.Name: true}
	for _, g := range groups {
		if slices.Contains(g.Members, a.Name) {
			mine["@"+g.Name] = true
		}
	}
	for _, p := range profiles {
		if !slices.ContainsFunc(grants, func(g Grant) bool {
			return mine[g.To] && g.Level.rank() >= level.rank() && (g.Profile == "*" || g.Profile == p)
		}) {
			return false
		}
	}
	return true
}

// useTOTPStep records that a code of an account's step was accepted, unless a step as new was already: it reports
// whether this one may be used. Kept in the file, so a dashboard restart cannot make a used code work again.
func useTOTPStep(pwFile, name string, step int64) bool {
	fresh := false
	err := editAccount(pwFile, name, func(a *Account) {
		if step > a.TOTPStep {
			a.TOTPStep, fresh = step, true
		}
	})
	return err == nil && fresh
}
