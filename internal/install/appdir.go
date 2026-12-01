package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/ledger"
)

// appLinks pairs each link hamstack makes in ~/.local with what it points to in an app's folder: its programs (bin),
// its menu entries, and its icons, which the desktop only looks for in the usual places.
func appLinks(e Env, name string) map[string]string {
	app, local := e.AppDir(name), e.prefix()
	out := map[string]string{}
	add := func(sub string, deep bool) {
		root := filepath.Join(app, sub)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || p == root {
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
	add("bin", false)
	add(filepath.Join("share", "applications"), false)
	add(filepath.Join("share", "pixmaps"), false)
	add(filepath.Join("share", "icons"), true)
	return out
}

// finishApp links an app installed in its folder into ~/.local, after taking out a copy of it that an earlier
// hamstack installed loose there (recorded in the ledger), so an update leaves one copy. A program on PATH replaces
// what was there, as installs always did; a menu entry or icon that is someone else's file is left alone.
func finishApp(e Env, name string) error {
	if err := dropLooseCopy(e, name); err != nil {
		return err
	}
	bin := filepath.Join(e.prefix(), "bin") + string(filepath.Separator)
	for link, target := range appLinks(e, name) {
		if fi, err := os.Lstat(link); err == nil && fi.Mode()&os.ModeSymlink == 0 && !strings.HasPrefix(link, bin) {
			continue
		}
		if err := linkBin(target, link); err != nil {
			return err
		}
	}
	return nil
}

// dropLooseCopy removes the files of an earlier install of name that are not in its app folder, and their records.
func dropLooseCopy(e Env, name string) error {
	changes, err := ledger.Load(e.Home)
	if err != nil {
		return err
	}
	app := e.AppDir(name)
	loose := func(c ledger.Change) bool {
		return c.Kind == ledger.Files && c.For == name && !slices.Contains(c.Names, app)
	}
	found := false
	for _, c := range changes {
		if loose(c) {
			RemoveFiles(e.prefix(), c.Names)
			found = true
		}
	}
	if !found {
		return nil
	}
	return ledger.Drop(e.Home, loose)
}

// TrackApp records an app installed in its folder: the folder, and each link in ~/.local that points into it.
func TrackApp(e Env, name string) func() func() []ledger.Change {
	return func() func() []ledger.Change {
		return func() []ledger.Change {
			app := e.AppDir(name)
			names := []string{app}
			for link, target := range appLinks(e, name) {
				if got, err := os.Readlink(link); err == nil && got == target {
					names = append(names, link)
				}
			}
			slices.Sort(names)
			return []ledger.Change{{Kind: ledger.Files, Role: ledger.App, For: name, Names: names}}
		}
	}
}
