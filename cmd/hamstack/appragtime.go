package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/ledger"
)

// Ragtime reaches Data2G and rig control over the network and starts out on their usual ports (read from its source:
// Prefs.h and RigSettings.h). A rig's Data2G and rigctld are often elsewhere, and Ragtime then just sees no modem.

// ragtimeEdits says which of Ragtime's ports to change for the first switched-on Data2G rig. Only a port that is
// missing or still Ragtime's own default, on this computer, is changed: anything else is the person's.
func ragtimeEdits(text string, cfg config.Config) (config.Rig, []ledger.Edit) {
	rigs := cfg.ActiveRigs()
	i := slices.IndexFunc(rigs, func(r config.Rig) bool { return r.Modem == config.Data2G })
	if i < 0 {
		return config.Rig{}, nil
	}
	rig := rigs[i]
	var edits []ledger.Edit
	// set changes a group of ports on one host together, or none of them: half a modem's ports is no use.
	set := func(section, hostKey string, ports ...[3]string) { // key, Ragtime's default, the rig's
		if h, _ := iniGet(text, section, hostKey); h != "" && h != "127.0.0.1" && h != "localhost" {
			return
		}
		var out []ledger.Edit
		for _, p := range ports {
			was, _ := iniGet(text, section, p[0])
			if was != "" && was != p[1] {
				return
			}
			if p[2] != p[1] {
				out = append(out, ledger.Edit{Section: section, Key: p[0], Old: was, New: p[2]})
			}
		}
		edits = append(edits, out...)
	}
	command, _, kiss, _ := config.Data2GPorts(rig)
	set("Connection", "Host", [3]string{"KissPort", "8100", strconv.Itoa(kiss)}, [3]string{"CommandPort", "8300", strconv.Itoa(command)})
	if !rig.NoCAT && rig.RigPort > 0 {
		set("Radio", "RigctldHost", [3]string{"RigctldPort", "4532", strconv.Itoa(rig.RigPort)})
	}
	return rig, edits
}

// seedRagtime points Ragtime's ports at the rig. nil means it did nothing.
func seedRagtime(path string, cfg config.Config) (config.Rig, *ledger.Change, error) {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return config.Rig{}, nil, fmt.Errorf("could not read Ragtime's settings %s (%w): check the file's permissions, then try again", path, err)
	}
	text := string(old)
	rig, edits := ragtimeEdits(text, cfg)
	if len(edits) == 0 {
		return rig, nil, nil
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
		if err := backupBeforeEdit(path, old, mode); err != nil {
			return rig, nil, err
		}
	}
	for _, e := range edits {
		text = iniSet(text, e.Section, [][2]string{{e.Key, e.New}})
	}
	if err := writeFileAtomic(path, []byte(text), mode); err != nil {
		return rig, nil, fmt.Errorf("could not write Ragtime's settings %s (%w): check the folder's permissions and free space, then try again", path, err)
	}
	return rig, &ledger.Change{Kind: ledger.AppConfig, Role: ledger.Support, Path: path, Edits: edits, Sum: sumOf([]byte(text))}, nil
}

// ragtimeNote says what the edits point Ragtime at.
func ragtimeNote(rig config.Rig, edits []ledger.Edit) string {
	var s []string
	for _, e := range edits {
		s = append(s, e.Key+" "+e.New)
	}
	return fmt.Sprintf("Ragtime: ports set for %s (%s); change them in Ragtime's own settings if you like", rigLabel(rig), strings.Join(s, ", "))
}
