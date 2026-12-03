package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/report"
)

// A second station's Pat config can hold a locator and callsign that hamstack's own config never mentions.
func TestReportHidesWhatOnlyPatKnows(t *testing.T) {
	pat := filepath.Join(t.TempDir(), "pat.json")
	if err := os.WriteFile(pat, []byte(`{"mycall":"K0EOC","locator":"EM10dg"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	id := reportIdentity(config.Config{Grid: "FN31pr", Stations: []config.Station{{ID: "s", Callsign: "K1ABC", PatConfig: pat}}})
	got := report.Redact(`mycall = "K0EOC" locator = "EM10dg" square EM10`, id)
	if strings.Contains(got, "K0EOC") || strings.Contains(got, "EM10") {
		t.Errorf("not hidden: %s", got)
	}
}
