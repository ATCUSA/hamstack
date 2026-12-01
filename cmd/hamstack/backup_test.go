package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBackupCopiesOnlyWhatExistsWithoutReadingIt(t *testing.T) {
	home := t.TempDir()
	for _, p := range []string{".config/pat/config.json", ".local/share/WSJT-X/wsjtx_log.adi", ".config/hamstack/config.json", ".flmsg/x"} {
		if err := os.MkdirAll(filepath.Join(home, filepath.Dir(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, p), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "backup")
	steps, err := backupSteps(home, dest, filepath.Join(home, ".config", "hamstack"), nil)
	if err != nil || len(steps) != 2 {
		t.Fatal(steps, err)
	}
	st := steps[1]
	// A shown cp, run from the home folder: hamstack itself never opens Pat's config (it holds the Winlink password).
	if st.Cmd[0] != "cp" || st.Dir != home || st.Cmd[len(st.Cmd)-1] != dest {
		t.Fatalf("%+v", st)
	}
	for _, want := range []string{".config/pat", ".local/share/WSJT-X", ".config/hamstack", ".flmsg"} {
		if !slices.Contains(st.Cmd, want) {
			t.Errorf("missing %s in %v", want, st.Cmd)
		}
	}
	if slices.Contains(st.Cmd, ".fldigi") || strings.Contains(strings.Join(st.Cmd, " "), "hamstack/apps") {
		t.Errorf("only what exists, and never the programs: %v", st.Cmd)
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "old"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := backupSteps(home, dest, "", nil); err == nil {
		t.Error("a folder that already holds files is not mixed into")
	}
	if _, err := backupSteps(t.TempDir(), filepath.Join(t.TempDir(), "b"), "", nil); err == nil {
		t.Error("nothing to back up says so")
	}
}

func TestBackupFindsTheConfigOutsideHomeAndRefusesAFolderUninstallRemoves(t *testing.T) {
	home, xdg := t.TempDir(), t.TempDir()
	cfg := filepath.Join(xdg, "hamstack")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	steps, err := backupSteps(home, filepath.Join(t.TempDir(), "b"), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	last := steps[len(steps)-1].Cmd
	if !slices.Equal(last[:3], []string{"cp", "-a", cfg}) {
		t.Errorf("hamstack's config from XDG_CONFIG_HOME: %v", last)
	}
	cache := filepath.Join(home, ".cache", "hamstack")
	if _, err := backupSteps(home, filepath.Join(cache, "saved"), cfg, []string{cache}); err == nil || !strings.Contains(err.Error(), "removes") {
		t.Errorf("a backup inside a folder uninstall deletes would be lost: %v", err)
	}
	link := filepath.Join(home, "via-link") // a link into that folder is caught too
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(cache, link); err != nil {
		t.Fatal(err)
	}
	if _, err := backupSteps(home, filepath.Join(link, "saved"), cfg, []string{cache}); err == nil {
		t.Error("followed through a link, it is still inside")
	}
}
