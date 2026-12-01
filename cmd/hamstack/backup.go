package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/install"
)

// backupPaths are the settings and data, relative to the home folder, that the radio programs keep in their usual
// places (each program's own default). hamstack's own config is added from where it really is. Programs are not
// backed up: they reinstall.
var backupPaths = []string{
	".config/pat", ".local/share/pat", // Pat: settings (with the Winlink password) and mailboxes
	".config/WSJT-X.ini", ".local/share/WSJT-X", // WSJT-X and WSJT-X Improved: settings, log, ALL.TXT
	".config/JS8Call.ini", ".local/share/JS8Call",
	".fldigi", ".flrig", ".flmsg", ".flamp", ".nbems", // fldigi, flrig, flmsg, flamp (NBEMS)
	".xastir",
}

// backupSteps copy what exists of backupPaths, and hamstack's config folder cfgDir, into dest, keeping the folder
// layout and permissions, so they can be used on a computer without hamstack. It is a shown cp rather than Go code:
// hamstack never opens Pat's config, which holds the Winlink password. dest must be new or empty, and outside every
// folder in removed (what the uninstall deletes afterwards).
func backupSteps(home, dest, cfgDir string, removed []string) ([]install.Step, error) {
	for _, r := range removed {
		if r != "" && within(resolved(dest), resolved(r)) {
			return nil, fmt.Errorf("%s is inside %s, which the uninstall removes: pick a folder elsewhere, such as %s", dest, r, filepath.Join(home, "hamstack-backup"))
		}
	}
	if entries, err := os.ReadDir(dest); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s already holds files: pick a new or empty folder for the backup", dest)
	}
	paths := slices.Clone(backupPaths)
	outside := "" // hamstack's config, when XDG_CONFIG_HOME puts it outside the home folder
	if rel, err := filepath.Rel(home, cfgDir); cfgDir != "" && err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
		paths = append([]string{rel}, paths...)
	} else if cfgDir != "" {
		outside = cfgDir
	}
	var have []string
	for _, p := range paths {
		if _, err := os.Lstat(filepath.Join(home, p)); err == nil {
			have = append(have, p)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("cannot check %s for the backup (%w): fix its permissions, or back it up by hand, then run uninstall again", filepath.Join(home, p), err)
		}
	}
	if outside != "" {
		if _, err := os.Lstat(outside); err != nil {
			outside = ""
		}
	}
	if len(have) == 0 && outside == "" {
		return nil, fmt.Errorf("there are no settings or data to back up in %s", home)
	}
	steps := []install.Step{{Desc: "Create the backup folder " + dest, Do: func() error { return os.MkdirAll(dest, 0o700) }}}
	if len(have) > 0 {
		steps = append(steps, install.Step{
			Desc: fmt.Sprintf("Back up settings and data to %s (%d places; Pat's settings include the Winlink password, so keep the backup private)", dest, len(have)),
			Dir:  home,
			Cmd:  append(append([]string{"cp", "-a", "--parents"}, have...), dest),
		})
	}
	if outside != "" {
		steps = append(steps, install.Step{Desc: "Back up hamstack's config from " + outside, Cmd: []string{"cp", "-a", outside, filepath.Join(dest, "hamstack-config")}})
	}
	return steps, nil
}

// resolved is p with symlinks followed as far as it exists (a new folder's parent may be a link).
func resolved(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for d := p; ; d = filepath.Dir(d) {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(r, rest)
		}
		if d == filepath.Dir(d) {
			return p
		}
		rest = filepath.Join(filepath.Base(d), rest)
	}
}

// within reports whether p is dir or inside it.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
