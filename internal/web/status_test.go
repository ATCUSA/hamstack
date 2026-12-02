package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTheStatusScreenNeedsNoLoginAndShowsNothingPrivate(t *testing.T) {
	s, ts, _ := lockSetup(t, Options{PublicStatus: func() bool { return true }})
	statusCache.Lock()
	statusCache.at = time.Time{}
	statusCache.Unlock()
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	lockPost(t, ts, club, "/api/rig/hf/set", "{}")
	anon := &http.Client{Transport: ts.Client().Transport}
	r, err := anon.Get(ts.URL + "/status")
	if err != nil || r.StatusCode != http.StatusOK {
		t.Fatalf("the screen without a login: %v %v", r, err)
	}
	r.Body.Close()
	r, _ = anon.Get(ts.URL + "/api/status")
	var v statusView
	_ = json.NewDecoder(r.Body).Decode(&v)
	r.Body.Close()
	if len(v.Rigs) != 1 || !v.Rigs[0].InUse {
		t.Errorf("whether each radio is in use: %+v", v)
	}
	b, _ := json.Marshal(v)
	for _, secret := range []string{"pass", "totp", "hash", "grant", "k0club"} { // no account names either
		if strings.Contains(strings.ToLower(string(b)), secret) {
			t.Errorf("the status shows %q: %s", secret, b)
		}
	}
	s.opt.PublicStatus = func() bool { return false }
	if r, _ := anon.Get(ts.URL + "/api/status"); r.StatusCode != http.StatusNotFound {
		t.Errorf("turned off: %d", r.StatusCode)
	}
}
