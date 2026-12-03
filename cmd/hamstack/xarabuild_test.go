package main

import (
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/config"
)

// xara's registered build: added to a copy of the recipe when the config or install --registered asks; the shared
// catalog entry never changes.
func TestXaraRegisteredBuild(t *testing.T) {
	p, _ := catalog.ByName(config.Xara)
	plain := strings.Join(p.Source.Args, " ")
	if got := withBuildOptions(p, config.Config{}); strings.Join(got.Source.Args, " ") != plain {
		t.Errorf("off: %v", got.Source.Args)
	}
	got := withBuildOptions(p, config.Config{XaraRegisteredBuild: true})
	if strings.Join(got.Source.Args, " ") != plain+" --features registered" {
		t.Errorf("on: %v", got.Source.Args)
	}
	off := false
	buildRegistered = &off
	defer func() { buildRegistered = nil }()
	if got := withBuildOptions(p, config.Config{XaraRegisteredBuild: true}); strings.Join(got.Source.Args, " ") != plain {
		t.Errorf("install --registered=false wins over the config: %v", got.Source.Args)
	}
	if p2, _ := catalog.ByName(config.Xara); strings.Join(p2.Source.Args, " ") != plain {
		t.Errorf("the catalog entry changed: %v", p2.Source.Args)
	}
	if other, _ := catalog.ByName("ardopcf"); withBuildOptions(other, config.Config{XaraRegisteredBuild: true}).Source != other.Source {
		t.Error("another program's recipe is left alone")
	}
}
