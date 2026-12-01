package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestEveryRouteHasARule(t *testing.T) {
	s := New(&fakeBackend{}, Options{Logf: func(string, ...any) {}})
	for _, rt := range s.routes() {
		if !rt.rule.public && rt.rule.min.rank() == 0 {
			t.Errorf("%s has no rule (it would refuse everyone)", rt.pattern)
		}
	}
	if s.guard(rule{}, func(w http.ResponseWriter, r *http.Request) { t.Error("an empty rule let a request through") }) == nil {
		t.Fatal("no handler")
	}
}

type profileBackend struct{ *fakeBackend }

func (profileBackend) ProfilesOf(kind, name string) []string {
	if kind == "service" && name == "mercury@hf" {
		return []string{"rig:hf"}
	}
	return []string{"rig:hf", "rig:packet"} // a radio program affects every rig
}

func TestGrantsPerRigAndThroughGroups(t *testing.T) {
	pwf := filepath.Join(t.TempDir(), "web-password")
	h, _ := HashPassword("owner-pass")
	_ = SavePasswordHash(pwf, h)
	for _, n := range []string{"k0club", "k0eoc"} {
		if err := AddAccount(pwf, n, Member, n+"-pass"); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetGrant(pwf, "k0club", "rig:hf", Operate); err != nil {
		t.Fatal(err)
	}
	if err := SetGroup(pwf, "eoc", []string{"k0eoc"}); err != nil {
		t.Fatal(err)
	}
	if err := SetGrant(pwf, "@eoc", "rig:packet", Operate); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][3]string{{"nobody", "rig:hf", "operate"}, {"k0club", "rig hf", "operate"}, {"k0club", "rig:hf", "compose"}, {"@nogroup", "*", "operate"}} {
		if err := SetGrant(pwf, bad[0], bad[1], Access(bad[2])); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	s := New(profileBackend{&fakeBackend{}}, Options{PasswordFile: pwf, Logf: func(string, ...any) {}})
	ts := newTLS(t, s)
	club, _ := loginAs(t, ts, "k0club", "k0club-pass")
	eoc, _ := loginAs(t, ts, "k0eoc", "k0eoc-pass")
	for _, c := range []struct {
		who  *http.Client
		path string
		ok   bool
	}{
		{club, "/api/rig/hf/set", true}, {club, "/api/rig/packet/set", false}, {club, "/api/service/mercury@hf/restart", true},
		{eoc, "/api/rig/packet/set", true}, {eoc, "/api/rig/hf/set", false}, // through its group
		{club, "/api/app/wsjtx/start", false}, // a radio program needs every rig it affects
		{eoc, "/api/rig/hf/abort", true},      // anyone may stop a transmission
	} {
		got := post(t, ts, c.who, c.path)
		if (got != http.StatusForbidden) != c.ok {
			t.Errorf("%s: %d, allowed want %v", c.path, got, c.ok)
		}
	}
	// Removing the group takes its grants with it.
	if err := SetGroup(pwf, "eoc", nil); err != nil {
		t.Fatal(err)
	}
	if got := post(t, ts, eoc, "/api/rig/packet/set"); got != http.StatusForbidden {
		t.Errorf("the group's grant is gone: %d", got)
	}
}

func newTLS(t *testing.T, s *Server) *httptest.Server {
	ts := httptest.NewTLSServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}
