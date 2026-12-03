package web

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// Every page carries the same navigation, marks its own entry, and brings what it needs.
func TestPagesRenderWithNavigation(t *testing.T) {
	ts, c := setup(t, &fakeBackend{})
	login(t, ts, c, "secret-pass")
	want := map[string][]string{
		"/":         {`id="rig-section"`, `id="glance"`},
		"/apps":     {`id="apps"`, `id="installed"`, `id="remote-checks"`},
		"/services": {`id="services"`},
		"/updates":  {`id="manage-nav"`, `"Updates,Programs,System,Maintenance"`},
		"/settings": {`id="manage-nav"`, `"Rigs,Sites,Stations,Apps,Devices,Settings,Network,Remote access,Accounts,GPS,Doctor,Support"`},
	}
	for path, needles := range want {
		r, err := c.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		page := string(b)
		if r.StatusCode != http.StatusOK {
			t.Errorf("%s: %d %s", path, r.StatusCode, page)
			continue
		}
		for _, n := range needles {
			if !strings.Contains(page, n) {
				t.Errorf("%s lacks %s", path, n)
			}
		}
		for _, p := range pagesList {
			if !strings.Contains(page, `href="`+p.Path+`"`) {
				t.Errorf("%s: no link to %s", path, p.Path)
			}
		}
		if strings.Count(page, `aria-current="page"`) != 1 || !strings.Contains(page, `<a href="`+path+`" class="on" aria-current="page">`) {
			t.Errorf("%s must mark exactly its own navigation entry", path)
		}
	}
	if r, _ := c.Get(ts.URL + "/nope"); r.StatusCode != http.StatusNotFound && r.StatusCode != http.StatusSeeOther {
		t.Errorf("an unknown page: %d", r.StatusCode)
	}
}

// The rig forms take their modems from the server's list (config.ModemChoices), not a list of their own that can
// lack one.
func TestRigFormsUseTheServersModemList(t *testing.T) {
	page, err := pages.ReadFile("page/management.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, own := range []string{`["mercury","Mercury"]`, `["data2g","Data2G"]`, `["direwolf","Direwolf"]`, `"Control only"]`} {
		if strings.Contains(string(page), own) {
			t.Errorf("management.html lists modems itself (%s)", own)
		}
	}
}

// Doctor cannot run "hamstack data2g password" itself: its button must open the Radios page's dialog.
func TestDoctorLinksToData2GPasswordDialog(t *testing.T) {
	for file, want := range map[string]string{
		"page/management.html": `r.Fix.match(/hamstack data2g password (\S+)/)))+"set=data2g-password"`, // the rig Doctor names
		"page/radios.html":     `get("set") === "data2g-password"`,
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s does not contain %q", file, want)
		}
	}
}
