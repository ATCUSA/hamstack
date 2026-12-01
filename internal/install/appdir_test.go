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
	write(t, filepath.Join(app, "share", "applications", "flmsg.desktop"))
	other := filepath.Join(local, "share", "icons", "hicolor", "48x48", "apps", "flmsg.png") // another install's link
	write(t, filepath.Join(app, "share", "icons", "hicolor", "48x48", "apps", "flmsg.png"))
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/opt/flmsg/flmsg.png", other); err != nil {
		t.Fatal(err)
	}
	// The earlier loose install: its program, data, and its own menu entry (a plain file, replaced by the link).
	loose := []string{filepath.Join(local, "bin", "fldigi"), filepath.Join(local, "share", "fldigi", "old"), filepath.Join(local, "share", "applications", "fldigi.desktop")}
	for _, p := range loose {
		write(t, p)
	}
	if err := ledger.Add(e.Home, ledger.Change{Kind: ledger.Files, Role: ledger.App, For: "fldigi", Names: loose}); err != nil {
		t.Fatal(err)
	}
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
	if fi, err := os.Lstat(mine); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Error("another program's file must not be replaced by a link")
	}
	if to, _ := os.Readlink(other); to != "/opt/flmsg/flmsg.png" {
		t.Errorf("another install's link must stay: %q", to)
	}
	rec, _ := recordedFiles(e, "fldigi")
	for _, want := range []string{app, filepath.Join(local, "bin", "fldigi"), filepath.Join(local, "share", "applications", "fldigi.desktop")} {
		if !slices.Contains(rec, want) {
			t.Errorf("the record must hold %s: %v", want, rec)
		}
	}
	if slices.Contains(rec, filepath.Join(local, "share", "fldigi", "old")) || slices.Contains(rec, other) || slices.Contains(rec, mine) {
		t.Errorf("only the folder and its own links: %v", rec)
	}
}

// A loose file that cannot be removed stays on record, so uninstall still knows of it.
func TestFinishAppKeepsTheRecordOfWhatItCouldNotRemove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can remove anything")
	}
	e := env(distro.Debian, false)
	e.Home = t.TempDir()
	local := filepath.Join(e.Home, ".local")
	write(t, filepath.Join(e.AppDir("demo"), "bin", "demo"))
	stuck := filepath.Join(local, "share", "demo", "data")
	write(t, stuck)
	if err := ledger.Add(e.Home, ledger.Change{Kind: ledger.Files, Role: ledger.App, For: "demo", Names: []string{stuck}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(stuck), 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(stuck), 0o755)
	if err := finishApp(e, "demo"); err != nil {
		t.Fatal(err)
	}
	if rec, _ := recordedFiles(e, "demo"); !slices.Contains(rec, stuck) || !slices.Contains(rec, e.AppDir("demo")) {
		t.Errorf("both the new folder and the stuck file stay on record: %v", rec)
	}
}
