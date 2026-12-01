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
	for _, p := range []string{".config/pat/config.json", ".local/share/WSJT-X/wsjtx_log.adi", ".config/hamstack/config.json"} {
		if err := os.MkdirAll(filepath.Join(home, filepath.Dir(p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, p), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "backup")
	steps, err := backupSteps(home, dest)
	if err != nil || len(steps) != 2 {
		t.Fatal(steps, err)
	}
	st := steps[1]
	// A shown cp, run from the home folder: hamstack itself never opens Pat's config (it holds the Winlink password).
	if st.Cmd[0] != "cp" || st.Dir != home || st.Cmd[len(st.Cmd)-1] != dest {
		t.Fatalf("%+v", st)
	}
	for _, want := range []string{".config/pat", ".local/share/WSJT-X", ".config/hamstack"} {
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
	if _, err := backupSteps(home, dest); err == nil {
		t.Error("a folder that already holds files is not mixed into")
	}
	if _, err := backupSteps(t.TempDir(), filepath.Join(t.TempDir(), "b")); err == nil {
		t.Error("nothing to back up says so")
	}
}
