package install

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ATCUSA/hamstack/internal/ledger"
	"github.com/ATCUSA/hamstack/internal/versions"
)

// Ragtime is the chat, file and voice program for Data2G.
const Ragtime = "ragtime"

var ragtimeAppImage = regexp.MustCompile(`^Ragtime-.*-x86_64\.AppImage$`)

// RagtimePlan downloads Ragtime's release AppImage (x86-64 only: elsewhere it is built from source), checks its
// sha256, and unpacks it once into the app's folder, so it runs with no FUSE and without unpacking itself at every
// start. "ragtime" on PATH is its AppRun. Unpacking never runs the download: an AppImage is a small program with a
// squashfs file system after it, which unsquashfs (squashfs-tools, from the distribution) reads at that offset.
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
	var steps []Step
	if _, err := exec.LookPath("unsquashfs"); err != nil {
		if steps, err = e.pkgStepsFor(ledger.Build, Ragtime, "Install squashfs-tools (unsquashfs unpacks the AppImage without running it)", "squashfs-tools"); err != nil {
			return nil, err
		}
	}
	dest, link := e.AppDir(Ragtime), filepath.Join(e.prefix(), "bin", Ragtime)
	icon := filepath.Join(e.prefix(), "share", "pixmaps", "ragtime.png") // where desktops look for an icon by name
	iconMade := false
	return append(steps, Step{
		Track: func() func() []ledger.Change {
			return func() []ledger.Change { // the icon only if this install put it there: a person's own stays theirs
				names := []string{dest, link}
				if iconMade {
					names = append(names, icon)
				}
				return []ledger.Change{{Kind: ledger.Files, Role: ledger.App, For: Ragtime, Names: names}}
			}
		},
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
			off, err := appImageOffset(img)
			if err != nil {
				return fmt.Errorf("%s: %w", asset.Name, err)
			}
			src := filepath.Join(work, "squashfs-root")
			cmd := exec.Command("unsquashfs", "-no-xattrs", "-offset", strconv.FormatInt(off, 10), "-dest", src, img)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("unpacking %s: %v: %s", asset.Name, err, strings.TrimSpace(string(out)))
			}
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
			if err := writeLauncher(filepath.Join(dest, "AppRun"), link); err != nil {
				return err
			}
			if _, err := os.Stat(filepath.Join(dest, "ragtime.png")); err == nil {
				if fi, err := os.Lstat(icon); err != nil || fi.Mode()&os.ModeSymlink != 0 { // never someone else's file
					iconMade = linkBin(filepath.Join(dest, "ragtime.png"), icon) == nil
				}
			}
			fmt.Printf("installed: %s (launcher: %s)\n", dest, link)
			return versions.RecordAt(e.Home, Ragtime, version)
		},
	}), nil
}

// appImageOffset is where an AppImage's squashfs starts: right after its runtime, a 64-bit ELF program, whose end is
// the end of its section headers. The squashfs magic there ("hsqs") confirms it.
func appImageOffset(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	h := make([]byte, 64)
	if _, err := io.ReadFull(f, h); err != nil || string(h[:4]) != "\x7fELF" || h[4] != 2 || h[5] != 1 {
		return 0, fmt.Errorf("not a 64-bit little-endian AppImage")
	}
	off := int64(binary.LittleEndian.Uint64(h[0x28:])) + int64(binary.LittleEndian.Uint16(h[0x3A:]))*int64(binary.LittleEndian.Uint16(h[0x3C:]))
	magic := make([]byte, 4)
	if _, err := f.ReadAt(magic, off); err != nil || string(magic) != "hsqs" {
		return 0, fmt.Errorf("no squashfs where the AppImage's runtime ends (offset %d)", off)
	}
	return off, nil
}
