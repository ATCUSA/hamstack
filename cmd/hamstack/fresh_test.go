package main

import (
	"bufio"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/catalog"
)

func TestOfferFresher(t *testing.T) {
	old, oldInst := freshness, installedNow
	defer func() { freshness, installedNow = old, oldInst }()
	installedNow = func(catalog.Package) bool { return false }
	freshness = func(_ context.Context, p catalog.Package) freshChoice {
		switch p.Name {
		case "fldigi": // the distribution's is older
			return freshChoice{Name: p.Name, Distro: "4.1.23", Upstream: "4.2.13", CanSource: true}
		case "flmsg": // current
			return freshChoice{Name: p.Name, Distro: "4.0.24", Upstream: "4.0.24", CanSource: true}
		}
		return freshChoice{Name: p.Name, Upstream: "1.0"} // no package here: nothing to choose
	}
	ask := func(in string, yes bool) (map[string]bool, string) {
		var out bytes.Buffer
		src := offerFresher(&asker{in: bufio.NewReader(strings.NewReader(in)), out: &out}, []string{"fldigi", "flmsg", "pat", "hamlib"}, yes)
		return src, out.String()
	}
	src, out := ask("\n", false)
	if !src["fldigi"] || len(src) != 1 {
		t.Errorf("Enter takes the suggestion, the newer fldigi only: %v", src)
	}
	if !strings.Contains(out, "your distribution has 4.1.23; the newest release is 4.2.13") || strings.Contains(out, "flmsg:") {
		t.Errorf("only the stale one is asked about:\n%s", out)
	}
	if src, _ := ask("1\n", false); len(src) != 0 {
		t.Errorf("1 keeps the distribution's: %v", src)
	}
	if src, out := ask("", true); len(src) != 0 || !strings.Contains(out, "hamstack install fldigi --from-source") {
		t.Errorf("unattended: the package, and the way to the newer: %v\n%s", src, out)
	}
	if c := (freshChoice{Distro: "", Upstream: "2", CanSource: true}); c.SuggestSource() {
		t.Error("no distribution package: nothing to compare")
	}
}
