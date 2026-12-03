# Task list

## What every agent must know (hamgo and integrations; from `docs/architecture/hamgo-and-integrations.md`, the plan of record)
```
1. Shared code lives in ONE place: github.com/ATCUSA/hamgo (MIT, public, semver tags). Never copy a hamgo package into a program.
2. hamgo imports no host program, has no cgo, one dependency (coder/websocket, audiohttp only). Programs pin a hamgo TAG, never a branch.
3. Each component has ONE source of truth at any time (table in section 6). If it is not your repo today, do not edit it there.
4. rigctlWeb is an INTEGRATION (standalone app tied in through a versioned API), not a plugin. Plugins stay as specified in docs/plugins/.
5. hamstack keeps a light native radio card built on hamgo; everything richer is rigctlWeb's. Do not re-implement rigctlWeb panels in hamstack.
6. Nothing transmits without an explicit user action; every keyer has a hard limit and unkeys on exit, but ONLY if it keyed (rigctld is shared: a blind unkey cuts another program's over); the audio monitor never stops a modem or app.
7. System-wide changes (input volume is one) are explicit user actions, remembered so they can be restored, and ledger-recorded in hamstack.
8. Stop and ask the owner before: creating or pushing a GitHub repo, tagging, changing a module path, merging to main, anything on the Pi (for hamstack and plugin agents; rigctlWeb sessions deploy to the dev Pi under their own setup).
9. Tests use fakes for exec, files and rigctld, and fixtures captured from real systems. Never a real sound card, rigctld or radio in a test.
10. Secrets never go in URLs, command lines, environment values or logs. Pass a file path; the file is mode 0600.
```

**Exception to rule 10 (owner, 2026-12-03): the pass for Pat's form windows is in their address.** Pat serves forms sandboxed, so the dashboard's login cookie does not come with a submit. The pass can only fill in a draft in Pat's compose window (it sends and transmits nothing), ends with the login that made it. Pat receives it when a form window opens (it builds the submit address from it) but not with the submit, whose address Pat logs when it refuses one. A form's own scripts can read it, including those of a reply form in a received message, and the browser's history keeps the form window's address. A single-use pass was considered and not chosen.
**Audio:** the thin audio monitor was removed from v1; v2 gets rigctlWeb's full one through hamgo on the plan's "move day".

Kept up to date as we go: what is not working right, what needs verifying, what to improve, and what is planned. Newest
decisions at the top of each section. Mark done with a date; do not delete history.

## Release of the current version (v0.3.4 tagged and released 2026-12-02 from main at d35383c: setup by activity, versions side by side, Mercury UI, xara from source, demo mode, http to https)

Earlier: v0.3.2 tagged and released 2026-12-01 from main at 8722cae: the token-after-limit fix, Pat's settings admin-only, two-path first run, Ragtime, grants and audit log in the dashboard, compose grants, status screen, system install)

Earlier: v0.3.1 tagged and released 2026-12-01 from main at 34b1027: self-update fix, Debian-derivative and Arch install fixes, app folders, dashboard accounts with two-factor, grants, radio locks and the audit log; the `batch` branch holds what comes next)

Earlier: v0.3.0 tagged and released 2026-11-26 from `release/v0.3.0-prep`, main fast-forwarded to it.
After the release: updating the Pi with `hamstack updates self` installed v0.2.0 over its newer build (a cached "latest" from before v0.3.0, and no check against going back); rolled back at once, then updated to v0.3.0 (checksum matches the release). Fixed on the branch after v0.3.0 (29391fa): self-update always asks GitHub again and never installs an older release. v0.3.0's own self-update still has the bug, so a v0.3.1 with the fix is suggested.
Full incus suite 2026-11-26 at 98bb079: Debian 274/274, Fedora 269/269, Arch 265/265 (Arch's first full run; it found GCC 16's C23 default breaking the ardopcf build, and noVNC being AUR-only). State 2026-11-26: pushed to GitHub (the branch's commit emails were moved to the owner's GitHub no-reply address first, at the owner's choice; the old commits stay in the local `backup/pre-email-rewrite` branch). Release notes for the tag, beyond the features: (1) xara's monitor is now off by default, so installs that left it unset lose it; (2) with the dashboard running, Pat's page moves from Pat's own port (8081) to the dashboard at Pat's port plus 1000 (`https://HOST:9081/`) behind its login, and Pat listens on this computer only (turn "Pat's page through the dashboard" off in Settings, or `hamstack config set pat-page off`, for the old way); (3) "Mercury's web page" is now called its UI port, because it is a WebSocket for the mercury-qt program, and the dashboard no longer offers an Open link to it; (4) a full reset (`hamstack config reset`) and per-setting Back to default are new.
State 2026-11-25: the branch is one commit on top of `origin/main`; `task check` is green. Still to do before the push: atomic Pat config writes (done 2026-11-26: temporary file, flushed, renamed over it) and the rest of the 2026-11-25 review list (done); verify the Pi fixes and hardening on the Pi. Done since: the sudo password no longer reaches source builds, sudoers rules are checked before they go live.
State 2026-11-15: the local work (69 commits, written with no AI credit lines) is merged with `origin/main` (v0.2.0 line, which had no common history with it) under the published module path `github.com/ATCUSA/hamstack`; the local code wins on conflicts; main-only files (site, workflows, LICENSE, SECURITY, docs, Taskfile) are kept; main's old `dashboard.html` is removed; the thin audio monitor is removed (v2 brings the full one through hamgo). Build, vet and all tests pass. Dependency bumps that main had (x/sys 0.50.0, x/ansi 0.11.9) are not in this go.mod (the local one is older): re-run the dependency update before the tag.
Before tagging: the owner verifies the "Needs verifying" list below on the Pi; the owner decides push, pull request and the tag (suggest v0.3.0); `backup-before-credit-strip` and `original/...` refs and the old branch stay local.
Then: v2 starts as a new sibling project with hamgo staged locally (owner decision), following `docs/architecture/hamgo-and-integrations.md`.

## Needs verifying (built, never seen working)
- [ ] (2026-12-02) Ragtime's ports from the Data2G rig: unit tests only. Try it with the real program (no settings file, and one still on the defaults, then Undo), and see how it shares Data2G's command port with Pat.
- [x] 2026-12-01 Ragtime: a real install in the Debian container (the 0.4.0-beta AppImage downloaded, checked, unpacked once; `ragtime` links to its AppRun; no library missing; its version recorded). Still to try: a source build (arm64, Fedora, Arch).
- [ ] (2026-12-01) The first run's two paths in a real terminal (unit tests and the `tui` scenario cover the offer and the choices).
- [x] 2026-12-01 System install: the `system` scenario 20/20 and `relay` 30/30 on Debian, Fedora and Arch (with a GitHub token for the containers).
- [ ] (2026-11-25) On the Pi:
  - "Use on RIG instead of MODEM" on Services.
  - The dashboard-password prompt for console, tune and password changes.
  - The Pat note after a modem change.
  - The busy-card message in `journalctl --user -u hamstack-ardopcf@ftdx10`.
  - The update banner clearing after an update.
- [ ] Password dialog for installs, system update, reboot and shutdown: only tested with a fake `sudo`; try a real password, a wrong one, and Cancel.
- [ ] Apps page "Available to install" section and Install selected (never seen in a browser).
- [ ] Services page "Installed, not in use" and "Use on <rig>" (set up `ardopcf` on ftdx10), then start it.
- [ ] `ardopcf`: bind address (`ss -ltn`; if it listens on all interfaces it needs a network-access row), Pat sync dry run shows the ARDOP address and PTT change, unkey-on-stop unit hook (`hamstack run unkey`), ARDOP session end to end. Never started by me; connecting transmits, so the owner does that.
- [ ] Tune result message (final SWR) on a real tune.
- [ ] Logo in the tab, header and desktop menu icon (`hamstack launcher install`).
- [ ] Action feedback (busy button and toast) on every page: only the script syntax was checked.
- [ ] Slow-read pause for optional rig reads: committed, not yet on the Pi.

## Not working quite right
- [x] 2026-11-15: dashboard logins survive a restart (private file, cookies stored hashed, ended by a password change). The first restart onto this build still logs out; verify the one after. Flaky: `TestOnlyOneJobRunsAtATime...` can time out when packages test in parallel.
- [ ] `hamstack rig list` does not exist (the command to list rigs is under `hamstack rig`; check the help).
- [ ] (2026-12-02) Doctor's "hamstack enable" and "pat sync" buttons fail from the dashboard: its command runner only knows restart, start and units install (found reading `webmanage.go`).
- [ ] (2026-12-02) `pat sync` sets Pat's `ardop.rig` only when it is empty, so a stale rig stays, and Doctor does not flag it.

## Multi-window apps (decided 2026-11-15: IceWM, native defaults)
Decision: run IceWM (official package on Arch, Debian and Fedora; no config of ours) on each app display, plain `icewm` only (never `icewm-session`, which runs the user's own startup script). Matchbox is no longer installed (it is not in Arch's official repos, so Arch and Fedora had no window manager at all); a machine that already has it keeps working. Built and committed; still to verify on the Pi: install `icewm` (Settings, Remote access), open WSJT-X, check the waterfall window has a frame and a taskbar button, and noVNC scaling.
Original notes follow.

Problem: some programs open extra top-level windows next to the main one. They do not need to stay open.
Options, simplest first:
1. Use a floating window manager with titlebars and a taskbar/window list (JWM, IceWM, Fluxbox or Openbox + a panel) for apps that have more than one window, keep matchbox for single-window ones. Per-app setting `Windows: single|multi` in `internal/apps`.
2. Keep one window manager but add a small hamstack toolbar in the page (list the windows via `xdotool`/`wmctrl`, raise/close). More code, no new dependency on the display.
3. Make the virtual display larger and let windows float.
Recommendation: option 1 with JWM or IceWM (small, has a task list). Needs the choice, a catalog entry, and a test with WSJT-X on the Pi.
Open: window sizes (Wide Graph on the same screen vs bigger virtual display), closing windows, noVNC scaling.

## Planned
- [ ] **hamstack is for any open-source ham radio setup, not a Mercury and Pat installer (owner, 2026-12-02).** The
  point: an easy app to install and manage a station, at the radio or headless, for open-source modes and projects,
  with current builds rather than stale distribution packages. Winlink is one thing people do with it, not the default.
  - [x] Show only what was chosen (2026-12-02): Pat's panels and checks (and "Pat HF modem") only when Winlink is set up. "Set up"
    means Pat is on: setup without Winlink already turns it off, and adding a station (which writes a Pat config)
    counts as choosing it.
  - [x] Neutral names: `hamstack setup` (setup winlink kept as another name for it); README and site tagline (2026-12-02).
  - [x] First run by activity (2026-12-02; terminal tested in incus, the dashboard's job and API with a real login in
    incus; the dialog itself not yet clicked through in a browser): radio, then what you want to do (FT8 and weak signal, JS8, fldigi modes, Winlink,
    packet and APRS, rig control for other programs), then programs; Winlink asks which modem, listed neutrally,
    none preselected. In the terminal and the dashboard alike.
  - [x] Fresh or stale (2026-12-02): when a program not yet installed is chosen and the distribution's package is
    older than upstream's release, `hamstack install` and setup's Programs step ask which (the source build is the
    suggestion; Enter takes it; unattended keeps the package); the dashboard's install plan starts with a "Versions:"
    line (distribution, upstream, built from source) and points to Build from source when the package is older.
    hamlib and Direwolf keep setup's own offer. Fedora's version comes from `dnf repoquery`. Tested: the terminal on
    Fedora in incus (xastir 2.2.0 against 2.2.4), the dashboard plan through the API on Debian (WSJT-X 2.7.0 against
    3.0.1); unit test for the choice.
- [x] **Mercury UI in the dashboard (owner, 2026-12-02).** Mercury's UI port is not a web page, so its screen is
  Mercury's own desktop program (`gui_interface/fyne-ui` in Rhizomatica/mercury), built without the modem inside, as
  a browser app (`hamstack-vnc@mercury-ui`, Open on the overview while it runs). `hamstack install mercury-ui`
  needs Mercury (added to the plan, and said); Mercury suggests it. It builds with Go (a new `go` build kind;
  GOTOOLCHAIN=auto fetches the Go release it asks for when the distribution's is older). With it installed, Mercury
  opens its UI port when it starts, only while the firewall helper holds that port to this computer (the same rule
  as ardopcf's screen; the port is left out of the firewall policy until the helper has approved it). In Mercury UI,
  Remote mode is preselected at 127.0.0.1 port 10000 (the first rig's); press Connect. Tested in incus: built on
  Debian, Fedora and Arch, Mercury's UI port opened and held to this computer by the firewall, the program running on
  its VNC display, Mercury's WebSocket answering on /websocket. Not yet: the Connect click and its screen with a
  real radio.
- [x] **http:// to https:// (owner, 2026-12-02).**
  - [x] Plain HTTP on the dashboard's port and the page relays' ports gets a 308 redirect to the same address over
    HTTPS (the first byte tells them apart: a TLS handshake starts with 0x16). Port 80 is redirected too when the
    dashboard is on 443 and port 80 is free and open to user services; otherwise the log says why, once.
  - [x] Decided (owner, 2026-12-02): yes. With the dashboard on 443, `web on` lowers the kernel's unprivileged-port
    limit to 80, not 443, so http://HOST/ is sent on to https:// too; it opens ports 80 to 442 to every local account
    (README says so). Scenario `relay`: Debian and Fedora 32/32.
- [ ] **Logs and a support report (owner, 2026-12-02).**
  - [x] `hamstack report [--since] [--until] [--lines] [FILE]` and the dashboard's Settings, **Support** (admins): a
    form in the bug template's layout (what happened, expected, steps, comments) and a time range, giving one zip:
    issue.md, summary.txt (version, distro, rigs, stations, devices, changed settings, doctor, versions, service
    states), logs/ per service, config/ (hamstack's config, per-rig files, its units, the Pat settings it manages).
    Callsigns, grids, the account, home directory and computer name are replaced, secret settings' values removed,
    private keys cut out; Pat's config file is never read. The browser sends its times in UTC (the radio computer may
    be elsewhere). Checked in the Pop!_OS VM from the command line and in a browser.
  - [ ] Later: "Open a GitHub issue" from Support (the owner's idea): the form's text prefilled in a new issue, the zip
    attached by the person (GitHub takes no attachment through a link).
  - [ ] `hamstack logs` with no service: every service merged in time order, `-f`, `--since`, warnings only.
  - [ ] A Logs page in the dashboard: the same, live, filtered by service and severity.
  - [ ] Debug mode: each program's own detailed logging, per radio or service, under Advanced, off by default and
    turning itself off after a while (detailed rig-control logs fill the journal). Each program's flag to be checked.
  - [ ] The report lists the log files of programs shown in the browser (fldigi, WSJT-X keep their own).
- [ ] **A simulated radio for testing modems without one (owner, 2026-12-02).** Rig control is covered: hamlib's dummy
  rig answers frequency, mode and PTT. Audio: the kernel's ALSA loopback (`snd-aloop`), one rig on each end.
  - [x] A rig's sound card can be an ALSA device by name (`hamstack rig set a audio plughw:CARD=Loopback,DEV=1`), and
    shared listening shares that device (it always took device 0). Scenario `simradio` (the VM): Direwolf to Direwolf
    both ways, 7/7.
  - [x] Data2G to Data2G, through two named pipes instead of a sound card (Data2G's `--audio-io`; `rig set RIG audio
    pipe:IN,OUT`, Data2G rigs only): b listens, a connects and sends a line, b receives it. Scenario `data2gpair`:
    7/7 in the Pop!_OS VM, Debian and Fedora (no kernel module needed).
  - [x] xara to xara, Mercury to Mercury and ardopcf to ardopcf over the loopback card (2026-12-02): b listens, a
    connects and sends a line, b receives it. Scenario `hfpair`, 7/7 in the Pop!_OS VM (xara at 175 bps, Mercury at
    3703, ardopcf at 2000 Hz bandwidth). On the loopback card xara gets a 200 ms TX queue (its 40 ms default ran dry).
  - [x] Demo mode (owner, 2026-12-02): `hamstack demo on --modem M|off|status` and Settings, Expert in the dashboard
    (turning it on kept for Expert mode, by action; off always allowed). Rigs sim-a and sim-b on the built-in
    `simradio` profile, on the loopback card's two ends; the module and its two /etc files go in the ledger, so
    `demo off` and `hamstack uninstall` undo only what demo mode did. Refused, with nothing changed, without a modem
    choice, a station, in a container, on a system install, or with the rigs already there. Scenario `hfpair` uses it:
    14/14 in the Pop!_OS VM, the refusal 2/2 in Debian; the dashboard's API checked in Debian (Expert gate, plan,
    refusal). The card itself not clicked in a browser; only the Pop!_OS VM's kernel.
  - [ ] Pat connecting through them (two Pats, or Pat and a modem in listen mode).
  - [ ] A "Simulated radio" profile and a dashboard way to set up the pair, for trying modems at home.
  - [ ] Noise and fading on the path, for tests closer to a real band.
- [x] **Winlink must not block the rest of hamstack (owner, 2026-12-01; built the same day).** Winlink stays the
  default path in the setup menu, but nothing needs it. Found on Pop!_OS 26.04: the dashboard first run stopped at
  "no station", then "not installed: pat", then "units aren't installed", each a manual step. Now:
  - [x] Pat runs once a station (a callsign) exists, unless turned off (`PatEnabled`). A new computer runs everything
    else, the dashboard included, with no station or Pat, and needs no callsign unless a modem identifies itself.
  - [x] A missing program no longer stops the start (`buildPlan`): it is a warning naming the program and how to
    install it, and only its own service fails (Pat's is left out until it is installed).
  - [x] `hamstack start` writes the services when they were never written, and says so when there is nothing to start.
  - [x] `hamstack station add` lowercases the id, offers to install Pat (its plan shown) when it is missing, and rewrites
    the services when some are in place. Importing existing Pat configs stays an offer in the setup, made only when
    some are found.
  - [x] The first run never ends on a failed step: hamstack, and with the dashboard path its dashboard, are already
    installed and running, and it says what stopped and goes on to the interface.
  - Tested: unit tests (Pat needs a station; nothing to run with no station; a failed first-run step); container
    scenario `nopat` (fldigi installs and the dashboard runs with no station; adding one brings Pat in and it runs)
    on Debian, Fedora and Arch; the full Debian suite (333 passed). Not tested: Pop!_OS itself again; whether
    uninstall removes Pat.
- [ ] **Uninstalling the account a station was moved from must keep packages the system install uses** (CodeRabbit on
  PR #13). After `setup --system --move` the service account reinstalls its programs, but packages already on the system
  are not recorded in its ledger; a plain `hamstack uninstall` of the old account can then remove a support package the
  service account still uses. Fix: record reused packages in the service account's ledger, or check other accounts'
  ledgers before removal.
- [ ] **Fresh install on Pop!_OS 26.04, x86-64 (owner notes 2026-12-01).** Found:
  - [x] 2026-12-01: `install wsjtx-improved` asked apt for a package Ubuntu and Pop!_OS do not have (Debian 13 has it; hamstack treated the whole Debian family alike), and the plan stopped at step 3. Now the plan checks apt's package lists (`apt-cache policy`, no root) and builds from source where the package is missing, saying why; with no source recipe it stops before anything runs. Checked in an Ubuntu 26.04 container (as root): the plan, and the full source build of WSJT-X Improved 3.2.1 (installed, every library found, `jt9` runs; the program itself was not opened).
  - [x] 2026-12-01: one `apt-get update` per program in a plan; now one per plan.
  - [x] 2026-12-01: answering yes to whole-desktop sharing on a desktop hamstack has not verified (COSMIC on Pop!_OS) failed `dashboard on` as a whole: Xvnc, IceWM and noVNC were never installed, and `setup` stopped there (Pat wiring and Services skipped). Now the desktop part is skipped with the reason (naming the desktop) and the rest goes on. That the desktop was COSMIC is a guess (the message only showed it was not recognised). Not done: checking whether wayvnc works on COSMIC.
  - [x] 2026-12-01 **Installed apps stay visible:** the Apps page has an Installed section listing every installed program (version, where it came from, Open for those with a screen, a link to Updates); before, programs with no browser screen vanished from the page once installed. Not seen in a browser yet.
  - [ ] **Failed installs:** (2026-12-01, part done: a failed plan now says which steps finished and are kept, which did not run, and to run it again once fixed.) Done 2026-12-01 too: a failed `hamstack install` lists other ways to get the program (`--from-source`, the distribution's package, or a packaged program that provides the same, such as `wsjtx` for WSJT-X Improved); the dashboard's install job runs the same command, so its log shows them. The terminal interface runs the same command in its terminal, so it shows them too. Check what packages exist when the plan is built (done for apt, and for pacman 2026-12-01: a package missing from Arch's repos gives the AUR answer where the catalog names one, as noVNC now does; Fedora still trusts the catalog, since dnf may refresh metadata over the network).
  - [ ] **One hamstack folder for clean uninstall** (owner decided 2026-12-01: `~/.local/share/hamstack/apps/<app>`, with a backup offered at uninstall; see `app-folders.md`. Built 2026-12-01 for every download and source build, and the backup at uninstall (`--backup DIR`); verified 2026-12-01 in containers: hamlib, Mercury, ardopcf, JS8Call and Xastir built into their folders on Debian (hamlib, Mercury and JS8Call replacing older loose copies), hamlib, ardopcf and JS8Call on Fedora, ardopcf, JS8Call and Direwolf on Arch; `rigctld` loads its own libhamlib from the folder; install, setup and modemswitch 57/57 on all three; backup and uninstall end to end in a fresh Debian container. Not built in this round: flrig (SourceForge mirror timed out) and WSJT-X): today a program hamstack downloads goes to its own folder (`~/.local/share/data2g`, `~/.local/bin/...`), and source builds go into `~/.local`, tracked file by file in the ledger. Proposal to discuss: `~/.local/share/hamstack/apps/<app>/` for what hamstack installs (links in `~/.local/bin`), next to the `profile/` folder `app-folders.md` already proposes, so uninstalling removes one folder. On uninstall, offer to copy each app's settings and data to a folder the person picks, so they can carry on without hamstack. Source builds that install with `make install` would need their prefix set to the app's folder (it changes the paths that desktop files and libraries expect: check each recipe). Ties into the three open decisions in `app-folders.md`.
  - [ ] **Shared install for several accounts** (built 2026-12-01: named accounts with member/admin/owner levels, per-account logins and lockout, TOTP two-factor with a QR code and its required setting, the Settings, Accounts tab, groups and per-rig/per-station "operate" grants enforced from one route table, open screens closing when access is lost, radio locks with requests and the audit log; grants, groups and the audit log in Settings, Accounts, the status screen without login (`/status`), and the system install, slice 1 (`setup --system`, `uninstall --system`; scenario `system` on Debian and Fedora); and slice 2 (installs through a root-owned helper that checks package names; no general sudo, even during setup; scenario `system` 16/16 on Debian and Fedora); next: moving an existing user install into a system install. Owner decided 2026-12-01: a system install run by one service account, hamstack accounts with admin levels and per-profile grants, radio locks with request and forced unlock; design in `docs/multi-user.md`, phases and open questions there). Original note: (owner use case: one station computer at an EOC with an account each for a club, the served agency's team and the operator, without installing and configuring hamstack per account, and without the accounts' services fighting over the same ports and radios). Open questions: system-wide programs (`/opt/hamstack` or distro packages) with per-user config, or one service account that runs the station and other accounts reach through the dashboard logins; who owns the radios (serial and audio devices can only be held by one service at a time, so per-user units would conflict anyway); how settings are shared. A first look suggests the service-account model (system units under a `hamstack` user, the dashboard as the shared front door with its own logins) fits best, since the radios are a single shared resource. Needs the owner's decision before design.
- [ ] **Defaults on, changeable in Settings; risky ones behind Advanced/Expert** (owner decision 2026-11-26: "a lot of the options you offer should be default settings with the option to change in settings, even if that means advanced/expert modes for potentially dangerous settings. That holds true for everything"). Settings get three levels: the normal page, an **Advanced** section (folded) for what changes what goes on the air or who can reach the station, and an **Expert** switch for licence- or shell-level things; the owner-only rule (dashboard password again) stays on everything that can transmit or expose. Inventory with the proposed default:
  - **On by default (normal Settings):** xara's screen (view only, localhost, behind the login); Data2G's page through the dashboard when the dashboard runs; desktop menu launchers, hiding the radio programs' own entries, on every install with a desktop; the PipeWire check and wait before radio programs; the recommended setup for WSJT-X/JS8Call/fldigi applied by itself when the program has no radio or sound set (a person's own choices are still never changed); Pat's recommended setup applied at setup; the transmit watchdog (its 30 s limit in Advanced); refusing a modem switch while Pat connects.
  - **On for new rigs (Advanced to change):** shared listening on the sound card.
  - **Advanced, off by default:** ardopcf's screen (its buttons can make the radio transmit; needs the firewall helper); Mercury's UI port (for mercury-qt; not a web page, so it is held in by a firewall rule, not served through the dashboard); the radio settings check fixing transmit-side settings (RPORT GAIN, power); the receive-side ones (AGC AUTO) fixed by itself.
  - **Expert, off by default:** xara's registered (VARA licence) speeds; the browser console (a shell); the dashboard Tune button (transmits a carrier); network exposure beyond this computer for modem ports.
  - **Decided by the owner (2026-11-26):** ardopcf's screen is on by itself whenever the firewall helper holds its port to this computer (Advanced to turn off); the radio settings check fixes receive-side settings (AGC AUTO) by itself when rig control starts, shows transmit-side ones (RPORT GAIN, power, data mod source) with a Fix button, and Advanced can make those automatic too; Settings get a folded Advanced section on each page plus one owner-only Expert mode switch.
  - Steps: (1) the defaults themselves (three-state settings: unset means the default); (2) Settings tiers (Advanced, Expert); (3) the radio settings check with the openRMS-Rigs profiles; (4) recommended setups and launchers applied at install and first run. All four built (step 4 on 2026-11-26).
  - Step 4 as built: WSJT-X/JS8Call/fldigi started from hamstack get their radio, and WSJT-X its sound card, where nothing is set (never a person's choice, never while open; Undo keeps it off for that program; `app-setup` setting); Pat's recommended setup at `hamstack setup`; menu entries at setup and after each install on a computer with a desktop session installed (`launchers` setting; `launcher remove` sticks); setup no longer asks about Data2G's page (it comes through the dashboard).
  - Profiles per program (owner asked 2026-11-26: "shouldn't you get to pick the profile for the different modes ... or at least have an easy way to know what one to pick"): each program has a recommended profile (ardopcf → Winlink ARDOP; xara, Mercury, Data2G → Winlink VARA; WSJT-X, JS8Call → FT8; fldigi → PSK31), changeable per rig on the Radios page or `rig set RIG radio-profile PROGRAM=PROFILE`; the check uses the profile of the program that has the radio (a radio program while open, else the modem), and its fixes run when WSJT-X/JS8Call/fldigi start from hamstack too. Fix only for the profile in use. Seen on the Pi 2026-11-26: WSJT-X started from the dashboard took the radio from xara, checked it against the FT8 profile (17 settings read, nothing to fix) and the owner made an FT8 contact; xara's check on its return used the VARA profile. Not seen: the AGC OFF to AUTO fix at a program's start (the radio's AGC was not OFF when either check ran; the same fix was seen for the modems earlier). The terminal interface picks them with `p` on the Rigs tab (built 2026-11-26).
- [ ] **Dashboard walkthrough fixes** (walkthrough on the Pi 2026-11-26; owner decisions the same day). Order: (1) rig editor fix (done: one modem list, `config.ModemChoices`; the dashboard's editor lacked xara and ardopcf, so saving a rig running one stopped it); (2) one home per setting and consistent wording (done); (3) WSJT-X on the real radio (done 2026-11-26 after Apply on its page turned TCI audio off: an FT8 contact).
  - Built 2026-11-26: per-setting defaults (`config.SettingDefaults`, Back to default, `D`, `config changed|default|reset`); full reset; a radio's switches and the Tune button on its Radios page, Settings lists the other homes; Services lists services only; one wording for switching, start at login, Open; effective reach on Network and the Radios page; Pat behind the dashboard login by default (seen on the Pi); restart markers only for what a service reads; start-at-login warning for a second radio program. Incus Debian setup/network/apps/modemswitch 84/84.
  - Mercury's "web page" is a WebSocket for the mercury-qt program (its help: `-G` "WebSocket server for mercury-qt"), with no setting for its listen address and no password: it is now called its UI port, the dashboard no longer offers an Open link to it, and the way to hold it in is a firewall rule on the Network tab. Next: FLRig built (see FLRig below), not tried on a radio. Built: the `relay` container scenario (Pat's page through the dashboard; `hamstack dashboard password --stdin` sets the password for it), Debian and Fedora 11/11.
  - **One home per setting:** remote access (dashboard password, HTTPS, whole-desktop sharing) in Settings, Remote access; restarts, start at boot, groups and updates on the Updates page; the grid on Sites; per-radio switches (xara's screen and monitor, shared listening, transmit-side fixes, ardopcf's screen, Data2G's page password, the Tune button) on the radio's page; start at login on each program's page; Pat shown once. Other places link to the home instead of copying it.
  - **Wording:** one verb for switching modems, one form for start at login, "Open" for opening a program, and every on/off switch saying which way it is now.
  - **Start at login for every app** (owner: "all apps should have the options to start"), radio programs included.
  - **xara's monitor off by default** (owner, 2026-11-26; was on), turned on in Settings.
  - **Best-practice defaults, each one revertible:** every setting that differs from its default gets "Back to default"; and one "Reset hamstack to its defaults" for the whole of hamstack's own settings (shown first, confirmed; never the Winlink password or other programs' own files beyond what hamstack documents).
  - **Access to every web page and port:** for each one, who can reach it (this computer, the local network, any network / 0.0.0.0), enforced by its bind address or the firewall helper, and optionally a login in front: the dashboard's own login (one central set of logins) for programs that have none, Pat first; logins set from the terminal or the dashboard. Show what is actually listening, not the setting alone (the Radios page showed xara's localhost ports as reachable by "anyone").
  - **FLRig** (researched 2026-11-26 from flrig 2.0.12 and hamlib source; not tried on a radio): flrig cannot use rigctld (only its own drivers, raw CAT over TCP, or another flrig), so the one way to share is flrig owning the serial port and rigctld as its client through hamlib's FLRig backend (model 4, `127.0.0.1:12345`, the `flrig` radio profile hamstack already has): frequency, mode, VFO, split, PTT, RF/AF/mic gain and power; AGC read only; raw commands through `rig.cat_string`. Built 2026-11-26: under the flrig profile, opening FLRig from hamstack restarts that rig's rigctld once FLRig answers on 12345; under any other profile the Apps page and the launch log say FLRig cannot share the CAT port; flrig's XML-RPC (12345, every interface, no login, can key the radio) is on the Network tab with "this computer only" as its setting (a firewall rule holds it in). Not tried with FLRig on a radio.
  - **Full reset** (owner chose 2026-11-26: settings and access rules): every setting back to its default and every port's access rule back to the safe default (this computer only, never wider); rigs, stations, sites and the dashboard password stay; a backup of the config first and the list of changes shown before it runs.
  - **Start at login with two radio programs** (or one and the modem): they would fight over the radio; warn when a second one is set to start.
  - Smaller: the false "restart needed" marker for pat and rigctld; "Update hamstack" offered when up to date; Updates and Settings blank while loading; the Radios page lacks the station line and notices.
- [ ] **Terminals in the dashboard** (owner asked 2026-11-26, future): two kinds, each with its own warning. (1) A hamstack terminal: a terminal window in the browser that runs only the hamstack command line and its terminal interface (no shell), so the station can be run remotely from the web; normal Settings, with a warning that whoever is logged in to the dashboard can change the station and make it transmit. (2) A full terminal session (a shell as this computer's user) in Expert mode only, with a stronger warning (full control of the computer), asking for the dashboard password again. Today there is one opt-in "Interactive CLI / TUI console" in Remote access (Expert) that gives a full shell; it becomes (2), and (1) is new.
- [x] **Remove, reinstall and rebuild one program** (owner asked 2026-12-02, for rebuilding xara with registered speeds):
  `hamstack remove`, `hamstack reinstall` (also `rebuild`), the terminal interface's `x`, the dashboard's Remove…,
  Rebuild…/Reinstall…, and a rebuild offered when xara's build setting changes. `uninstall NAME` now refuses (before,
  `hamstack uninstall --yes xara` removed all of hamstack). The package removal check now runs from `/` (rpm gave up in an
  unreadable folder, so Fedora kept packages it could have removed). Scenario removeapp: Debian and Fedora 11/11.
- [x] **Found while taking the screenshots (2026-12-02), fixed after v0.3.4:** a serial radio with no port assigned
  showed as "present" (Rigs tab, `hamstack rigs`, site detection); the dashboard's guided setup showed the Winlink modem
  list before a radio and Winlink were chosen (an inline `display` beat `hidden`); the dashboard's radio buttons were
  stretched to full width.
- [ ] **A `hamstack-vnc@APP` unit kept running after its unit file was gone** (seen in the Debian container after the
  Mercury UI tests; it failed the sites scenario's "nothing running" check until stopped). Not diagnosed: `hamstack units
  remove` may not stop app displays, or only the scenarios' `reset` misses them.
- [ ] **Review follow-ups (PR #14, CodeRabbit, 2026-12-02), test design, not bugs:** pass system access in as a parameter
  so tests can fake it: the support report's collection (files, commands), xara's `--help` probe, the Radios page's
  sound card list, the remote desktop's user-manager lookup. From PR #15: move Ragtime's port planner (ragtimeEdits) into
  internal/, and pass the PipeWire recorder into audio.MeasurePipeWire. The fixed findings are in the commit "Review fixes".
- [ ] **xara-monitor** (on hold, owner 2026-12-02, until xara has it again as a feature): anelson's xara ships its
  monitor as a separate program, xara-monitor, which hamstack installs but does not run; the monitor setting starts
  xara without --monitor and says so.
- [x] Small fixes (2026-12-02): setup's closing line gives Pat's address through the dashboard when the dashboard
  serves it; Pat on or off is no longer a setting with a "default" (it is setup's choice, and going back to the
  default turned Pat on for a station without Winlink), so the full reset leaves it alone.
- [ ] **xara** (owner asked 2026-11-25; decided then that hamstack would not build it, because the original author withdrew it and NR5P's fork had no Linux release or current tags. Changed 2026-12-02, owner: build it from https://github.com/anelson/xara, which tags releases). Built: modem kind, unit, Pat wiring, docs, screen (view-only, relayed), `xara-registered`; `hamstack install xara` builds the latest tag with cargo (Debian, Fedora, Arch in incus); the registered build (Expert, off by default: `install xara --registered`, a checkbox in the dashboard's install dialog, a Settings toggle) adds `--features registered`. anelson's xara has no `--monitor`: hamstack turns the monitor setting off with it. Next: run `xara-monitor` as a companion; switch the FT-DX10 to it and try a VARA gateway (owner transmits); offer Pat's gateway list filtered by service code (`XARA`, `MERCURY`, `DATA2G`). Also: refuse a modem switch while Pat is connecting (done).
- [ ] **One page per radio** (owner asked 2026-11-25; step 1 built and seen on the Pi): `/radios` with Radio, Modems, Sound (shared listening, receive-level check), Pat and Ports.
  - Next:
    - (a) A "Radio setup" section: read checks over rigctld from openRMS-Rigs profiles (`~/Projects/openRMS/openRMS-Spec/rigs`, local API :8790, `/dump.json` to bundle), with Fix for the steps a profile allows.
    - (b) Remove the copies elsewhere: the Radio card on Overview becomes a summary linking to the radio's page, modem rows on Services link here, and Settings keeps only station-wide things.
    - (c) The TUI gets the same grouping.
- [ ] **Shared audio layer** (owner asked 2026-11-25; stage 1 built, not yet on a real card).
  - Stage 1 (built): per-rig ALSA dsnoop/dmix/plug config given only to hamstack's services through `ALSA_CONFIG_PATH` (seen working with a null device on the dev laptop). Opt-in `shared_audio`; Mercury, ardopcf and Direwolf use it; `hamstack audio device|test RIG`.
  - Next:
    - (a) Done 2026-11-25 on the Pi (owner OK): shared-audio on for ftdx10, Mercury restarted onto it, and `hamstack audio test ftdx10` recorded twice at once while Mercury ran. Shared audio is left on there. Still to do: an on-air Winlink session through Mercury on the shared device, and ardopcf on it.
    - (b) rigctlWeb's monitor uses `hamstack audio device`.
    - (c) Stage 2: several modems listening at once, with a transmit lock (the one with a session owns PTT; the others report busy). That is the base for a trimode RMS-style gateway.
    - (d) Data2G through the shared device (PortAudio lists devices with a hint).
    - (e) PipeWire machines: use the pipewire ALSA plugin when PipeWire manages the card.
- [ ] **hamgo and integrations — progress 2026-11-15:** steps 2 and 3 done locally in `~/Projects/hamgo` (own git repo, no remote, nothing tagged): module `github.com/ATCUSA/hamgo`, MIT + free-forever README + DONATING, CI file, rules tests (stdlib only, no host imports, no cgo), `safetext`, `rigctl` (rigctlWeb's client and caps parser plus `Abort`, `Caps.FullWatts`, `Caps.PowerRange` from hamstack), `rigctl/rigctltest` (fake rigctld checked against Hamlib 4.7.2's dummy), `docs/STAGED.md` (sources, staging window), `scripts/check-staged.sh`; local workspace file at `~/Projects/.hamgo-work/go.work` (use only with `GOWORK=`). Next: step 4 is the owner gate (create/push `ATCUSA/hamgo`, tag v0.1.0). Audio stays in rigctlWeb until its "move day" (step 9). Original item:
  **hamgo and integrations** (owner decisions 2026-11-15; plan of record: `docs/architecture/hamgo-and-integrations.md`, 18 migration steps, step 0 = this box). Library `github.com/ATCUSA/hamgo`, rigctlWeb is an integration, hamstack audio reaches rigctlWeb parity through hamgo. Stop and ask the owner before: creating/pushing the hamgo repo, tagging, module path changes, merging to main. Open questions are in section 7 of the doc.
- [ ] **Show what needs attention after an update** (built 2026-11-15, verify in the browser): Overview banner from the doctor checks (hide for now; link to Settings, Doctor); repair prints "close and open open programs again". Not done: marking a running app display that started before a fix.
- [ ] **IceWM look (Infadel2, built 2026-11-15):** theme file in ~/.local/share/hamstack/icewm via ICEWM_PRIVCFG, only when the package ships the theme; never touches ~/.icewm. Verify on the Pi, then on Arch/Fedora that Infadel2 ships there.
- [ ] Push the branch and open a PR; tag a release so the plugin validator is installable (then publish the plugin AI-prompt one-liner and website page; ask where the website lives).
- [ ] App folders (`docs/app-folders.md`): waiting on three decisions from the owner (shared logs vs private, seed once vs adopt, convenience of settings for hand-launched apps).
- [ ] Plugin runtime (install, run as user service, proxy at `/plugin/<id>/`, HTTPS for microphone, stop the modem under audio plugins, watchdog that unkeys if a plugin dies). Wait until rigctlWeb has base-path support so a real plugin exists to test.
- [ ] Voice plugin (`~/Projects/hamstack-plugins/voice`): first run on a laptop with fake devices, then the radio's sound card at low power; test in a browser (microphone, AudioWorklet, PTT); Opus later; ID reminder minutes as a setting.
- [ ] rigctlWeb changes for plugin use (list in `docs/plugins/rigctlweb-changes.md`) if the owner wants them done on a branch.
- [ ] Panel ideas from rigctlWeb to consider: VFO A/B and split, RIT/XIT, per-band memory, passband width, tuning step, AGC/preamp/attenuator.
- [ ] Plugin ideas (`docs/plugins/ideas.md`; folders exist under `~/Projects/hamstack-plugins/`): world clock, PSK Reporter map, SHARES/MARS/CAP dashboards, small login (needs clarifying).
- [ ] Re-run the plugin AI-prompt blind tests after the latest wording changes.
- [x] **Audio monitor removed from the v1 release (owner decision 2026-11-15):** the thin Listen button, `/ws/audio` relay and `internal/audiomon` were a cut-down copy of rigctlWeb's monitor. Audio comes in v2 from rigctlWeb's code through hamgo, with its full feature set. The removed work is in git history (commits "Audio monitor: ..."). Pi findings to carry into v2: PipeWire capture works with 2 shared listeners and leaves nothing running; the card is free when idle but PipeWire keeps it a few seconds after a capture, during which direct ALSA (ardopcf with a `plughw:` device) fails busy; `pipewire-alsa` is not installed on the Pi; no `pactl`/`parec` there (ffmpeg listing); the card is found by the node name, not the ffmpeg description. Options for the contention: install `pipewire-alsa`, yield to modems, or listen only when no modem runs.
- [ ] **Shared packages** (superseded by the hamgo item at the top of Planned; first-pass analysis in `docs/modules.md`): rigctld client (3 copies), audiomon (2), plugin manifest. Waiting on the owner: library name, which client API leads, module path rename, and the push go-ahead.

## Done (recent)
- [x] 2026-11-25: **Stuck transmitter on the Pi; transmit watchdog.**
  - What happened: on an ARDOP connect through the shared card, ardopcf hung right after PTT-TRUE. The radio was keyed about 3–4 minutes (around 5 W, 7.100.500). Pat's abort did not release it; stopping ardopcf did, through the unit's unkey step.
  - Cause: the shared playback path (dmix).
  - Fixes:
    - Modems now listen through the shared card but transmit on the card directly.
    - HF modems run supervised (`superviseModem`), with a PTT watchdog through rigctld: keyed more than 30 s means unkey and restart the modem.
    - hamlib's dummy radio runs with `-P RIG`, so keying can be tested.
  - Tests: incus `txguard` (passes on Debian), unit tests for the guard.
  - The dmix hang itself is not understood (ardopcf's TX open after the key-separation fix); playback stays off the shared layer.
- [x] 2026-11-25: **Platform fixes from the Pi session (after deploying v0.2.0-7):**
  - **Update banner nagged about vnc and novnc:** they are distribution packages whose newer upstream release is not packaged yet. They now get the status `newer upstream, not packaged yet` (`updates.NotPackaged`), which is shown with its explanation but not counted. A package that does have a newer version ready still counts. It uses `apt-cache policy` / `pacman -Si` (Fedora: unknown, so it still counts).
  - **Checks at boot said "network is unreachable" for an hour:** an update check that found no network now says so plainly and is repeated after 2 minutes.
  - **Firewall install from the dashboard failed with only "exit status 1":** the dashboard ran it inside itself with `sudo -n`. Firewall, group and browser-component plans now run as jobs (`hamstack plan NAME --yes`), with the password dialog when sudo needs one.
  - **"Permission needed: hamstack system allow" blocked update, restart and shut down:** those already took the password through the dialog. The page no longer stops them, and `system allow` is described as an optional, one-time way to skip the password.
  - **Pat's page:** the recommended setup comes before the settings, open when it has something to apply and folded ("all set") when not.
- [x] 2026-11-25: **More than one HF modem per rig** (owner asked). Built: `alt_modems`, `hamstack rig switch`, Switch buttons on the Radio page, and Services adds an unused modem as one to switch to. With ARDOP alongside a VARA-style modem, ardopcf moves to ARQ+4/+5 and Pat gets both addresses. Tested: unit tests and incus `modemswitch` on Debian. Not tried on the Pi or a real radio. The TUI has no switch yet.
- [x] 2026-11-25: **ardopcf's screen** (owner asked).
  - Off by default, `ardop_gui` per rig, turned on through the owner password.
  - Needs the firewall helper with its port approved. The firewall rule is applied each time ardopcf starts, and without it ardopcf starts with no screen.
  - Shown only through the dashboard at `/ardop/RIG/`: the page and script are fetched from localhost, the `ws://…/ws` line is rewritten to `wss://…/ardop/RIG/ws`, the socket is relayed same-origin only, and it closes with the login.
  - Seen in incus: `--webgui` works, the page binds 0.0.0.0 (as the source says), and the script line matches. The proxy has unit tests with a stand-in. Not seen on the Pi.
- [ ] **Found 2026-11-25:** ardopcf's command and data ports (ARQ+0/+1, or +4/+5) listen on every interface with no password (seen in incus). Like Mercury's, they should default to "this computer only" where the firewall helper is installed. Today their network-access default is "all".
- [x] 2026-11-25: **"1 software update available" that never cleared on a development build.** The Pi runs `dev-944a5b4-…`, whose hamstack row has the status "development build; release available", and the banner and the Updates list counted that as an update. A development build is not behind a release (installing v0.2.0 over it would go back), so it is no longer counted; the note on the hamstack row still says what it is. A build stamped by `task build` (`v0.2.0-6-g…`) compares as up to date.
- [x] 2026-11-25: Follow-ups to the hardening:
  - An open screen keeps its login alive while it is used (keys or mouse within 5 s); one left alone does not.
  - The ardopcf busy-card message says the service gives up after a few tries and how to start it again.
  - The apps scenario's dependency assertion accepts hamlib already being installed.
- [x] 2026-11-25: **Dashboard hardening** (review items; unit tests, some with mutation checks; not yet seen in a browser on the Pi).
  - Logins:
    - Password checks count against the 5-in-10-minutes limit as they start, so parallel guesses are limited. At most two hashes run at once, and old failure records are dropped.
    - The first login after the password is first set is no longer thrown away.
    - The login form is limited to 4 KB, and multipart forms are refused.
  - The dashboard server has an `IdleTimeout`, and its error log keeps everything but TLS handshake noise.
  - `next=` after login refuses control characters, so "/<tab>/evil.example" can't redirect to another site.
  - Open VNC/console relays close within 5 s once their login ends (logout, expiry, password change).
  - Turning on the console or tuning, and changing the password, need the dashboard password again (`ownerOnly`; the page asks).
  - A rig setting can't change the power between a tune's power drop and its "tuning" flag.
- [x] 2026-11-25: **From the Pi logs (ARDOP).** Three fixes, built and tested here, not yet on the Pi.
  - **Pat's ARDOP address:** "ARDOP TNC initialization failed: dial tcp: missing address" means Pat's `ardop.addr` was empty. `pat sync` fills it, but switching a rig's modem never said so. Changing a modem now names the Pat settings that differ and how to apply them (Pat's page, or `hamstack pat sync`). It works from the dashboard (Services, Settings → Rigs) and the TUI.
  - **Busy sound card:** ardopcf stopped at once with "Device or resource busy". It now waits up to 8 s for the card to be free, since a sound server lets go a few seconds after its last client. If the card is still held, the log names the program and pid (`internal/audio/holders.go`). The cause on the Pi is not confirmed yet: run `fuser -v /dev/snd/pcmC2D0*` there while it fails.
  - **"Installed, not in use":** it now offers "Use on RIG instead of MODEM" for a rig that runs another HF modem, instead of only "every rig already has a modem".
  - Not a bug: Pat's "vara initialization failed ... 8310 refused" is Pat's VARA transport pointing at Mercury/Data2G, which do not run while the rig uses ardopcf.
- [x] 2026-11-25: **`system reboot --dry-run` and `system shutdown --dry-run` no longer reboot or power off.** They print the command they would run and stop. The power action is a variable, so the test can never reboot anything.
- [x] 2026-11-25: **Dashboard kept saying updates were available after updating.**
  - Cause: the dashboard keeps program versions in memory for an hour, and updates run in another process (a job, or a terminal), so it never noticed. Running the update again forced a fresh check, which is why the notice cleared then.
  - Fix:
    - The dashboard reads `updates.Fresh()`. It compares a cheap fingerprint of the installed programs' files (path, size, time; `versions.Locate`, nothing run) at most every 5 s, and re-reads versions in the background when it changed.
    - Install, system and self jobs also call `updates.Recheck` when they end.
    - Latest versions still come from the disk cache, so this adds no GitHub requests.
  - Checked: unit tests, including a mutation check. Not seen on the Pi yet.
- [x] 2026-11-25: **sudo password kept away from source builds.**
  - Before: every step of a dashboard job inherited `SUDO_ASKPASS`, and the askpass socket gave the password to anyone who asked, so a source build's `configure` could get root.
  - How the password travels now:
    - The job passes it on a socket pair as fd 3, which the hamstack child reads and closes at start (`install/sudo.go`).
    - Only steps built by `priv` get it, on a socket as input, given only to the system sudo (root-owned setuid in /usr/bin or /bin, never `PATH`'s first).
    - The command runs as `sudo -k -S -p '' -- sh -c 'exec "$@" </dev/null' sh CMD`, so a NOPASSWD rule can't leave the password on the command's input. Real sudo does leave it without the wrapper; the test run showed this.
    - `verifySudoPassword` and `runPrivileged` use the same system sudo and socket.
  - Also:
    - Passwords with line breaks are refused, and `hamstack askpass` is removed.
    - The firewall's sudoers rule goes through `sudoersFileStep` (temp file, `visudo -cf`, `install -m 0440`), like `system allow`.
    - New incus scenario `sudo` (real sudo; password and NOPASSWD accounts; system update, install, source build, dashboard repair, firewall install; fake sudo first on PATH).
    - `incus-test.sh` now removes a stale `~/.local/bin/hamstack` in the test user's home.
  - Results:
    - Debian: everything passes.
    - Fedora and Arch: all password checks pass; ardopcf does not compile (GCC 15, see below); Arch dashboard repair fails (`novnc` is AUR-only).
  - Not checked: the dashboard dialog end to end.
- [ ] **Found 2026-11-25:** all three test containers had a stale root-owned `~/.local/bin/hamstack` (Nov 13) first on the test user's PATH, so incus results from them before today may have tested that old binary. Re-run the full suite on all three distributions before the release.
- [ ] **Found 2026-11-25:** `ardopcf` source build fails on Fedora and Arch (newer GCC: `void f()` declarations rejected, C23 default). Probably needs `-std=gnu17` in its CFLAGS; verify in incus.
- [ ] **Found 2026-11-25:** `hamstack dashboard repair` fails on Arch: `novnc` is not in the official repositories (catalog says distribution package).
- [ ] Plan lines in a job log show the sudo wrapper unquoted (`-p ""` is invisible); `Step.Display` should shell-quote.
- [x] 2026-11-25: `task check` green again: gofmt on `internal/web/server.go`; data race in job stop fixed (the process group id is copied under the lock after Start, and a stop that arrives while a command is starting is acted on); `.station-build/` (Pi cross-build cache, 379 MB, committed by mistake in the previous commit) untracked and ignored. Then the branch was squashed into one commit on top of `origin/main` (no cache, no personal values in history; non-neutral callsigns in README, docs, site and tests replaced). The old history is kept locally only, in branch `backup/pre-squash-2026-11-25`: never push it.
- [x] 2026-11-15: all 37 native `confirm()` boxes replaced by the in-page `askConfirm` dialog (Cancel and Escape say no; tuning dialogs focus Cancel). Checked in a browser: yes/no/Escape. Individual buttons not each clicked.
- [x] Multi-window apps: IceWM verified on the Pi (2026-11-15), the waterfall window is reachable. Doctor "dashboard components" check and `hamstack dashboard repair` (fix button runs as a job with the password dialog) installed it.
- 2026-11-15: logo and favicon; tune message judges the final SWR; `ardopcf` as a modem kind with unkey-on-stop; installed-but-unused programs shown; catalog visibility test; password prompt for jobs and power actions; plugin validator and docs; feedback on every action.
