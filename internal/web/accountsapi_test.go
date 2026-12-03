package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func accountsCall(t *testing.T, ts *httptest.Server, c *http.Client, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+"/api/accounts", strings.NewReader(body))
	req.Header.Set("X-Hamstack", "1")
	req.Header.Set("Origin", ts.URL)
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(r.Body).Decode(&out)
	return r.StatusCode, out
}

func TestAccountsTabWhoSeesAndChangesWhat(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member, "k1abc": Admin, "k0eoc": Owner})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	admin, _ := loginAs(t, ts, "k1abc", "k1abc-pass")

	var st accountsState
	r, _ := member.Get(ts.URL + "/api/accounts")
	_ = json.NewDecoder(r.Body).Decode(&st)
	r.Body.Close()
	if st.Me.Name != "k0club" || st.Me.Level != Member || st.Accounts != nil {
		t.Errorf("a member sees only itself: %+v", st)
	}
	r, _ = admin.Get(ts.URL + "/api/accounts")
	st = accountsState{}
	_ = json.NewDecoder(r.Body).Decode(&st)
	r.Body.Close()
	if len(st.Accounts) != 4 {
		t.Errorf("an admin sees every account: %+v", st)
	}

	if code, _ := accountsCall(t, ts, admin, `{"action":"add","name":"k0test","level":"member","password":"k0test-pass"}`); code != http.StatusPreconditionRequired {
		t.Errorf("every change asks for one's own password: %d", code)
	}
	if code, _ := accountsCall(t, ts, admin, `{"action":"add","name":"k0test","level":"member","password":"k0test-pass","current":"wrong"}`); code != http.StatusForbidden {
		t.Errorf("a wrong own password: %d", code)
	}
	for body, want := range map[string]int{
		`{"action":"add","name":"k0test","level":"member","password":"k0test-pass","current":"k0club-pass"}`: http.StatusForbidden, // members add no one
	} {
		if code, _ := accountsCall(t, ts, member, body); code != want {
			t.Errorf("member %s: %d", body, code)
		}
	}
	for body, want := range map[string]int{
		`{"action":"add","name":"k0test","level":"member","password":"k0test-pass","current":"k1abc-pass"}`: http.StatusOK,
		`{"action":"add","name":"k0new","level":"owner","password":"k0new-pass1","current":"k1abc-pass"}`:   http.StatusForbidden, // no new owners from an admin
		`{"action":"remove","name":"k0eoc","current":"k1abc-pass"}`:                                         http.StatusForbidden, // nor touching an owner
		`{"action":"level","name":"k0club","level":"owner","current":"k1abc-pass"}`:                         http.StatusForbidden,
		`{"action":"remove","name":"k1abc","current":"k1abc-pass"}`:                                         http.StatusForbidden, // not oneself
		`{"action":"password","name":"owner","password":"stolen-pass","current":"k1abc-pass"}`:              http.StatusForbidden,
		`{"action":"2fa-off","name":"k0club","current":"k1abc-pass"}`:                                       http.StatusForbidden, // resetting it is an owner's
		`{"action":"level","name":"k0club","level":"admin","current":"k1abc-pass"}`:                         http.StatusOK,
	} {
		if code, out := accountsCall(t, ts, admin, body); code != want {
			t.Errorf("admin %s: %d %v", body, code, out)
		}
	}
	if all, _ := LoadAccounts(pwf); len(all) != 5 {
		t.Errorf("one account added: %d", len(all))
	}
	// One's own password: the login made with the old one ends.
	if code, _ := accountsCall(t, ts, member, `{"action":"password","password":"new-member-pass","current":"k0club-pass"}`); code != http.StatusOK {
		t.Fatalf("own password: %d", code)
	}
}

func TestSettingUpTwoFactorFromTheDashboard(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	code, out := accountsCall(t, ts, member, `{"action":"2fa-begin","current":"k0club-pass"}`)
	res, _ := out["result"].(map[string]any)
	secret, _ := res["secret"].(string)
	if code != http.StatusOK || secret == "" || !strings.HasPrefix(res["uri"].(string), "otpauth://totp/") || !strings.HasPrefix(res["qr"].(string), "data:image/png;base64,") {
		t.Fatalf("begin: %d %v", code, out)
	}
	if all, _ := LoadAccounts(pwf); all[1].TOTP != "" {
		t.Fatal("nothing is saved before a right code")
	}
	if code, _ := accountsCall(t, ts, member, `{"action":"2fa-confirm","code":"000000","current":"k0club-pass"}`); code != http.StatusBadRequest {
		t.Errorf("a wrong code: %d", code)
	}
	right, _ := TOTPCode(secret, time.Now())
	code, out = accountsCall(t, ts, member, `{"action":"2fa-confirm","code":"`+right+`","current":"k0club-pass"}`)
	res, _ = out["result"].(map[string]any)
	if codes, _ := res["recovery"].([]any); code != http.StatusOK || len(codes) != 8 {
		t.Fatalf("confirm: %d %v", code, out)
	}
	if all, _ := LoadAccounts(pwf); all[1].TOTP != secret {
		t.Error("saved after the right code")
	}
	if got := loginCode(t, ts, "k0club", "k0club-pass", ""); got != http.StatusUnauthorized {
		t.Errorf("the next login asks for a code: %d", got)
	}
}

func TestGrantsAndGroupsFromTheDashboard(t *testing.T) {
	_, ts, pwf := accountsSetup(t, map[string]Level{"k0club": Member, "k1abc": Admin})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	admin, _ := loginAs(t, ts, "k1abc", "k1abc-pass")
	if code, _ := accountsCall(t, ts, member, `{"action":"grant","to":"k0club","profile":"*","current":"k0club-pass"}`); code != http.StatusForbidden {
		t.Errorf("a member grants itself nothing: %d", code)
	}
	for _, body := range []string{
		`{"action":"group","name":"eoc","members":["K0CLUB"],"current":"k1abc-pass"}`,
		`{"action":"grant","to":"@eoc","profile":"rig:hf","current":"k1abc-pass"}`,
	} {
		if code, out := accountsCall(t, ts, admin, body); code != http.StatusOK {
			t.Fatalf("%s: %d %v", body, code, out)
		}
	}
	groups, grants, _ := LoadAccess(pwf)
	if len(groups) != 1 || groups[0].Members[0] != "k0club" || len(grants) != 1 || grants[0].To != "@eoc" {
		t.Fatalf("%+v %+v", groups, grants)
	}
	var st accountsState
	r, _ := admin.Get(ts.URL + "/api/accounts")
	_ = json.NewDecoder(r.Body).Decode(&st)
	r.Body.Close()
	if len(st.Groups) != 1 || len(st.Grants) != 1 {
		t.Errorf("an admin sees groups and grants: %+v", st)
	}
	if code, _ := accountsCall(t, ts, admin, `{"action":"revoke","to":"@eoc","profile":"rig:hf","current":"k1abc-pass"}`); code != http.StatusOK {
		t.Error("revoke")
	}
	if _, grants, _ := LoadAccess(pwf); len(grants) != 0 {
		t.Errorf("revoked: %+v", grants)
	}
}

func (*fakeBackend) Report(r ReportRequest) ([]byte, error) {
	return []byte("ZIP:" + r.Since + ":" + r.What), nil
}

// The report holds every service's log and config: an admin's, like the services themselves.
func TestReportIsForAdmins(t *testing.T) {
	_, ts, _ := accountsSetup(t, map[string]Level{"k0club": Member, "k1abc": Admin})
	member, _ := loginAs(t, ts, "k0club", "k0club-pass")
	admin, _ := loginAs(t, ts, "k1abc", "k1abc-pass")
	post := func(c *http.Client, hdr bool) *http.Response {
		req, _ := http.NewRequest("POST", ts.URL+"/api/report", strings.NewReader(`{"since":"-2h","what":"no audio"}`))
		if hdr {
			req.Header.Set("X-Hamstack", "1")
		}
		r, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := post(member, true); r.StatusCode != http.StatusForbidden {
		t.Fatalf("a member: %d", r.StatusCode)
	}
	if r := post(admin, false); r.StatusCode != http.StatusForbidden {
		t.Fatalf("without the dashboard's header (another site's form): %d", r.StatusCode)
	}
	r := post(admin, true)
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != http.StatusOK || string(b) != "ZIP:-2h:no audio" || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("an admin: %d %q %v", r.StatusCode, b, r.Header)
	}
}
