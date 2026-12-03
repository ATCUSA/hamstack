package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/install"
	"github.com/ATCUSA/hamstack/internal/versions"
)

// freshChoice is how a program could be installed: the version the distribution would install now, upstream's newest
// release, and whether hamstack can build that from source.
type freshChoice struct {
	Name, Distro, Upstream string
	CanSource              bool
}

// SuggestSource says the distribution's package is older than upstream's release and a source build can have it.
func (c freshChoice) SuggestSource() bool {
	return c.CanSource && c.Distro != "" && c.Upstream != "" && versions.Compare(c.Distro, c.Upstream) < 0
}

func (c freshChoice) String() string {
	or := func(v, none string) string {
		if v == "" {
			return none
		}
		return v
	}
	s := "distribution " + or(c.Distro, "none") + " · upstream " + or(c.Upstream, "unknown")
	if c.CanSource {
		s += " · or built from source"
	}
	return s
}

// freshness looks a program up when it is being chosen (not before: the update check leaves programs that are not
// installed alone, to spare GitHub's limits). A variable so a test can supply it.
var freshness = func(ctx context.Context, p catalog.Package) freshChoice {
	fam := distro.Detect().Family
	c := freshChoice{Name: p.Name, CanSource: canBuildFromSource(p.Name)}
	for _, n := range p.Distro[string(fam)] {
		if v := distroCandidate(fam, n); v != "" {
			c.Distro = v
			break
		}
	}
	if v, err := versions.Latest(ctx, p); err == nil {
		c.Upstream = v
	}
	return c
}

// installedNow is versions.FindInstalled as a yes or no; a variable for tests.
var installedNow = func(p catalog.Package) bool { return versions.FindInstalled(p) != nil }

// offerFresher asks, for each program to be installed whose distribution package is older than upstream's release,
// which to install: the newer one, built from source, is the suggestion. hamlib and Direwolf are left to setup's own
// offer, which knows when a radio needs the newer hamlib. Unattended, the distribution's package is kept.
func offerFresher(a *asker, names []string, yes bool) map[string]bool {
	src := map[string]bool{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, n := range names {
		p, ok := catalog.ByName(n)
		if !ok || n == install.Hamlib || n == "direwolf" || installedNow(p) {
			continue
		}
		c := freshness(ctx, p)
		if !c.SuggestSource() {
			continue
		}
		fmt.Fprintf(a.out, "\n%s: your distribution has %s; the newest release is %s.\n", n, c.Distro, c.Upstream)
		if yes {
			fmt.Fprintf(a.out, "Using the distribution's package (unattended). For the newest: hamstack install %s --from-source\n", n)
			continue
		}
		fmt.Fprintf(a.out, "  1) the distribution's %s: quick, and updated with the rest of the system\n", c.Distro)
		fmt.Fprintf(a.out, "  2) build %s from source: newer; slower, installs compilers (suggested)\n", c.Upstream)
		ans, _ := a.line("Choose [2]: ")
		if strings.TrimSpace(ans) != "1" {
			src[n] = true
		}
	}
	return src
}

// freshNote is the dashboard's line about a program's versions in its install plan.
func freshNote(name string) string {
	p, ok := catalog.ByName(name)
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := freshness(ctx, p)
	note := "Versions: " + c.String() + "\n"
	if c.SuggestSource() {
		note += fmt.Sprintf("Your distribution's %s is older than %s: \"Build from source\" installs the newer one.\n", c.Distro, c.Upstream)
	}
	return note
}
