package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/ledger"
)

// appLinks pairs each link hamstack makes in ~/.local with what it points to in an app's folder: its programs (bin),
// its menu entries, and its icons, which the desktop only looks for in the usual places. A folder the app does not
// have is fine; one it has but cannot be read is an error, not a program left off PATH.
func appLinks(e Env, name string) (map[string]string, error) {
	app, local := e.AppDir(name), e.prefix()
	out := map[string]string{}
	add := func(sub string, deep bool) error {
		root := filepath.Join(app, sub)
		return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if p == root && errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return fmt.Errorf("reading %s: %w", p, err)
			}
			if p == root {
				return nil
			}
			if d.IsDir() {
				if !deep {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(app, p)
			out[filepath.Join(local, rel)] = p
			return nil
		})
	}
	for _, d := range []struct {
		sub  string
		deep bool
	}{{"bin", false}, {filepath.Join("share", "applications"), false}, {filepath.Join("share", "pixmaps"), false}, {filepath.Join("share", "icons"), true}} {
		if err := add(d.sub, d.deep); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// mayReplace says whether a link may go where something already is. On PATH a program replaces what was there, as
// installs always did. A menu entry or icon is replaced only when it is this app's: already its link, or a file its
// earlier loose install put there (recorded). Anyone else's file or link is left alone.
func mayReplace(e Env, name, link string, recorded []string) bool {
	fi, err := os.Lstat(link)
	if err != nil || slices.Contains(recorded, link) {
		return true
	}
	if strings.HasPrefix(link, filepath.Join(e.prefix(), "bin")+string(filepath.Separator)) {
		return true
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return false
	}
	to, err := os.Readlink(link)
	return err == nil && strings.HasPrefix(to, e.AppDir(name)+string(filepath.Separator))
}

// recordedFiles are the paths the ledger holds for an app.
func recordedFiles(e Env, name string) ([]string, error) {
	changes, err := ledger.Load(e.Home)
	var out []string
	for _, c := range changes {
		if c.Kind == ledger.Files && c.Role == ledger.App && c.For == name {
			out = append(out, c.Names...)
		}
	}
	return out, err
}

// finishApp links an app installed in its folder into ~/.local and records it in the ledger: the folder and every
// link made, even when a later link fails, so nothing is left untracked. Only then does it take out a copy of the
// program that an earlier hamstack installed loose in ~/.local, so an update leaves one copy.
func finishApp(e Env, name string) error {
	links, err := appLinks(e, name)
	if err != nil {
		return err
	}
	recorded, err := recordedFiles(e, name)
	if err != nil {
		return err
	}
	made := []string{e.AppDir(name)}
	var linkErr error
	for link, target := range links {
		if !mayReplace(e, name, link, recorded) {
			continue
		}
		if linkErr = linkBin(target, link); linkErr != nil {
			break
		}
		made = append(made, link)
	}
	slices.Sort(made)
	if err := ledger.Add(e.Home, ledger.Change{Kind: ledger.Files, Role: ledger.App, For: name, Names: made}); err != nil {
		return err
	}
	if linkErr != nil {
		return linkErr
	}
	return dropLooseCopy(e, name, made)
}

// dropLooseCopy removes the recorded files of an earlier install of name that are neither in its app folder nor
// links just made, and takes them off the record. A file it cannot remove stays on record (so uninstall still knows
// of it) and is named.
func dropLooseCopy(e Env, name string, keep []string) error {
	recorded, err := recordedFiles(e, name)
	if err != nil {
		return err
	}
	app := e.AppDir(name)
	mine := func(c ledger.Change) bool { return c.Kind == ledger.Files && c.Role == ledger.App && c.For == name }
	var names, loose []string
	for _, n := range recorded {
		if n == app || slices.Contains(keep, n) {
			names = append(names, n)
		} else {
			loose = append(loose, n)
		}
	}
	if len(loose) == 0 {
		return nil
	}
	_, skipped := RemoveFiles(e.prefix(), loose)
	for _, n := range loose {
		if _, err := os.Lstat(n); err == nil {
			names = append(names, n) // still there: keep it on record
		}
	}
	if err := ledger.Drop(e.Home, mine); err != nil {
		return err
	}
	if err := ledger.Add(e.Home, ledger.Change{Kind: ledger.Files, Role: ledger.App, For: name, Names: names}); err != nil {
		return err
	}
	if len(skipped) > 0 {
		fmt.Printf("note: %d files of the earlier %s install could not be removed and stay on record for 'hamstack uninstall': %s\n",
			len(skipped), name, strings.Join(skipped, ", "))
	}
	return nil
}
