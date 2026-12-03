# Browser dashboard and remote access

The optional HTTPS dashboard shows service status and controls, rigs, sites, stations, devices, programs, settings, network endpoints, checks, logs, GPS and maintenance. It refreshes service status while open. Guided setup offers it; the terminal Settings tab can enable it later.

```sh
hamstack web check
hamstack web on --access local
hamstack web on --desktop --access network
hamstack web on --cert /path/cert.pem --key /path/key.pem
hamstack web password
hamstack web off
```

New setups use a generated self-signed certificate unless a certificate and key are supplied. Browsers will ask you to decide whether to trust a self-signed certificate. A dashboard password is required and stored as a hash. Existing dashboards keep their previous access setting; inspect it before changing it. Certificate files at configured paths can be replaced on renewal. Automatic ACME provisioning is a future feature.

### Logins

- **Wrong passwords:** after five wrong passwords from one address in ten minutes, the dashboard stops checking passwords from that address for five minutes. Passwords sent at the same time count too, and at most two passwords are checked at once.
- **Ending a login:** logging out, a login expiring (12 hours without use) or changing the password also closes any app or desktop open in the browser through that login, within a few seconds.
- **Owner-only changes:** these ask for the dashboard password again, even when you are logged in:
  - turning on the browser console (a terminal as this computer's user);
  - turning on tuning from the dashboard (it keys the transmitter);
  - turning on Expert mode, ardopcf's screen, xara's registered speeds or Mercury's UI port on the network;
  - setting Data2G's page password;
  - changing the dashboard password;
  - turning off "two-factor sign-in required";
  - letting a port be reached from beyond this computer (Network, or a station's access);
  - turning off "Pat's page through the dashboard" or "Data2G's page through the dashboard" (the page would leave
    the dashboard's login for the station's own access).

### A system install, for a computer several people use

    hamstack setup --system winlink                   # as an admin with sudo; then the usual guided setup
    sudo -u hamstack /var/lib/hamstack/.local/bin/hamstack status
    hamstack setup --system --move                    # or: move this account's station into one
    hamstack uninstall --system [--backup DIR] [--remove-data]

The station then belongs to the computer, not to whoever installed it: a `hamstack` service account (no login
shell, home `/var/lib/hamstack`, in the serial and audio groups) runs it, and its services start at boot with nobody
logged in. Everyone uses it through the dashboard's accounts. Setup shows every root command first, refuses while
another account's hamstack is running, and the account gets two narrow sudo rules, never general sudo: one for its
system updates, reboot and shut down (the exact commands `hamstack system allow` writes), and one for a root-owned
copy of hamstack at `/usr/local/lib/hamstack/hamstack-root` whose `root-helper` installs packages (every name
checked; nothing else passed through) and lowers the dashboard's port limit. So programs install from setup and from
the dashboard as for a person. The helper is a copy made at setup: after hamstack updates itself, an admin runs
`hamstack system helper` to refresh it (until then, a program a newer hamstack added is refused). Not part of a system install: whole-desktop sharing and desktop menu entries, which
need someone's own login.

`--move` turns the station you already run into a system install: your account's services stop (your settings and
programs stay where they are), the account is made as above, your station's settings and data (hamstack's, Pat's
settings and mailboxes, the programs' settings) are copied to it as root, so Pat's config is never opened, the paths
in it that pointed into your home now point into the account's, the programs hamstack had installed for you are
installed again for the account, and its services start.

### Accounts and two-factor sign-in

The dashboard password is the **owner** account. On a station with one person nothing changes: leave the name empty
and log in with the password. For more people, add accounts (`hamstack dashboard user add NAME`, member by default),
each with its own password, kept hashed in `accounts.json` beside the password file (readable by you only):

- **member:** sees the station; operates only what it is granted (below), and changes no settings.
- **admin:** also changes settings and runs installs.
- **owner:** also makes the owner-only changes above, after typing their own password again, and is the only one
  who opens the browser console or the whole desktop (with either, anyone could make themselves the owner).

**What a member may operate** is given per profile, to an account or a group: in Settings, Accounts (Groups,
Grants), or from the station computer with `hamstack dashboard access`:

    hamstack dashboard access group eoc k0club k0eoc      # a group and its members
    hamstack dashboard access grant @eoc rig:hf operate   # its radio, modems and programs
    hamstack dashboard access grant k0club station:k0test operate   # its Pat page (with the rigs Pat uses)
    hamstack dashboard access list

A profile is `rig:ID`, `station:ID`, or `*` for everything. **compose**, for a station only, lets a member read and
write that station's Winlink mail in Pat's page (and use its forms) without connecting, and takes no radio; it is
granted the same way (`... grant k0club station:k0test compose`). Pat opens its forms in a window of their own that the browser treats as another site, so the dashboard gives each one a pass, ending with your login, that lets it load the form's files and submit it, and nothing else. A pass lasts no longer than your login; restarting the dashboard drops it (as does opening very many forms), so open the form again if it is refused. Tried in Chromium only: a browser that blocks third-party cookies may not load a form's styles or scripts, and Pat's editor for text-only templates needs its script to submit. Pat's own settings page and its settings API hold
the station's Winlink password, so they are for admin and owner accounts only, whatever the grants. Only
connecting (and Pat's "QSY", which tunes the radio) takes the radios' locks; reading mail does not. "Operate" is what can make the radio transmit: rig control
(frequency, mode, tune), starting and stopping a rig's services, ardopcf's screen, Data2G's page for that rig, and
Pat's page (which needs the station and every rig with a modem, since Pat connects through any of them), and
xara's screen for that rig. A radio program (WSJT-X, JS8Call, fldigi) needs it
on every active rig with an HF modem, since opening one stops all of those modems; the other programs (FLRig,
Xastir, the fl suite) need it on every active rig, since they can key a radio too. An open screen closes within
seconds when its account loses the grant or the level it was opened with. Without a grant a member only watches. Anyone
logged in may stop a transmission. A grant on a rig or station that no longer exists does nothing.

Changing an account's password, or removing it, ends that account's logins within seconds; other accounts stay
logged in. Settings, **Accounts** in the dashboard: everyone changes their own password and sets up two-factor
sign-in there (scan the QR code with the app); admins and owners also add and remove accounts, change levels and set passwords (an admin cannot
touch an owner account or make a new owner; an owner can also reset another account's two-factor). Every change
asks for your own password again. From the station computer, `hamstack dashboard user list|level|password|remove`
does the same. If `accounts.json` gets damaged, the
owner's password keeps working (even when two-factor is required, since the owner's second factor is kept in that
file) and the other accounts are kept out until it is fixed. Settings' "dashboard password"
change sets the owner account's password; other accounts change theirs with `hamstack dashboard user password NAME`.

**Status screen.** `https://HOST/status` shows what the station is doing to anyone who can reach the dashboard,
with no login: each radio's frequency and mode, whether it is transmitting and whether it is in use, and the
services' state. Nothing else: no account names, mail, settings, logs or controls. Who can reach it is the
dashboard's own access (Network). It is off by default; Settings, "Status screen without login" turns it on (an
owner-only change).

**One operator per radio.** On a station with more than one account, the first account to operate a rig from the
dashboard (rig control, a radio program's screen, the rig's services or modem pages) holds it; anyone else is told
who has it and can **Request access** from the bar under the page header. The holder sees the request on every page
and can hand it over or decline with a reason. With no answer within the request time (Settings, "Radio request
time", 5 minutes by default) the radio is handed over and the holder is logged out. Every handover (accepted, unanswered,
or because the holder released it or logged out with a request waiting) waits while the radio is transmitting, the
holder keeping it meanwhile, for up to 2 minutes; then it goes ahead without unkeying (hamstack unkeys only what it
keyed). With nobody waiting, logging out or Release frees the radio; an admin or owner can release anyone's after typing their own password. An open screen
on that radio closes when it changes hands. Locks hold for the dashboard only: the terminal interface and the
command line on the radio computer itself are not held by them.

**Audit log.** Logins (and wrong passwords), logouts, account and grant changes (from the dashboard or the command
line) and every lock taken, released, requested, answered, handed over or forced are written to
`~/.config/hamstack/audit.log` (readable by you only), with the account and, for what came through the dashboard,
its address. At 1 MB it is moved to `audit.log.1` (one older file is kept). Admins and owners read it in Settings,
Accounts (Audit log). Not logged yet: settings changes and individual transmit actions.

**Two-factor sign-in** (the 6-digit codes of any authenticator app, TOTP): `hamstack dashboard user 2fa NAME` shows a
key and an `otpauth://` address to add to the app, asks for a code to prove the app and this computer agree, then
turns it on and shows 8 single-use recovery codes, once. That account's login then asks for a code after the password.
Wrong codes count toward the same lockout as wrong passwords (only a right password and a right code clear it), and
each code works only once. Settings, "Two-factor
sign-in required" (off by default, recommended, more so when the dashboard is reachable from the network), keeps
accounts without it out until they set it up. It can only be turned on once the owner account has it, so it cannot
lock the owner out. A full reset leaves it as it is.

  Turning the others off does not ask: that makes nothing more dangerous.

### The administrator (sudo) password

Some dashboard actions need root: installing or updating programs, a system update, repairing the dashboard's packages, reboot and shut down. The dashboard shows why and which commands would run as root, then asks for your account's password for that one action. It checks it with a single `sudo -k` attempt. After three wrong passwords it stops asking for 15 minutes, so that it cannot get your account locked.

The password is kept in memory only while the action runs. It is never written to a log, a file, a command line or an environment variable.

- **Reboot and shut down:** the dashboard runs the one `sudo` command itself, with the password on that command's input.
- **Installs, updates and repairs:** these run as a job. The hamstack program that carries out the job receives the password on a private socket, which it reads and closes before it starts anything. It then gives the password only to the system's own `sudo` (the root-owned, setuid one in `/usr/bin` or `/bin`, never a `sudo` found earlier on `PATH`). It does this for each step that runs as root, and the password goes on that step's input. The command run as root gets an empty input, so a `NOPASSWD` rule that never reads the password cannot pass it on to the command. The other steps of a source build run code downloaded from upstream. They get no socket, file, helper program or environment value that leads to the password.

What this does not protect against:

- Another program running as your user that can read hamstack's memory. Linux allows this between programs of the same user when `kernel.yama.ptrace_scope` is 0.
- A program that replaces a hamstack binary you can write to, such as `~/.local/bin/hamstack`, before the next job starts it.

What has been tested: real `sudo` in incus containers (`scripts/incus-test.sh --only sudo`). The tests cover:

- an account that needs its password and one with a `NOPASSWD` rule;
- right and wrong passwords;
- system update, a package install, a source build and dashboard repair, with the password passed the way a job passes it;
- a fake `sudo` placed first on `PATH`.

All of it passes on Debian. On Fedora and Arch every password check passes, but two things fail for reasons that have nothing to do with the password: the `ardopcf` source build (newer GCC rejects its code) and, on Arch, dashboard repair (`novnc` is not in Arch's official repositories). The dashboard's password dialog itself has only been tested against a fake `sudo`.

## Apps and the whole desktop

TigerVNC gives each supported app its own virtual display. noVNC displays it in the browser through the authenticated HTTPS dashboard. Choose an installed app on the dashboard or use `hamstack app open wsjtx --browser`. A native VNC viewer can instead use an SSH tunnel to the localhost port shown by `hamstack app open wsjtx`. VNC servers themselves remain on loopback.

The optional whole-desktop share uses x0vncserver on X11 or wayvnc with a compatible Wayland compositor. `hamstack web check` reports the detected requirements. wayvnc does not support GNOME, KDE/Plasma or Weston; an unknown compositor is reported as unverified. On COSMIC (Pop!_OS) the desktop is shared to watch only: COSMIC gives wayvnc screen capture but not the virtual pointer and keyboard it needs to control the desktop, so hamstack starts wayvnc without input (checked on Pop!_OS 26.04, COSMIC 1.12, in the test VM); operate programs through their own app displays, which work there as anywhere. A compatible session and its capture and input protocols must be running for desktop sharing to work. Individual virtual-display apps do not require an existing desktop session.

## Settings levels

Safe features are on by default, and every one can be turned off in Settings. Settings has three levels:

- **the normal list:** everyday switches, among them each radio's xara screen and monitor, and Data2G's page through
  the dashboard;
- **Advanced** (folded): what changes what goes on the air or who can reach the station: shared listening on a
  radio's sound card, ardopcf's screen (whose buttons can make the radio transmit);
- **Expert mode** (a switch; turning it on asks for the dashboard password): xara's registered VARA speeds, Mercury's
  page on the network with no password, the browser console and the dashboard's Tune button.

Expert settings can always be turned off. Turning one on needs Expert mode, and the server refuses it otherwise
(hiding the button is not the protection). Each one also asks for the dashboard password again. The terminal
interface shows every setting, marked `[advanced]` or `[expert]`, since it runs as the computer's own user.

## Advanced console

Remote access includes an optional browser console. It is off by default, needs Expert mode to turn on, and needs
xterm, TigerVNC and noVNC. Enabling it gives owner accounts full terminal access as the operating-system user running hamstack (members and admins cannot open it, nor the whole desktop). It starts the TUI; quitting the TUI leaves a shell. Use it only when every owner account is trusted with that access. You can enable or disable it in Remote access or with `hamstack web console on|off`.

Web package operations display a plan, and noninteractive sudo reports when local authorization is needed. The console can handle operations that need an interactive terminal. Restarting the dashboard briefly disconnects browser sessions; disabling it requires local access to enable it again.

See [Network access](network.md) for listener and firewall controls. Tests cover the dashboard's handlers and a simulated browser-page smoke test; these do not establish that every app, compositor, radio or VNC viewer works on every machine.
