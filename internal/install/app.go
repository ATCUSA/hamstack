package install

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ATCUSA/hamstack/internal/catalog"
	"github.com/ATCUSA/hamstack/internal/ledger"
	"github.com/ATCUSA/hamstack/internal/versions"
)

// AppPlan installs a catalog program that has no plan of its own (the fl suite, WSJT-X, JS8Call, Xastir...):
// the distribution's package when there is one, otherwise a build from the upstream source into ~/.local.
// fromSource forces the build, for the newest release when the distribution's package lags upstream. latest is
// the newest upstream version ("" when it could not be looked up, which a source build cannot do without).
// The notice is the disclaimer for a source build, or "" for a package.
func AppPlan(ctx context.Context, e Env, pkg catalog.Package, latest string, fromSource bool) (steps []Step, notice string, err error) {
	if pkg.Manual != "" {
		return nil, "", fmt.Errorf("%s", pkg.Manual)
	}
	fam := string(e.Distro.Family)
	names := e.DistroPackages(pkg)
	if len(names) > 0 && !fromSource {
		s, err := e.pkgStepsFor(ledger.App, pkg.Name, "Install "+pkg.Name+" with the system package manager", names...)
		return s, "", err
	}
	// The catalog names a package for this family that this distribution does not have (Ubuntu and Pop!_OS lack
	// some of Debian's; a package can leave Arch's repos for the AUR): build it, and say why, rather than fail halfway through a plan.
	lacks := ""
	if len(pkg.Distro[fam]) > 0 && len(names) == 0 && !fromSource {
		lacks = fmt.Sprintf("%s has no %s package (checked its package lists)", e.Distro.Name, strings.Join(pkg.Distro[fam], ", "))
	}
	if pkg.Source == nil {
		if fam == "arch" && len(pkg.AUR) > 0 {
			return nil, "", ErrAUR{Pkgs: pkg.AUR}
		}
		if lacks != "" {
			return nil, "", fmt.Errorf("%s, and hamstack has no source recipe for %s: install it another way", lacks, pkg.Name)
		}
		if fromSource {
			return nil, "", fmt.Errorf("%s has no source recipe in hamstack yet", pkg.Name)
		}
		return nil, "", fmt.Errorf("%s has no package for %s and no source recipe in hamstack", pkg.Name, e.Distro.Name)
	}
	if latest == "" {
		return nil, "", fmt.Errorf("cannot look up the latest %s release (is the network up?): a source build needs it", pkg.Name)
	}
	src := pkg.Source
	if why := src.NotOn[fam]; why != "" {
		return nil, "", fmt.Errorf("%s cannot be built on %s: %s", pkg.Name, e.Distro.Name, why)
	}
	deps := src.Deps[fam]
	if deps == nil {
		return nil, "", fmt.Errorf("unsupported distribution %q: hamstack has no build dependencies for it", e.Distro.ID)
	}
	steps, err = e.pkgStepsFor(ledger.Build, pkg.Name, "Install the build tools and libraries "+pkg.Name+" needs", deps...)
	if err != nil {
		return nil, "", err
	}
	tag := strings.ReplaceAll(src.Tag, "{version}", latest)
	if src.Tag == "" {
		tag = latest
	}
	url := strings.NewReplacer("{version}", latest, "{tag}", tag).Replace(src.URL)
	if src.Find != nil {
		if url, err = versions.FindSourceForgeFile(ctx, src.Find, latest); err != nil {
			return nil, "", fmt.Errorf("%s: finding the source archive: %w", pkg.Name, err)
		}
	}
	var work, dir string
	app := e.AppDir(pkg.Name) // built into its own folder, then linked into ~/.local (finishBuild)
	steps = append(steps,
		Step{Desc: fmt.Sprintf("Download %s %s source", pkg.Name, latest), Cleanup: func() { removeWork(work) }, Do: func() (err error) {
			work, dir, err = fetchSource(pkg.Name, url, "")
			return err
		}})
	if len(src.Patches) > 0 {
		steps = append(steps, Step{Desc: "Adjust the source for current build tools", Do: func() error {
			return applyPatches(dir, src.Patches)
		}})
	}
	switch src.Build {
	case "autotools":
		if src.Bootstrap {
			steps = append(steps, Step{Desc: "Generate the configure script", Do: func() error {
				return runIn(dir, "autoreconf", "-fi")
			}})
		}
		steps = append(steps,
			Step{Desc: "Configure " + pkg.Name, Do: func() error {
				return runIn(dir, append([]string{"./configure", "--prefix=" + app}, src.Args...)...)
			}},
			Step{Desc: "Compile " + pkg.Name + " (this is the slow part)", Do: func() error {
				return runIn(dir, "make", fmt.Sprintf("-j%d", e.Jobs), "V=0") // V=0: one line per file, not the whole compiler command
			}},
			Step{Desc: fmt.Sprintf("Install %s to %s", pkg.Name, app), Do: func() error {
				if err := runIn(dir, "make", "install"); err != nil {
					return err
				}
				return finishBuild(e, pkg, latest)
			}})
	case "make":
		// A plain Makefile that builds one program next to itself and has no install target.
		steps = append(steps,
			Step{Desc: "Compile " + pkg.Name, Do: func() error {
				return runIn(dir, append([]string{"make", fmt.Sprintf("-j%d", e.Jobs)}, src.Args...)...)
			}},
			Step{Desc: fmt.Sprintf("Install %s to %s", pkg.Name, app), Do: func() error {
				if err := installProgram(filepath.Join(dir, pkg.Binary), filepath.Join(app, "bin", pkg.Binary)); err != nil {
					return err
				}
				return finishBuild(e, pkg, latest)
			}})
	case "cmake":
		build := func() string { return filepath.Join(work, "build") }
		steps = append(steps,
			Step{Desc: "Configure " + pkg.Name, Do: func() error {
				args := append([]string{"-S", filepath.Join(dir, src.CMakeDir), "-B", build(), "-DCMAKE_BUILD_TYPE=Release", "-DCMAKE_INSTALL_PREFIX=" + app}, src.Args...)
				return runIn("", append([]string{"cmake"}, args...)...)
			}},
			Step{Desc: "Compile " + pkg.Name + " (this is the slow part)", Do: func() error {
				return runIn("", "cmake", "--build", build(), "-j", fmt.Sprint(e.Jobs))
			}},
			Step{Desc: fmt.Sprintf("Install %s to %s", pkg.Name, app), Do: func() error {
				if len(src.Copy) > 0 { // no install rules upstream: the listed files, into the app's folder
					if err := copyInto(app, build(), dir, src.Copy); err != nil {
						return err
					}
					return finishBuild(e, pkg, latest)
				}
				// Some projects install files to fixed paths such as /usr/share/applications whatever the prefix. Install
				// into a staging folder instead, then move everything under the prefix: nothing is written outside it.
				stage := filepath.Join(work, "stage")
				fmt.Println("$ DESTDIR=" + stage + " cmake (install into the staging folder)")
				args := []string{"--install", build()}
				if src.InstallTarget != "" {
					args = []string{"--build", build(), "--target", src.InstallTarget, "-j", fmt.Sprint(e.Jobs)}
				}
				cmd := newCmd("cmake", args...)
				cmd.Env = append(os.Environ(), "DESTDIR="+stage)
				if err := cmd.Run(); err != nil {
					return err
				}
				n, err := InstallStaged(stage, app)
				if err != nil {
					return err
				}
				fmt.Printf("installed %d files under %s\n", n, app)
				return finishBuild(e, pkg, latest)
			}})
	case "cargo":
		// A Rust project. Cargo's download cache and build output stay in the work folder (not ~/.cargo), and
		// --locked builds exactly the dependency versions upstream's Cargo.lock names.
		target := func() string { return filepath.Join(work, "target") }
		steps = append(steps,
			Step{Desc: "Compile " + pkg.Name + ": cargo build --release --locked " + strings.Join(src.Args, " ") + " (downloads its Rust libraries from crates.io; the slow part)", Do: func() error {
				fmt.Printf("$ CARGO_HOME=%s CARGO_TARGET_DIR=%s\n", filepath.Join(work, "cargo"), target())
				cmd := newCmd("cargo", append([]string{"build", "--release", "--locked", "-j", fmt.Sprint(e.Jobs)}, src.Args...)...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "CARGO_HOME="+filepath.Join(work, "cargo"), "CARGO_TARGET_DIR="+target())
				if err := cmd.Run(); err != nil {
					return fmt.Errorf("cargo build failed: %w (a distribution's Rust older than the project needs says so above: %s)", err, src.Notes)
				}
				return nil
			}},
			Step{Desc: fmt.Sprintf("Install %s to %s", pkg.Name, app), Do: func() error {
				if err := copyInto(app, filepath.Join(target(), "release"), dir, src.Copy); err != nil {
					return err
				}
				return finishBuild(e, pkg, latest)
			}})
	case "go":
		// A Go module in CMakeDir. Its module and build caches stay in the work folder; GOTOOLCHAIN=auto lets an
		// older distribution Go fetch the release the module asks for (from Go's own servers, checksum-verified).
		target := func() string { return filepath.Join(work, "target", "release") }
		steps = append(steps,
			Step{Desc: "Compile " + pkg.Name + ": go build -trimpath " + strings.Join(src.Args, " ") + " (downloads its Go libraries, and the Go release it needs if yours is older; the slow part)", Do: func() error {
				if err := os.MkdirAll(target(), 0o755); err != nil {
					return err
				}
				out := filepath.Join(target(), pkg.Name)
				fmt.Printf("$ GOPATH=%s GOCACHE=%s GOTOOLCHAIN=auto\n", filepath.Join(work, "go"), filepath.Join(work, "gocache"))
				cmd := newCmd("go", append(append([]string{"build", "-trimpath", "-modcacherw"}, src.Args...), "-o", out, ".")...)
				cmd.Dir = filepath.Join(dir, src.CMakeDir)
				cmd.Env = append(os.Environ(), "GOPATH="+filepath.Join(work, "go"), "GOCACHE="+filepath.Join(work, "gocache"), "GOTOOLCHAIN=auto", "CGO_ENABLED=1", "GOFLAGS=")
				if err := cmd.Run(); err != nil {
					return fmt.Errorf("go build failed: %w (%s)", err, src.Notes)
				}
				return nil
			}},
			Step{Desc: fmt.Sprintf("Install %s to %s", pkg.Name, app), Do: func() error {
				if err := copyInto(app, target(), dir, src.Copy); err != nil {
					return err
				}
				return finishBuild(e, pkg, latest)
			}})
	default:
		return nil, "", fmt.Errorf("%s: unknown build kind %q", pkg.Name, src.Build)
	}
	notice = SourceNotice(e, pkg, latest, url)
	if lacks != "" {
		notice = lacks + ", so hamstack will build it from source.\n" + notice
	}
	return steps, notice, nil
}

// finishBuild checks the program landed where it should and records its version, which Qt programs cannot print.
func finishBuild(e Env, pkg catalog.Package, version string) error {
	name := pkg.Binary
	if pkg.Source != nil && pkg.Source.Binary != "" {
		name = pkg.Source.Binary
	}
	bin := filepath.Join(e.AppDir(pkg.Name), "bin", name)
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("the build finished but %s is not at %s", name, bin)
	}
	if pkg.Source != nil {
		for link, target := range pkg.Source.Links { // the name the program is known by, so it can be found
			l := filepath.Join(e.AppDir(pkg.Name), "bin", link)
			_ = os.Remove(l)
			if err := os.Symlink(target, l); err != nil {
				return err
			}
			fmt.Printf("linked: %s -> %s\n", l, target)
		}
	}
	if pkg.Source != nil {
		for _, name := range pkg.Source.ExecStack {
			p := filepath.Join(e.AppDir(pkg.Name), "bin", name)
			if _, err := os.Stat(p); err != nil {
				continue
			}
			changed, err := MarkExecStack(p)
			if err != nil {
				return fmt.Errorf("marking %s as needing an executable stack: %w", p, err)
			}
			if changed {
				fmt.Printf("marked %s as needing an executable stack (its Fortran code builds code on the stack)\n", p)
			}
		}
	}
	if err := finishApp(e, pkg.Name); err != nil {
		return err
	}
	fmt.Printf("installed: %s (linked into %s)\n", bin, filepath.Join(e.prefix(), "bin"))
	return versions.RecordAt(e.Home, pkg.Name, version)
}

func runIn(dir string, argv ...string) error {
	fmt.Println("$", strings.Join(argv, " "))
	cmd := newCmd(argv[0], argv[1:]...)
	cmd.Dir = dir
	return cmd.Run()
}

// SourceNotice is the disclaimer shown before a source build of a catalog program.
func SourceNotice(e Env, pkg catalog.Package, version, url string) string {
	deps := strings.Join(pkg.Source.Deps[string(e.Distro.Family)], ", ")
	var b strings.Builder
	fmt.Fprintf(&b, "Building %s %s from source\n", pkg.Name, version)
	fmt.Fprintf(&b, "  - It installs compilers and development libraries with your package manager (%s).\n", deps)
	fmt.Fprintf(&b, "  - It downloads the source from %s over HTTPS, builds it in a temporary folder and installs to %s, linked into ~/.local.\n", hostOf(url), e.AppDir(pkg.Name))
	if pkg.Source.Notes != "" {
		fmt.Fprintf(&b, "  - %s\n", pkg.Source.Notes)
	}
	b.WriteString("  - Expect a few minutes, and much longer on a small board such as a Raspberry Pi.\n")
	b.WriteString("  - Those development packages stay installed afterwards ('hamstack uninstall --remove-apps' removes the ones it added).\n")
	return b.String()
}

func hostOf(url string) string {
	u := strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://")
	if i := strings.Index(u, "/"); i >= 0 {
		u = u[:i]
	}
	return u
}

// InstallStaged copies a staged install (a tree that holds files at their absolute install paths, as DESTDIR
// makes) under prefix. A file staged under prefix keeps its place; one staged under /usr/local or /usr (a fixed
// path the project ignored the prefix for) moves to the same place under prefix; anything else is skipped, so
// nothing can land outside prefix. Only regular files and symbolic links are copied (never a device or a
// pipe), without set-uid or set-gid bits. It returns how many files were copied.
func InstallStaged(stage, prefix string) (int, error) {
	stage, prefix = filepath.Clean(stage), filepath.Clean(prefix)
	under := func(p string) (string, bool) {
		r, err := filepath.Rel(stage, p)
		if err != nil {
			return "", false
		}
		abs := "/" + filepath.ToSlash(r)
		for _, root := range []string{prefix, "/usr/local", "/usr"} {
			if r, ok := strings.CutPrefix(abs, filepath.ToSlash(root)+"/"); ok {
				return r, true
			}
		}
		return "", false
	}
	n := 0
	err := filepath.WalkDir(stage, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		shown := strings.TrimPrefix(path, stage)
		r, ok := under(path)
		if !ok {
			fmt.Printf("skipping %s (outside %s)\n", shown, prefix)
			return nil
		}
		dest := filepath.Join(prefix, filepath.FromSlash(r))
		switch {
		case d.Type()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			_ = os.Remove(dest)
			n++
			return os.Symlink(target, dest)
		case !d.Type().IsRegular():
			fmt.Printf("skipping %s (not a regular file)\n", shown)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		n++
		return replaceFile(dest, f, info.Mode().Perm()) // renamed into place: a running program can be replaced
	})
	return n, err
}

// applyPatches makes the recipe's exact text replacements in the extracted source. A replacement whose text is not
// found fails the build: it means upstream changed and the recipe needs looking at.
func applyPatches(dir string, patches []catalog.Patch) error {
	for _, p := range patches {
		path := filepath.Join(dir, p.File)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !strings.Contains(string(b), p.Old) {
			return fmt.Errorf("the source no longer contains %q in %s: this recipe needs updating", p.Old, p.File)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(b), p.Old, p.New, 1)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// copyInto puts a CMake project's listed files into its app folder (Source.Copy): from the build folder, or the
// source folder, by path or glob. A glob that matches nothing is skipped; a plain path that is missing is an error.
func copyInto(app, build, source string, files []catalog.CopyFile) error {
	for _, f := range files {
		base := build
		if f.FromSource {
			base = source
		}
		matches, err := filepath.Glob(filepath.Join(base, f.From))
		if err != nil {
			return err
		}
		if len(matches) == 0 {
			if strings.ContainsAny(f.From, "*?[") {
				continue
			}
			return fmt.Errorf("the build did not produce %s", f.From)
		}
		for _, m := range matches {
			dest := filepath.Join(app, f.To)
			if strings.HasSuffix(f.To, "/") {
				dest = filepath.Join(app, f.To, filepath.Base(m))
			}
			if fi, err := os.Lstat(m); err == nil && fi.Mode()&os.ModeSymlink != 0 { // a library's version links
				target, err := os.Readlink(m)
				if err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					return err
				}
				_ = os.Remove(dest)
				if err := os.Symlink(target, dest); err != nil {
					return err
				}
				continue
			}
			mode := os.FileMode(0o644)
			if fi, err := os.Stat(m); err == nil && fi.Mode()&0o111 != 0 {
				mode = 0o755
			}
			in, err := os.Open(m)
			if err != nil {
				return err
			}
			err = replaceFile(dest, in, mode)
			in.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}
