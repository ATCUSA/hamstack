package activity

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/catalog"
)

func TestResolve(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ids    []string
		radio  bool
		modem  string
		want   Plan
		errHas string
	}{
		{name: "FT8 only: a rig, no modem, no Pat", ids: []string{"ft8"}, radio: true,
			want: Plan{Rig: true, Programs: []string{"wsjtx-improved"}}},
		{name: "Winlink needs a modem choice with a radio", ids: []string{"winlink"}, radio: true, errHas: "choose how"},
		{name: "Winlink over ARDOP", ids: []string{"winlink"}, radio: true, modem: "ardopcf",
			want: Plan{Rig: true, Modem: "ardopcf", Pat: true}},
		{name: "Winlink over the internet with a radio: no modem", ids: []string{"winlink", "ft8"}, radio: true, modem: Internet,
			want: Plan{Rig: true, Pat: true, Programs: []string{"wsjtx-improved"}}},
		{name: "no radio: Winlink over the internet", ids: []string{"winlink"},
			want: Plan{Pat: true}},
		{name: "no radio: a radio modem is refused", ids: []string{"winlink"}, modem: "mercury", errHas: "not one of"},
		{name: "packet and Winlink share Direwolf", ids: []string{"packet", "winlink"}, radio: true, modem: "direwolf",
			want: Plan{Rig: true, Modem: "direwolf", Pat: true, Programs: []string{"xastir"}}},
		{name: "packet with an HF Winlink modem: one modem per radio, said", ids: []string{"winlink", "packet"}, radio: true, modem: "xara",
			want: Plan{Rig: true, Modem: "xara", Pat: true, Programs: []string{"xastir"},
				Notes: []string{"packet and APRS need Direwolf, and this radio runs xara for Winlink: add a second radio for packet later (hamstack rig add)"}}},
		{name: "nothing chosen", ids: nil, errHas: "at least one"},
		{name: "unknown", ids: []string{"ft9"}, errHas: "unknown activity"},
	} {
		got, err := Resolve(tc.ids, tc.radio, tc.modem)
		if tc.errHas != "" {
			if err == nil || !strings.Contains(err.Error(), tc.errHas) {
				t.Errorf("%s: err %v, want %q", tc.name, err, tc.errHas)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
	}
}

func TestActivityProgramsAreInTheCatalog(t *testing.T) {
	for _, a := range All {
		for _, p := range a.Programs {
			if _, ok := catalog.ByName(p); !ok {
				t.Errorf("%s: %s is not in the catalog", a.ID, p)
			}
		}
	}
}
