package install

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ATCUSA/hamstack/internal/versions"
)

// Ragtime is the chat, file and voice program for Data2G.
const Ragtime = "ragtime"

var ragtimeAppImage = regexp.MustCompile(`^Ragtime-.*-x86_64\.AppImage$`)

// RagtimePlan downloads Ragtime's release AppImage (x86-64 only: elsewhere it is built from source), checks its
// sha256, and unpacks it once into the app's folder with the AppImage's own --appimage-extract, so it runs with no
// FUSE and without unpacking itself at every start. "ragtime" on PATH is its AppRun.
func RagtimePlan(ctx context.Context, e Env) ([]Step, error) {
	if e.Arch != "amd64" {
		return nil, fmt.Errorf("Ragtime publishes a ready-made Linux download for x86-64 only: on %s, build it (hamstack install ragtime --from-source)", e.Arch)
	}
	tag, assets, err := versions.NewestReleaseAssets(ctx, "baitisj/ragtime")
	if err != nil {
		return nil, fmt.Errorf("looking up the newest Ragtime release: %w", err)
	}
	var asset *versions.Asset
	for i := range assets {
		if ragtimeAppImage.MatchString(assets[i].Name) {
			asset = &assets[i]
		}
	}
	if asset == nil {
		return nil, fmt.Errorf("Ragtime release %s has no x86-64 AppImage: build it instead (hamstack install ragtime --from-source)", tag)
	}
	if asset.SHA256 == "" {
		return nil, fmt.Errorf("GitHub published no checksum for %s; refusing to install an unverified download", asset.Name)
	}
	version := strings.TrimPrefix(tag, "v")
	dest, link := e.AppDir(Ragtime), filepath.Join(e.prefix(), "bin", Ragtime)
	icon := filepath.Join(e.prefix(), "share", "pixmaps", "ragtime.png") // where desktops look for an icon by name
	return []Step{{
		Track: TrackPaths(Ragtime, dest, link, icon),
		Desc: fmt.Sprintf("Download Ragtime %s (%s, needs glibc 2.39 or newer), verify sha256 %s…, unpack it to %s and link %s",
			version, asset.Name, asset.SHA256[:12], dest, link),
		Do: func() error {
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			work, err := os.MkdirTemp(filepath.Dir(dest), ".ragtime-new-") // beside it, so the final move is a rename
			if err != nil {
				return err
			}
			defer os.RemoveAll(work)
			img := filepath.Join(work, "Ragtime.AppImage")
			if err := Download(context.Background(), asset.URL, img, asset.SHA256); err != nil {
				return err
			}
			if err := os.Chmod(img, 0o755); err != nil {
				return err
			}
			// The AppImage unpacks itself (its runtime runs, verified above): into work/squashfs-root.
			cmd := exec.Command(img, "--appimage-extract")
			cmd.Dir = work
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("unpacking %s: %v: %s", asset.Name, err, strings.TrimSpace(string(out)))
			}
			src := filepath.Join(work, "squashfs-root")
			if _, err := os.Stat(filepath.Join(src, "AppRun")); err != nil {
				return fmt.Errorf("%s has no AppRun: the release layout changed and hamstack's recipe needs updating", asset.Name)
			}
			old := dest + ".old"
			_ = os.RemoveAll(old)
			if _, err := os.Lstat(dest); err == nil {
				if err := os.Rename(dest, old); err != nil {
					return err
				}
			}
			if err := os.Rename(src, dest); err != nil {
				_ = os.Rename(old, dest)
				return err
			}
			_ = os.RemoveAll(old)
			if err := linkBin(filepath.Join(dest, "AppRun"), link); err != nil {
				return err
			}
			if _, err := os.Stat(filepath.Join(dest, "ragtime.png")); err == nil {
				if fi, err := os.Lstat(icon); err != nil || fi.Mode()&os.ModeSymlink != 0 { // never someone else's file
					_ = linkBin(filepath.Join(dest, "ragtime.png"), icon)
				}
			}
			fmt.Printf("installed: %s (launcher: %s)\n", dest, link)
			return versions.RecordAt(e.Home, Ragtime, version)
		},
	}}, nil
}
