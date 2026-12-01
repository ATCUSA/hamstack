package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ATCUSA/hamstack/internal/distro"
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
