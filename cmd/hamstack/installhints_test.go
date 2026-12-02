package main

import (
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/install"
)

func TestInstallHints(t *testing.T) {
	ubuntu := install.Env{Distro: distro.Info{ID: "ubuntu", Name: "Ubuntu", Family: distro.Debian},
		PkgMissing: func(n string) bool { return n == "wsjtx-improved" }} // Ubuntu has WSJT-X, not WSJT-X Improved
	got := installHints(ubuntu, []string{"wsjtx-improved"}, nil)
	if !strings.Contains(got, "hamstack install wsjtx ") {
		t.Errorf("a failed WSJT-X Improved build points to the packaged WSJT-X:\n%s", got)
	}
	if strings.Contains(got, "--from-source") {
		t.Errorf("it was already being built:\n%s", got)
	}
	// Ragtime on x86-64 is downloaded, not built: a failed download offers the build.
	amd := install.Env{Distro: distro.Info{ID: "debian", Name: "Debian", Family: distro.Debian}, Arch: "amd64"}
	if got := installHints(amd, []string{"ragtime"}, nil); !strings.Contains(got, "hamstack install ragtime --from-source") {
		t.Errorf("a failed Ragtime download offers the build:\n%s", got)
	}
	debian := install.Env{Distro: distro.Info{ID: "debian", Name: "Debian", Family: distro.Debian}}
	if got := installHints(debian, []string{"js8call"}, nil); !strings.Contains(got, "hamstack install js8call --from-source") {
		t.Errorf("a failed package install offers the build:\n%s", got)
	}
	if got := installHints(debian, []string{"js8call"}, map[string]bool{"js8call": true}); !strings.Contains(got, "hamstack install js8call    (your distribution's package") {
		t.Errorf("a failed build offers the package:\n%s", got)
	}
}
