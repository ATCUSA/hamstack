package web

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPSURL(t *testing.T) {
	cases := []struct{ host, port, uri, want string }{
		{"10.0.0.5:8443", "", "/radios?rig=hf", "https://10.0.0.5:8443/radios?rig=hf"},
		{"shack.local", "443", "/", "https://shack.local/"},
		{"shack.local:80", "8443", "/x", "https://shack.local:8443/x"},
		{"[fd00::1]:80", "443", "/", "https://[fd00::1]/"},
		{"evil.example\r\nSet-Cookie: x", "", "/", ""},
	}
	for _, c := range cases {
		if got := httpsURL(c.host, c.port, c.uri); got != c.want {
			t.Errorf("httpsURL(%q, %q, %q) = %q, want %q", c.host, c.port, c.uri, got, c.want)
		}
	}
}

// One port, both: TLS is served, plain HTTP is sent to the same address over HTTPS.
func TestPlainHTTPOnTheHTTPSPortIsRedirected(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "DASHBOARD") }))
	ts.Listener = redirectPlainHTTP(l)
	ts.StartTLS()
	defer ts.Close()
	addr := l.Addr().String()

	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get("http://" + addr + "/settings?x=1")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusPermanentRedirect || r.Header.Get("Location") != "https://"+addr+"/settings?x=1" {
		t.Fatalf("plain HTTP: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	tc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	r, err = tc.Get("https://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(b), "DASHBOARD") {
		t.Fatalf("HTTPS on the same port: %q", b)
	}
	// A request with an oversized header gets no answer (read through a 16 KB limit), and the next one still does.
	big, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(big, "GET / HTTP/1.1\r\nHost: x\r\nX-Big: "+strings.Repeat("a", 64<<10)+"\r\n\r\n")
	reply, _ := io.ReadAll(big)
	big.Close()
	if strings.Contains(string(reply), "308") {
		t.Errorf("an oversized request was answered: %.80q", reply)
	}
	if r, err := c.Get("http://" + addr + "/"); err != nil || r.StatusCode != http.StatusPermanentRedirect {
		t.Fatalf("after an oversized request: %v", err)
	} else {
		r.Body.Close()
	}
	// A client that connects and says nothing must not stop the next one.
	idle, _ := net.Dial("tcp", addr)
	defer idle.Close()
	if r, err := tc.Get("https://" + addr + "/"); err != nil {
		t.Fatalf("behind an idle connection: %v", err)
	} else {
		r.Body.Close()
	}
}

func TestPort80RedirectsToTheDashboardPort(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://shack.local/radios", nil)
	portRedirect("8443").ServeHTTP(rec, req)
	if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "https://shack.local:8443/radios" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Location"))
	}
}
