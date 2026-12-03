// Package activity turns what someone wants to do on the air into what hamstack sets up: the first run asks for
// activities (FT8, Winlink, packet...), not for programs, so no one program or modem is the default.
package activity

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ATCUSA/hamstack/internal/config"
)

// Activity is one thing to do with the station.
type Activity struct {
	ID, Label string
	Programs  []string // catalog programs it installs; a modem and Pat come through the layout instead
}

// All, in the order they are offered.
var All = []Activity{
	{"ft8", "FT8, FT4 and other weak-signal modes (WSJT-X)", []string{"wsjtx-improved"}},
	{"js8", "JS8 keyboard chat and messages (JS8Call)", []string{"js8call"}},
	{"fldigi", "Keyboard modes: PSK31, RTTY, Olivia... with forms and files (fldigi, flmsg, flamp)", []string{"fldigi", "flmsg", "flamp"}},
	{"winlink", "Winlink email (Pat), over the radio or the internet", nil},
	{"packet", "VHF/UHF packet and APRS (Direwolf, Xastir)", []string{"xastir"}},
	{"rigctl", "Rig control for other programs (rigctld)", nil},
}

// Modem is a way for Pat to reach Winlink. Listed in alphabetical order, none preselected: the choice depends on the
// gateways near you and the station at the other end.
type Modem struct{ ID, Label string }

// Internet is Winlink over the internet (telnet), with no radio modem.
const Internet = "internet"

// WinlinkModems are the choices; with no radio, only the internet.
func WinlinkModems(radio bool) []Modem {
	if !radio {
		return []Modem{{Internet, "over the internet (no radio)"}}
	}
	return []Modem{
		{config.Ardopcf, "ARDOP (ardopcf): HF, open source; many Winlink gateways accept ARDOP"},
		{config.Data2G, "Data2G: fast HF data; the station at the other end needs Data2G"},
		{config.Direwolf, "VHF/UHF packet (Direwolf): a local packet gateway"},
		{config.Mercury, "Mercury: HF, open source; the other end needs Mercury"},
		{config.Xara, "xara: HF, VARA-compatible; reaches VARA HF gateways"},
		{Internet, "over the internet (no radio modem)"},
	}
}

// Plan is what a choice of activities sets up.
type Plan struct {
	Rig      bool     // a rig for the radio (with rig control when the radio has CAT)
	Modem    string   // the rig's modem, "" for none
	Pat      bool     // Winlink
	Programs []string // programs beyond the rig's and Pat's own
	Notes    []string // what could not be combined, for the person
}

// Resolve plans ids (activity IDs) on a station with or without a radio; modem is the Winlink choice (required
// with winlink and a radio).
func Resolve(ids []string, radio bool, modem string) (Plan, error) {
	var p Plan
	want := map[string]bool{}
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" {
			continue
		}
		a, ok := find(id)
		if !ok {
			return p, fmt.Errorf("unknown activity %q (%s)", id, strings.Join(IDs(), ", "))
		}
		want[id] = true
		for _, prog := range a.Programs {
			if !slices.Contains(p.Programs, prog) {
				p.Programs = append(p.Programs, prog)
			}
		}
	}
	if len(want) == 0 {
		return p, fmt.Errorf("choose at least one activity (%s)", strings.Join(IDs(), ", "))
	}
	p.Rig = radio
	if want["winlink"] {
		p.Pat = true
		valid := slices.ContainsFunc(WinlinkModems(radio), func(m Modem) bool { return m.ID == modem })
		switch {
		case modem == "" && !radio:
			modem = Internet
		case modem == "":
			return p, fmt.Errorf("Winlink: choose how it reaches Winlink (%s)", modemIDs(radio))
		case !valid:
			return p, fmt.Errorf("Winlink: %q is not one of %s", modem, modemIDs(radio))
		}
		if modem != Internet {
			p.Modem = modem
		}
	}
	if want["packet"] && radio {
		switch p.Modem {
		case "", config.Direwolf:
			p.Modem = config.Direwolf
		default: // one modem per radio
			p.Notes = append(p.Notes, fmt.Sprintf("packet and APRS need Direwolf, and this radio runs %s for Winlink: add a second radio for packet later (hamstack rig add)", p.Modem))
		}
	}
	if !radio {
		for _, id := range []string{"ft8", "js8", "fldigi", "packet", "rigctl"} {
			if want[id] {
				p.Notes = append(p.Notes, "no radio: the programs are installed; add the radio later to use them on the air (hamstack setup, or the dashboard's Radios)")
				break
			}
		}
	}
	return p, nil
}

// IDs lists the activity IDs.
func IDs() []string {
	var out []string
	for _, a := range All {
		out = append(out, a.ID)
	}
	return out
}

func find(id string) (Activity, bool) {
	for _, a := range All {
		if a.ID == id {
			return a, true
		}
	}
	return Activity{}, false
}

func modemIDs(radio bool) string {
	var out []string
	for _, m := range WinlinkModems(radio) {
		out = append(out, m.ID)
	}
	return strings.Join(out, ", ")
}
