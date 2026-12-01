package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ATCUSA/hamstack/internal/install"
)

// backupPaths are the settings and data, relative to the home folder, that the radio programs keep in their usual
// places (each program's own default), plus hamstack's own config. Programs are not backed up: they reinstall.
var backupPaths = []string{
	".config/hamstack",
	".config/pat", ".local/share/pat", // Pat: settings (with the Winlink password) and mailboxes
	".config/WSJT-X.ini", ".local/share/WSJT-X", // WSJT-X and WSJT-X Improved: settings, log, ALL.TXT
	".config/JS8Call.ini", ".local/share/JS8Call",
	".fldigi", ".flrig", ".nbems", // fldigi, flrig, and flmsg/flamp (NBEMS)
	".xastir",
}

// backupSteps copy what exists of backupPaths into dest, keeping the folder layout and permissions, so it can be
// used on a computer without hamstack. It is a shown cp rather than Go code: hamstack never opens Pat's config,
// which holds the Winlink password.
func backupSteps(home, dest string) ([]install.Step, error) {
	if entries, err := os.ReadDir(dest); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s already holds files: pick a new or empty folder for the backup", dest)
	}
	var have []string
	for _, p := range backupPaths {
		if _, err := os.Lstat(filepath.Join(home, p)); err == nil {
			have = append(have, p)
		}
	}
	if len(have) == 0 {
		return nil, fmt.Errorf("there are no settings or data to back up in %s", home)
	}
	mkdir := install.Step{Desc: "Create the backup folder " + dest, Do: func() error { return os.MkdirAll(dest, 0o700) }}
	return []install.Step{mkdir, {
		Desc: fmt.Sprintf("Back up settings and data to %s (%d places; Pat's settings include the Winlink password, so keep the backup private)", dest, len(have)),
		Dir:  home,
		Cmd:  append(append([]string{"cp", "-a", "--parents"}, have...), dest),
	}}, nil
}
