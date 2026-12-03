package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/config"
)

func ragtimeConfig(arq int) config.Config {
	cfg := seedConfig("N0CALL", "EM10")
	cfg.Rigs[0].Modem, cfg.Rigs[0].ArqPort = config.Data2G, arq
	return cfg
}

func TestRagtimePorts(t *testing.T) {
	factory := "[Connection]\nHost=127.0.0.1\nKissPort=8100\nCommandPort=8300\n[Radio]\nRigctldHost=127.0.0.1\nRigctldPort=4532\n[Voice]\nSpeaker=x\n"
	wired := []string{"KissPort=8101", "CommandPort=8310", "RigctldPort=4533"}
	for _, tc := range []struct {
		name, old string // old "" is no file
		arq       int
		want      []string // nil: nothing is written
	}{
		{"no file", "", 8310, wired},
		{"factory defaults", factory, 8310, append([]string{"Speaker=x"}, wired...)},
		{"chosen ports stay, rig control still wired", "[Connection]\nKissPort=9000\nCommandPort=8300\n", 8310, []string{"KissPort=9000", "CommandPort=8300", "RigctldPort=4533"}},
		{"modem and rig control on another computer", "[Connection]\nHost=pi.example.com\n[Radio]\nRigctldHost=pi.example.com\n", 8310, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			path := filepath.Join(home, ".Ragtime")
			if tc.old != "" {
				os.WriteFile(path, []byte(tc.old), 0o644)
			}
			note, err := seedRadioApp(appNamed(t, "ragtime"), ragtimeConfig(tc.arq))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(path)
			if tc.want == nil {
				if note != "" || string(b) != tc.old {
					t.Fatalf("changed: %q\n%s", note, b)
				}
				return
			}
			for _, w := range tc.want {
				if !strings.Contains(string(b), w+"\n") {
					t.Errorf("lacks %s:\n%s", w, b)
				}
			}
		})
	}
}

func TestRagtimeFirstRigIsAlreadyRight(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := ragtimeConfig(config.ArqPortBase)
	cfg.Rigs[0].RigPort = 4532
	if note, err := seedRadioApp(appNamed(t, "ragtime"), cfg); note != "" || err != nil || fileExists(filepath.Join(home, ".Ragtime")) {
		t.Fatalf("%q %v", note, err)
	}
}

func TestRagtimeSetupCanBeUndone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".Ragtime")
	os.WriteFile(path, []byte("[Connection]\nKissPort=8100\n"), 0o600)
	if _, err := seedRadioApp(appNamed(t, "ragtime"), ragtimeConfig(8310)); err != nil {
		t.Fatal(err)
	}
	// Ragtime saves its settings when it closes, so the undo has to work key by key, in the right sections.
	b, _ := os.ReadFile(path)
	os.WriteFile(path, append(b, []byte("[Voice]\nSpeaker=x\n")...), 0o600)
	ch := readLedger(t, home)
	if len(ch) != 1 || ch[0].For != "ragtime" {
		t.Fatalf("ledger: %+v", ch)
	}
	if msg, err := revertAppConfig(ch[0]); msg == "" || err != nil {
		t.Fatalf("%q %v", msg, err)
	}
	b, _ = os.ReadFile(path)
	if got, want := string(b), "[Connection]\nKissPort=8100\n[Radio]\n[Voice]\nSpeaker=x\n"; strings.ReplaceAll(got, "\n\n", "\n") != want {
		t.Errorf("not undone:\n%q", got)
	}
}
