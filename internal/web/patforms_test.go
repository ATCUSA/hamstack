package web

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Pat's form windows are sandboxed, so the browser sends neither the dashboard's login nor Pat's own forminstance
// cookie when one is submitted. A pass made while the window is opened stands in for both, for the form only.
func TestPatFormWindowSubmitsWithoutTheLoginCookie(t *testing.T) {
	pat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/mailbox/") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<img src='https://example.com/?action="/api/form?'><a href="/api/form?x">a</a>`+
				`<form method="post" action="/api/form?in-reply-to=x&amp;template=y"><p>/api/form?</p></form>`+r.Header.Get("Range"))
			return
		}
		if r.URL.Path == "/api/forms" && !r.URL.Query().Has(formParam) {
			t.Error("Pat needs the pass when a form opens: it builds the submit address from the query")
		}
		if r.Method == http.MethodPost && r.URL.Query().Has(formParam) {
			t.Error("the pass is not sent on to Pat")
		}
		fmt.Fprintf(w, "PAT %s %s [%s]", r.Method, r.URL.Path, r.Header.Get("Cookie"))
	}))
	defer pat.Close()
	s, _, _ := accountsSetup(t, map[string]Level{"k1abc": Admin})
	h := s.pageRelay(ModemPage{Name: "pat", Title: "Pat (K0TEST)", Target: pat.Listener.Addr().(*net.TCPAddr).Port, Profiles: []string{"station:k0test"}, Pat: true}, "443")
	s.mu.Lock()
	s.sessions[hashToken("tok")] = time.Now().Add(time.Hour)
	s.mu.Unlock()
	do := func(method, path string, cookies ...*http.Cookie) (*http.Response, string) {
		req := httptest.NewRequest(method, "https://127.0.0.1:9080"+path, nil)
		req.Header.Set("Origin", "null")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		res := rec.Result()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	login, instance := &http.Cookie{Name: cookieName, Value: "tok"}, &http.Cookie{Name: "forminstance", Value: "42"}

	res, _ := do("GET", "/api/forms?template=a.txt", login, instance)
	if res.StatusCode != http.StatusSeeOther || len(res.Cookies()) != 1 {
		t.Fatalf("opening a form: %d %v", res.StatusCode, res.Cookies())
	}
	pass := res.Cookies()[0]
	if !pass.Secure || !pass.HttpOnly || pass.SameSite != http.SameSiteNoneMode {
		t.Errorf("pass cookie: %+v", pass)
	}
	to, _ := url.Parse(res.Header.Get("Location"))
	q := to.Query()
	if q.Get("template") != "a.txt" || q.Get(formParam) != pass.Value {
		t.Fatalf("redirect: %s", to)
	}
	if res, body := do("GET", to.RequestURI(), login, instance); res.StatusCode != 200 || !strings.HasPrefix(body, "PAT GET /api/forms") {
		t.Fatalf("the form window: %d %s", res.StatusCode, body)
	}
	// Only a hash of the login is kept (as in the sessions file), and reopening a form makes no second pass.
	if res, _ := do("GET", "/api/forms?template=b.txt", login, instance); res.Cookies()[0].Value != pass.Value {
		t.Error("the same compose window gets the same pass")
	}
	s.mu.Lock()
	if len(s.formPasses) != 1 || s.formPasses[pass.Value].login != hashToken("tok") {
		t.Errorf("passes: %+v", s.formPasses)
	}
	s.mu.Unlock()
	for i := range 2 * maxFormPasses {
		do("GET", "/api/forms?template=a.txt", login, &http.Cookie{Name: "forminstance", Value: fmt.Sprint(1000 + i)})
	}
	s.mu.Lock()
	if len(s.formPasses) != maxFormPasses {
		t.Errorf("passes are capped: %d", len(s.formPasses))
	}
	s.mu.Unlock()
	res, _ = do("GET", "/api/forms?template=a.txt", login, instance) // the first was the oldest, so it has gone
	pass = res.Cookies()[0]
	to, _ = url.Parse(res.Header.Get("Location"))
	q = to.Query()
	submit := "/api/form?" + q.Encode()
	res, body := do("POST", submit, &http.Cookie{Name: "forminstance", Value: "forged"})
	if res.StatusCode != 200 || body != "PAT POST /api/form [forminstance=42]" {
		t.Errorf("submit: %d %s", res.StatusCode, body)
	}
	for _, path := range []string{"/api/forms/Test/x.css", "/dist/js/template.js"} {
		if res, body := do("GET", path, pass); res.StatusCode != 200 || strings.Contains(body, pass.Value) {
			t.Errorf("asset %s: %d %s", path, res.StatusCode, body)
		}
	}
	// Any website can make a browser send the cookie: it opens nothing but the form's own files.
	for _, c := range [][2]string{{"POST", "/api/form?template=a.txt"}, {"POST", "/api/connect?" + q.Encode()}, {"GET", "/api/form?" + q.Encode()},
		{"GET", "/api/mailbox/in"}, {"GET", "/api/forms?template=a.txt"}, {"GET", "/dist/../api/config"}, {"GET", "/dist/%2e%2e/api/config"}, {"POST", "/dist/x"}} {
		if res, _ := do(c[0], c[1], pass); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("pass on %s %s: %d", c[0], c[1], res.StatusCode)
		}
	}
	// A reply form inside a received message: Pat builds its address itself, so the relay adds the pass to it. The
	// compose window's forminstance is set only after the form's window opens.
	req := httptest.NewRequest("GET", "https://127.0.0.1:9080/api/mailbox/in/MID/f.xml?rendertohtml=true", nil)
	req.AddCookie(login)
	req.Header.Set("Range", "bytes=0-10")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	replyPass, body := rec.Result().Cookies()[0].Value, rec.Body.String()
	want := `<img src='https://example.com/?action="/api/form?'><a href="/api/form?x">a</a>` +
		`<form method="post" action="/api/form?` + formParam + "=" + replyPass + `&amp;in-reply-to=x&amp;template=y"><p>/api/form?</p></form>`
	if rec.Code != 200 || body != want {
		t.Errorf("reply form: only Pat's own submit gets the pass, from a whole answer:\n%d %s", rec.Code, body)
	}
	do("GET", "/api/form", login, &http.Cookie{Name: "forminstance", Value: "77"})
	reply := "/api/form?" + formParam + "=" + replyPass + "&in-reply-to=x&template=y"
	if res, body := do("POST", reply); res.StatusCode != 200 || body != "PAT POST /api/form [forminstance=77]" {
		t.Errorf("reply submit: %d %s", res.StatusCode, body)
	}
	// A later compose window changes the cookie: a form already open keeps its own.
	do("GET", to.RequestURI(), login, &http.Cookie{Name: "forminstance", Value: "88"})
	if _, body := do("POST", submit); body != "PAT POST /api/form [forminstance=42]" {
		t.Errorf("a form keeps its compose window: %s", body)
	}
	// Another station's Pat answers on the same page.
	other := s.pageRelay(ModemPage{Name: "pat", Target: pat.Listener.Addr().(*net.TCPAddr).Port, Profiles: []string{"station:k1abc"}, Pat: true}, "443")
	rec = httptest.NewRecorder()
	other.ServeHTTP(rec, httptest.NewRequest("POST", "https://127.0.0.1:9080"+submit, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("another station's page: %d", rec.Code)
	}
	if got := writeFormPass([]byte(strings.Repeat("x", 10)+"<p"), "T"); string(got) != strings.Repeat("x", 10)+"<p" {
		t.Errorf("an unfinished tag is kept: %q", got)
	}
	s.mu.Lock()
	delete(s.sessions, hashToken("tok"))
	s.mu.Unlock()
	if res, _ := do("POST", submit); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("after logout: %d", res.StatusCode)
	}
	if res, _ := do("GET", "/dist/js/template.js", pass); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("asset after logout: %d", res.StatusCode)
	}
}
