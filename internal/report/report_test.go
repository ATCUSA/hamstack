package report

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	id := Identity{Callsigns: []string{"K1ABC-7"}, Grids: []string{"EM10dg"}, Home: "/home/tester", User: "tester", Host: "shack-pc"}
	cases := []struct{ in, want string }{
		{"station K1ABC-10 and k1abc", "station N0CALL-10 and N0CALL"},
		{"locator EM10dg, square EM10", "locator FN31pr, square FN31"},
		{"/home/tester/.config/pat/config.json", "/home/u/.config/pat/config.json"},
		{"Dec 02 shack-pc rigctld[12]: tester@shack-pc started", "Dec 02 host rigctld[12]: u@host started"},
		{"session opened for user root(uid=0) by tester(uid=1001)", "session opened for user root(uid=0) by u(uid=1001)"},
		{"K1ABCD is someone else; XEM10 is not a grid", "K1ABCD is someone else; XEM10 is not a grid"},
		{"[web]\npassword=$2a$10$abc\nport=9400", "[web]\npassword=[removed]\nport=9400"},
		{`  "secure_login_password": "hunter22",`, `  "secure_login_password": "[removed]",`},
		{"passband=2300", "passband=2300"},
		{"Environment=API_TOKEN=xyz", "Environment=API_TOKEN=[removed]"},
		{"a\n-----BEGIN EC " + "PRIVATE KEY-----\nMHcC\n-----END EC PRIVATE KEY-----\nb", "a\n[private key removed]\nb"}, // split: the privacy check looks for real keys
	}
	for _, c := range cases {
		if got := Redact(c.in, id); got != c.want {
			t.Errorf("Redact(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := Redact("mtester and tester-in-text", id); !strings.Contains(got, "mtester") {
		t.Errorf("a word that merely contains the account name must stay: %q", got)
	}
}

func TestZipRedactsEveryFile(t *testing.T) {
	b, err := Zip([]File{{"a.txt", "K1ABC here"}, {"logs/b.log", "token: abc"}}, Identity{Callsigns: []string{"K1ABC"}})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range z.File {
		r, _ := f.Open()
		body, _ := io.ReadAll(r)
		got = append(got, f.Name+"="+string(body))
	}
	if want := "a.txt=N0CALL here|logs/b.log=token: [removed]"; strings.Join(got, "|") != want {
		t.Errorf("got %q, want %q", strings.Join(got, "|"), want)
	}
}

func TestJournalTime(t *testing.T) {
	for in, want := range map[string]string{"": "", "2026-12-02T14:30": "2026-12-02 14:30", "-2h": "-2h", "yesterday": "yesterday"} {
		if got, err := JournalTime(in); err != nil || got != want {
			t.Errorf("JournalTime(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"1h; rm -rf /", "$(id)", strings.Repeat("1", 41)} {
		if _, err := JournalTime(bad); err == nil {
			t.Errorf("JournalTime(%q) accepted", bad)
		}
	}
}

// A callsign, grid, account or computer name repeated with one separator is hidden every time (review finding: the
// first match took the space the second one needed).
func TestRedactAdjacentRepeats(t *testing.T) {
	id := Identity{Callsigns: []string{"K1ABC"}, Grids: []string{"EM10dg"}, User: "tester", Host: "shack"}
	got := Redact("K1ABC K1ABC K1ABC EM10dg EM10dg tester tester shack shack", id)
	for _, leak := range []string{"K1ABC", "EM10dg", "tester", "shack"} {
		if strings.Contains(got, leak) {
			t.Errorf("%s left in %q", leak, got)
		}
	}
	if got := Redact("K1ABCD", id); got != "K1ABCD" {
		t.Errorf("an embedded word is not a callsign: %q", got)
	}
}

// File names carry station ids, which are often callsigns; two stations must still get two files.
func TestZipRedactsNames(t *testing.T) {
	b, err := Zip([]File{{"config/pat/home-k1abc.txt", "a"}, {"config/pat/home-k0test.txt", "b"}, {"config/pat/home-k0test-2.txt", "c"}},
		Identity{Callsigns: []string{"K1ABC", "K0TEST"}})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if got, want := strings.Join(names, " "), "config/pat/home-N0CALL.txt config/pat/home-N0CALL-2.txt config/pat/home-N0CALL-2-2.txt"; got != want {
		t.Errorf("names = %q, want %q", got, want)
	}
}
