package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/distro"
)

func env(f distro.Family, root bool) Env {
	return Env{Distro: distro.Info{ID: string(f), Family: f}, Home: "/home/u", Root: root, Sudo: !root, Arch: "amd64", Jobs: 4}
}

func TestHamlibPlanPerDistro(t *testing.T) {
	cases := map[distro.Family]string{
		distro.Arch:   "sudo pacman -S --needed --noconfirm --disable-download-timeout hamlib",
		distro.Debian: "sudo apt-get install -y libhamlib-utils",
		distro.Fedora: "sudo dnf install -y hamlib",
	}
	for fam, want := range cases {
		steps, err := HamlibPlan(env(fam, false))
		if err != nil {
			t.Fatalf("%s: %v", fam, err)
		}
		last := steps[len(steps)-1].Display()
		if !strings.Contains(last, want) {
			t.Errorf("%s: got %q want %q", fam, last, want)
		}
	}
	// Debian refreshes package lists first.
	if s, _ := HamlibPlan(env(distro.Debian, false)); len(s) != 2 || !strings.Contains(s[0].Display(), "apt-get update") {
		t.Errorf("debian should update first: %+v", s)
	}
}

func TestRootNeedsNoSudo(t *testing.T) {
	steps, _ := HamlibPlan(env(distro.Debian, true))
	for _, s := range steps {
		if strings.Contains(s.Display(), "sudo") {
			t.Errorf("root plan uses sudo: %s", s.Display())
		}
	}
}

func TestNoSudoNoRoot(t *testing.T) {
	e := env(distro.Arch, false)
	e.Sudo = false
	if _, err := HamlibPlan(e); err == nil {
		t.Error("expected an error when neither root nor sudo is available")
	}
}

func TestUnsupportedDistro(t *testing.T) {
	e := env(distro.Unknown, false)
	if _, err := HamlibPlan(e); err == nil {
		t.Error("unknown distro should fail")
	}
}

func TestDirewolfUsesThePackageWhereOneExists(t *testing.T) {
	for fam, want := range map[distro.Family]string{
		distro.Debian: "sudo apt-get install -y direwolf",
		distro.Fedora: "sudo dnf install -y direwolf",
	} {
		steps, notice, err := DirewolfPlan(context.Background(), env(fam, false), false)
		if err != nil {
			t.Fatalf("%s: %v", fam, err)
		}
		if notice != "" {
			t.Errorf("%s: a package install needs no source-build disclaimer: %q", fam, notice)
		}
		if last := steps[len(steps)-1].Display(); !strings.Contains(last, want) {
			t.Errorf("%s: got %q want %q", fam, last, want)
		}
	}
}

func TestDirewolfBuildDepsForEveryDistro(t *testing.T) {
	for _, fam := range []distro.Family{distro.Arch, distro.Debian, distro.Fedora} {
		deps := direwolfBuildDeps[fam]
		joined := strings.Join(deps, " ")
		// Debian calls the ALSA development package libasound2-dev.
		for _, need := range [][]string{{"cmake"}, {"alsa", "asound"}, {"hamlib"}} {
			found := false
			for _, n := range need {
				found = found || strings.Contains(joined, n)
			}
			if !found {
				t.Errorf("%s: build deps %v lack %v", fam, deps, need)
			}
		}
	}
	n := DirewolfSourceNotice(env(distro.Arch, false), "1.8.1")
	for _, want := range []string{"1.8.1", "base-devel", "no published checksum", "/home/u/.local", "stay installed"} {
		if !strings.Contains(n, want) {
			t.Errorf("disclaimer missing %q:\n%s", want, n)
		}
	}
}

func TestDirewolfUnsupportedDistro(t *testing.T) {
	if _, _, err := DirewolfPlan(context.Background(), env(distro.Unknown, false), false); err == nil {
		t.Error("an unknown distribution has neither a package nor known build deps")
	}
}

func TestEverySourceBuildHasADisclaimer(t *testing.T) {
	e := env(distro.Debian, false)
	for name, notice := range map[string]string{
		"mercury":  MercurySourceNotice(e, "1.9.23"),
		"direwolf": DirewolfSourceNotice(e, "1.8.1"),
		"hamlib":   HamlibSourceNotice(e, "4.7.2"),
	} {
		for _, want := range []string{"compilers", "stay installed", "/home/u/.local"} {
			if !strings.Contains(notice, want) {
				t.Errorf("%s disclaimer lacks %q:\n%s", name, want, notice)
			}
		}
	}
}

// Ubuntu and Pop!_OS are the Debian family but lack some packages Debian ships (wsjtx-improved): a plan must not
// ask apt for a package the package lists do not have.
func TestAppPlanBuildsWhenTheDistributionLacksThePackage(t *testing.T) {
	pkg := catalog.Package{Name: "demo", Binary: "demo", Distro: map[string][]string{"debian": {"demo"}},
		Source: &catalog.Source{URL: "https://example.com/demo-{version}.tar.gz", Build: "make", Deps: map[string][]string{"debian": {"make"}}}}
	e := env(distro.Debian, false)
	e.Distro.Name = "Pop!_OS"
	steps, _, err := AppPlan(context.Background(), e, pkg, "1.0", false)
	if err != nil || !strings.Contains(steps[len(steps)-1].Display(), "apt-get install -y demo") {
		t.Fatalf("with no lookup the catalog's package is used: %v %+v", err, steps)
	}
	e.PkgMissing = func(name string) bool { return name == "demo" }
	steps, notice, err := AppPlan(context.Background(), e, pkg, "1.0", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		if strings.Contains(s.Display(), "install -y demo") {
			t.Errorf("asked apt for a package it does not have: %s", s.Display())
		}
	}
	if !strings.Contains(notice, "Pop!_OS has no demo package") {
		t.Errorf("the notice must say why it builds: %q", notice)
	}
	pkg.Source = nil
	if _, _, err := AppPlan(context.Background(), e, pkg, "1.0", false); err == nil || !strings.Contains(err.Error(), "Pop!_OS") {
		t.Errorf("no package and no recipe must fail before anything runs, naming the distribution: %v", err)
	}
}

func TestRunRefreshesPackageListsOnce(t *testing.T) {
	e := env(distro.Debian, true)
	a, _ := e.PkgSteps("Install a", "true")
	b, _ := e.PkgSteps("Install b", "true")
	var out strings.Builder
	if err := Run(append(a, b...), Options{DryRun: true, Out: &out}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "apt-get update"); n != 1 {
		t.Errorf("apt-get update %d times in one plan:\n%s", n, out.String())
	}
}

func TestAptPolicyMissing(t *testing.T) {
	for out, want := range map[string]bool{
		"": true, // apt has never heard of it
		"demo:\n  Installed: (none)\n  Candidate: (none)\n":                           true,
		"demo:\n  Installed: (none)\n  Candidate: 2.7.0+repack-1\n  Version table:\n": false,
	} {
		if got := aptPolicyMissing(out); got != want {
			t.Errorf("%q: missing=%v, want %v", out, got, want)
		}
	}
}

func TestFailedStepSaysWhatWasDoneAndWhatNext(t *testing.T) {
	ok := func() error { return nil }
	steps := []Step{{Desc: "Download a", Do: ok}, {Desc: "Install b", Do: func() error { return fmt.Errorf("exit status 100") }}, {Desc: "Install c", Do: ok}}
	err := Run(steps, Options{Yes: true, Out: io.Discard})
	for _, want := range []string{"step 2 (Install b) failed: exit status 100", "1 earlier step finished", "step 3 did not run", "then run it again"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
	optional := []Step{{Desc: "Try a", Optional: true, Do: func() error { return fmt.Errorf("no") }}, steps[1]}
	if err := Run(optional, Options{Yes: true, Out: io.Discard}); err == nil || strings.Contains(err.Error(), "finished") {
		t.Errorf("an optional step that failed did not finish: %v", err)
	}
	if err := Run(steps[1:2], Options{Yes: true, Out: io.Discard}); err == nil || strings.Contains(err.Error(), "stays") {
		t.Errorf("nothing finished, nothing to keep: %v", err)
	}
}

func TestAptPolicyRunsInTheCLocale(t *testing.T) {
	if cmd := aptPolicyCmd(context.Background(), "demo"); !slices.Contains(cmd.Env, "LC_ALL=C") {
		t.Errorf("apt translates its field names; env: %v", cmd.Env)
	}
}

func TestArchPackageMissingFromTheReposPointsToTheAUR(t *testing.T) {
	e := env(distro.Arch, false)
	e.PkgMissing = func(string) bool { return true }
	pkg := catalog.Package{Name: "demo", Distro: map[string][]string{"arch": {"demo"}}, AUR: []string{"demo-git"}}
	if _, _, err := AppPlan(context.Background(), e, pkg, "", false); !errors.As(err, new(ErrAUR)) {
		t.Errorf("want the AUR answer: %v", err)
	}
}

func TestPacmanMissing(t *testing.T) {
	if cmd := pacmanInfoCmd(context.Background(), "demo"); !slices.Equal(cmd.Args, []string{"pacman", "-Si", "demo"}) || !slices.Contains(cmd.Env, "LC_ALL=C") {
		t.Errorf("%v %v", cmd.Args, cmd.Env)
	}
}
