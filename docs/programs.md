# Programs and updates

## Programs: pick what you want
hamstack knows more than the Winlink stack, and each program is installed, version-checked and updated the same way.

    hamstack install                    # in a terminal: the whole list, by category, to choose from by number or name
    hamstack install --list             # the same as a table: what each is, if it is installed, how it would be installed, what it needs
    hamstack install fldigi flmsg       # by name
    hamstack install wsjtx-improved --from-source   # build the newest release instead of the distribution's package
    hamstack versions                   # installed against the newest upstream release, for all of them
    hamstack update                     # update what hamstack built into ~/.local; says how for the rest

| Program | What | Newest release from |
|---|---|---|
| pat, mercury, hamlib, direwolf | the Winlink and packet stack | GitHub |
| flrig, fldigi, flmsg, flamp | the fl suite: rig control, digital modes, forms, file transfer | SourceForge (the GitHub mirror lags) |
| wsjtx, wsjtx-improved | FT8, FT4, WSPR... (WSJT-X Improved is the usual choice; they conflict) | SourceForge |
| js8call | keyboard messaging on HF | GitHub |
| xastir | APRS client with maps | GitHub |
| gpsd, ax25 | GPS daemon; the kernel AX.25 tools | the distribution |
| xara | VARA-compatible HF modem | you build it: hamstack runs it but does not download it ([why, and how](radios-and-sites.md#xara-a-vara-compatible-modem)) |

**Dependencies and suggestions are tracked.** A program that cannot work without another (Mercury needs hamlib's rigctld) pulls it in
and says why; programs that merely go well together (fldigi with flrig, flmsg and flamp; Xastir with Direwolf and gpsd) are suggested, never
added without asking. Programs that provide the same thing (the two WSJT-X variants) refuse to install together.

**Where each comes from.** Debian and Fedora package all of them, but a distribution lags (Debian 13 ships Direwolf 1.7, WSJT-X Improved 2.8.0
against 3.2.1 upstream), so every program can also be built from its upstream source into `~/.local`
(`--from-source`; the guided setup offers it when the package is old). Arch has none of the fl suite, WSJT-X, JS8Call or Xastir in its repositories
(they are in the AUR), so on Arch those are always built from source: hamstack never runs AUR helpers or builds AUR packages.
A source build shows what it will install and where it downloads from first. Programs that cannot print their version without a display (the Qt
applications) have it read from the package database, or from a record hamstack keeps for its own builds.

Every source recipe was built to completion on Debian 13, Fedora 45 and Arch (the fl suite, Xastir, JS8Call, ardopcf, WSJT-X Improved); the
official WSJT-X is built on Debian and Fedora only (Arch no longer ships a Qt 5 module it needs: use WSJT-X Improved there). The built programs were
checked to install and report a version, not run: the Qt programs need a display, and nothing was used on the air.

**WSJT-X's decoder needs an executable stack.** Its Fortran code builds small pieces of code on the stack and runs
them, so `jt9` only works when its stack is marked executable. WSJT-X Improved 3.2.1's build links `jt9` with
`-z noexecstack` on every Linux system. The result runs, shows the waterfall and decodes noise, then fails with
"Subprocess error ... jt9 ... Process crashed" on the first signal it has to decode. This was seen on a Raspberry
Pi 5 (Debian 13, arm64) and reproduced on x86-64 (Debian 13 in incus) with a test signal. Debian's own package
(2.8.0) marks `jt9`, and only `jt9`, executable-stack. So hamstack now marks `jt9` after building WSJT-X or WSJT-X
Improved. For a build made before this, `hamstack doctor` says so, and `hamstack app repair` marks it without a
rebuild. On both machines the marked `jt9` decoded the test signal, and on the Pi it then decoded live FT8 in
WSJT-X. The official WSJT-X recipe gets the same marking, but its build was not checked for the fault.

## Keeping software current
`hamstack versions` compares every program's installed version with the newest upstream release (GitHub, or SourceForge for the fl suite and
WSJT-X, whose GitHub mirrors lag), and `hamstack update` brings up to date what hamstack itself put in `~/.local`. How each is updated depends on where
it came from:

| Source | Update by |
|---|---|
| Distribution package (pacman, apt, dnf) | your package manager; hamstack shows the command and says when the distribution's version lags upstream |
| Upstream release (Pat) | downloaded, checksum verified (the sha256 GitHub publishes), installed to `~/.local` |
| Built from source (Mercury, Direwolf on Arch, anything with `--from-source`) | rebuilt from the newest upstream source into `~/.local`; a version record is kept for programs that cannot print their own |
| AUR (Arch) | not touched: hamstack never runs AUR helpers or builds AUR packages; where the AUR is the only source it builds from upstream instead, or says so |

A distribution package may lag upstream; hamstack reports both and says which one an update would actually give you.

## Reinstalling, rebuilding and removing one program

    hamstack reinstall xara                # install again the same way: a source build is built again
    hamstack reinstall xara --registered   # xara: built again with registered speeds (--registered=false: the plain build)
    hamstack remove flamp [--dry-run]      # take out what hamstack installed for it

`reinstall` (also `rebuild`) is for a build option that has changed, such as xara's registered speeds, or a copy that
went wrong. A program hamstack built from source is built again from source; anything else is installed again. Services
already running keep the old copy until they restart (`hamstack restart`).

`remove` shows its plan first. It takes out hamstack's copy under `~/.local` and the distribution packages hamstack added
for that program that nothing else needs now (they are named and left when something does). The compilers and libraries
a program was built with stay, because other builds may share them; `hamstack uninstall --remove-apps` takes those too.
The program's own data (settings, logs, mail) is not touched. It refuses, and says what to change, while the setup still
uses the program: a rig's modem, hamlib under a rig with CAT, Pat while Winlink is set up, gpsd for the GPS receiver, or
an installed program that needs it. A program hamstack has no record of installing (your package manager's, or one
installed before hamstack kept records) is left for you to remove. `hamstack uninstall` with a program name refuses
rather than removing hamstack.

In the terminal interface: Programs tab, `i` on an up-to-date program reinstalls it, `x` removes it. In the dashboard:
Updates, **Rebuild…** or **Reinstall…** on a program hamstack keeps under `~/.local`, and **Remove…** on anything it
installed; both show the plan before anything runs. Changing "xara: build with registered speeds" in Settings offers
the rebuild straight away.

Tested: the plans and refusals in unit tests; in incus (Debian and Fedora, 2026-12-03), flamp installed, reinstalled
(as a package again), removed (`uninstall --yes flamp` refused), and installed again; on Debian, a removal through the
dashboard's API, and the Updates page's buttons and the Remove dialog's plan in a headless browser (not confirmed there).
xara's registered rebuild was checked as a plan only; a real xara rebuild through the dashboard has not been tried.

## Suggestions, releases and maintenance

Suggestions and requirements identify components already installed. Choosing all suggested programs adds only the missing ones. The catalog also includes TigerVNC (`vnc`), noVNC (`novnc`) and `wayvnc`; see [Browser dashboard and remote access](remote-access.md) before choosing whole-desktop sharing.

The TUI and browser dashboard check installed programs and hamstack on startup and poll hourly. `hamstack updates` displays the shared inventory; `hamstack updates self --dry-run` reviews the latest hamstack release. Self-update requires a matching platform asset and a published SHA-256 digest or checksum entry, and retains the previous executable. Development builds warn that a published release may not contain unpublished changes. Distribution-managed programs remain managed by the package manager.

`hamstack maintenance` reviews pending service restarts, user-manager reloads, stale group sessions and operating-system reboot markers. Restarting can interrupt an active radio session. Reboot requires an explicit warning and confirmation, including when an installation used `--yes`.
