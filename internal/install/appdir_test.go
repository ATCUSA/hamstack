package install

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ATCUSA/hamstack/internal/distro"
	"github.com/ATCUSA/hamstack/internal/ledger"
)

func TestAppDirAndItsLink(t *testing.T) {
	e := env(distro.Debian, false)
	e.Home = t.TempDir()
	dir := e.AppDir("pat")
	if want := filepath.Join(e.Home, ".local", "share", "hamstack", "apps", "pat"); dir != want {
		t.Fatalf("%s, want %s", dir, want)
	}
	target := filepath.Join(dir, "bin", "pat")
	write(t, target)
	link := filepath.Join(e.Home, ".local", "bin", "pat")
	write(t, link) // a Pat that hamstack installed before app folders: a plain file
	if err := linkBin(target, link); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("link: %q %v", got, err)
	}
	if err := linkBin(target, link); err != nil { // again, over its own link
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.Home, ".local", "bin", "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := linkBin(target, filepath.Join(e.Home, ".local", "bin", "adir")); err == nil {
		t.Error("a folder in the way must not be replaced")
	}
}

func TestUninstallRemovesAnAppFolderButNothingElseOfHamstacks(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), ".local")
	apps := filepath.Join(prefix, "share", "hamstack", "apps")
	write(t, filepath.Join(apps, "data2g", "data2g"))
	write(t, filepath.Join(apps, "pat", "bin", "pat"))
	n, skipped := RemoveFiles(prefix, []string{filepath.Join(apps, "data2g"), apps, filepath.Join(prefix, "share", "hamstack")})
	if n != 1 || len(skipped) != 2 {
		t.Errorf("removed %d, skipped %v", n, skipped)
	}
	if _, err := os.Stat(filepath.Join(apps, "data2g")); !os.IsNotExist(err) {
		t.Error("the app folder must go")
	}
	if _, err := os.Stat(filepath.Join(apps, "pat", "bin", "pat")); err != nil {
		t.Error("another app's folder must stay")
	}
}

// A build installed into its app folder is linked where it is found: programs on PATH, menu entries and icons where
// the desktop looks. A copy an earlier hamstack put loose in ~/.local goes, so an update leaves one copy.
func TestFinishAppLinksAndReplacesALooseCopy(t *testing.T) {
	e := env(distro.Debian, false)
	e.Home = t.TempDir()
	local := filepath.Join(e.Home, ".local")
	app := e.AppDir("fldigi")
	write(t, filepath.Join(app, "bin", "fldigi"))
	write(t, filepath.Join(app, "share", "applications", "fldigi.desktop"))
	write(t, filepath.Join(app, "share", "icons", "hicolor", "48x48", "apps", "fldigi.png"))
	write(t, filepath.Join(app, "share", "fldigi", "data"))
	mine := filepath.Join(local, "share", "applications", "flmsg.desktop") // not fldigi's: left alone
	write(t, mine)
	loose := []string{filepath.Join(local, "bin", "fldigi"), filepath.Join(local, "share", "fldigi", "old")}
	for _, p := range loose {
		write(t, p)
	}
	if err := ledger.Add(e.Home, ledger.Change{Kind: ledger.Files, Role: ledger.App, For: "fldigi", Names: loose}); err != nil {
		t.Fatal(err)
	}
	done := TrackApp(e, "fldigi")()
	if err := finishApp(e, "fldigi"); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		filepath.Join(local, "bin", "fldigi"):                                            filepath.Join(app, "bin", "fldigi"),
		filepath.Join(local, "share", "applications", "fldigi.desktop"):                  filepath.Join(app, "share", "applications", "fldigi.desktop"),
		filepath.Join(local, "share", "icons", "hicolor", "48x48", "apps", "fldigi.png"): filepath.Join(app, "share", "icons", "hicolor", "48x48", "apps", "fldigi.png"),
	} {
		if got, err := os.Readlink(link); err != nil || got != target {
			t.Errorf("%s -> %q (%v), want %s", link, got, err, target)
		}
	}
	if _, err := os.Stat(filepath.Join(local, "share", "fldigi")); !os.IsNotExist(err) {
		t.Error("the loose copy's data must go")
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("another program's file must stay")
	}
	changes, _ := ledger.Load(e.Home)
	if len(changes) != 0 {
		t.Errorf("the loose copy's record must go: %+v", changes)
	}
	rec := done()
	if len(rec) != 1 || !slices.Contains(rec[0].Names, app) || !slices.Contains(rec[0].Names, filepath.Join(local, "bin", "fldigi")) ||
		!slices.Contains(rec[0].Names, filepath.Join(local, "share", "applications", "fldigi.desktop")) {
		t.Errorf("the record must hold the folder and every link: %+v", rec)
	}
}
