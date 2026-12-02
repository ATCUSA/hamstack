# Shared stations: system install, accounts and radio locks (design, not built)

**Status:** design, agreed in outline by the owner on 2026-12-01; nothing here is built. The open questions at the end
need answers before the matching phase starts.

## The problem

Today hamstack is a **user install**: one Linux account installs the programs under `~/.local`, keeps its config in
`~/.config/hamstack`, runs everything as systemd user units, and the dashboard has a single password. That fits one
operator on one computer.

It does not fit a shared station: one computer (an EOC, a club shack, a served agency's go-kit) used by several people.
Some log in to the computer itself, some reach it over the network, and some log in to a shared account that several
people use. Installing hamstack once per Linux account duplicates every program. It also starts a second set of
services that fight the first over the same ports, serial ports and sound cards. A radio can only be held by one
program, and only one person can transmit at a time.

## Decisions (owner, 2026-12-01)

1. **Two install modes.** A *user install* keeps today's layout: programs, config and systemd user units in that
   Linux user's home, with no service account. Its single dashboard password becomes the first owner account when
   accounts arrive (phase 2), and more accounts can be added there too. A *system install* installs once for the
   whole computer, and every person reaches it through hamstack accounts.
2. **The system install is run by one service account.** A `hamstack` system user owns the radios, ports and programs,
   so there is one owner of each resource and nothing to conflict.
3. **hamstack accounts are not Linux accounts.** A person can have a hamstack account without any login on the
   computer (someone using the station over the network). A Linux user that one person uses can be linked to that
   person's hamstack account so the CLI and TUI work without typing a password. A Linux account that several people
   share is never linked: everyone on it signs in with their own hamstack account, so the audit log says who did what.
4. **Access is role-based, per profile.** A person can have access to several profiles, and a profile can be shared by
   several people.
5. **Admin levels.** Some accounts administer the station; others only use what they are given.
6. **One operator per radio at a time,** with read-only or limited access for others, a forced unlock for admins, and an
   access request that hands the radio over after a settable time (default 5 minutes) when the holder does not answer.

## Terms

- **Profile:** what a person is allowed to use. It is a station (a callsign with its Pat mailbox and settings), a rig
  (the radio, its rig control, modems and sound card), or both. The existing `stations` and `rigs` in the config are the
  profiles. No new kind of object is needed.
- **Account:** a hamstack login (name, password hash, optional linked Linux user, admin level).
- **Group:** a named set of accounts ("club operators", "agency team"). Access is granted to groups or to single
  accounts, and an account can be in several groups. This covers a shared Linux account used by several people.
  Better still, each person gets their own hamstack account in the shared group, so the audit log says who did what.

## Install modes

| | User install (today) | System install |
|---|---|---|
| Programs | `~/.local/share/hamstack/apps/<app>` (see [app-folders.md](app-folders.md)) | `/opt/hamstack/apps/<app>`, or distribution packages |
| hamstack's config | `~/.config/hamstack/config.json` | `/etc/hamstack/config.json` (owned by `hamstack`, mode 0640) |
| State (logins, ledger, Pat mail) | `~/.local/share/hamstack` | `/var/lib/hamstack` |
| Services | systemd user units of that user | system units with `User=hamstack` (groups for serial and audio) |
| Who can use it | that user, plus anyone with the dashboard password | hamstack accounts, by role and profile |

- `hamstack setup --system` creates the `hamstack` user, the folders and the units, after showing every command
  (hard rule 5).
- An existing user install can be **moved** into a system install: config, rigs, stations and Pat settings are copied,
  the user units are turned off, and the user install's programs are offered for removal. Nothing is deleted without
  asking.
- The CLI is the same program in both modes. With a system install present, `hamstack` run by a linked Linux user talks
  to the station's service over a local socket, and the service checks who is asking from the socket (`SO_PEERCRED`).
  It never reads another user's files and never needs `sudo` for day-to-day use.

## Accounts, roles and access

Admin levels (per account):

- **Owner:** everything, including accounts, the system install itself, Expert settings and changes that can expose
  the station. At least one owner must always exist.
- **Admin:** accounts below owner, profiles, settings (not Expert), and a forced unlock of any radio.
- **Member:** only what their grants allow.

Grants (per profile, to a group or an account), from least to most:

| Grant | Can |
|---|---|
| **view** | see the profile's status, the radio's frequency and mode, logs; no changes |
| **compose** | everything in view, plus Pat: read mail and write messages to the outbox; cannot connect (connecting transmits) |
| **operate** | take the radio's lock: connect, transmit, tune, change frequency, start and stop modems and apps |
| **manage** | change the profile's settings (rig, modem, sound card, Pat settings) |

The "owner-only" changes that already ask for the dashboard password again (everything that can transmit or expose the
station) become "your own password again, and a grant that allows it".

## The radio lock

A rig has at most one **holder**: the account that took the lock to operate it. Everyone else with access gets their
grant level capped at **compose** for that rig while it is held: they can watch and write mail, not transmit.

- **Taking it:** the first action that needs *operate* (connect, transmit, start a radio program, tune) takes the
  lock if it is free, and the page shows "You are operating FTDX10".
- **Releasing it:** logging out, a Release button, or the holder's session ending (idle timeout, setting) releases it.
- **Requesting it:** someone with *operate* presses Request. The holder sees a notice with Accept / Decline (with a
  message). Accept hands the lock over. Decline sends the message back. **No answer within the request time (setting,
  default 5 minutes)** hands the lock over, and the old holder's session is logged out, as the owner asked. An Advanced
  setting can instead drop them to compose so their open mail is not lost.
- **Forced unlock:** an admin or owner can release any lock at once (for someone who walked away logged in). It asks
  for their password again and is written to the audit log.
- **Safety, always:** a handover never happens mid-transmission. hamstack waits for PTT to drop and for a Pat
  connection to finish, up to a limit, and then ends it cleanly. It unkeys only if hamstack keyed (the transmit rule in
  `docs/tasks.md`, "What every agent must know", item 6: rigctld is shared, and a blind unkey cuts another program's
  over). Locks are kept in the service's memory and in
  `/var/lib/hamstack`, so a restart does not leave a radio claimed by nobody or by two people.

## Audit log

Every login, lock taken, released, requested, handed over or forced, every transmit-capable action and every settings
change is appended to `/var/lib/hamstack/audit.log` with the account, time and source address. Admins and owners can
read it in the dashboard. Station logs for served agencies often need exactly this.

## Spike: the user install under a service account (2026-12-01)

In a throwaway Debian container, a `hamstack` system user (no login shell, home `/var/lib/hamstack`, in the serial
and audio groups, lingering on) ran the existing user install with no code changes. The `setup` (20/20) and `relay`
(29/29, accounts, grants and radio locks) scenarios passed, and after a reboot the station came back with nobody
logged in (`reboot-check` 5/5). Everything hamstack keeps per user (`~/.config/hamstack`, `~/.local`, the user
units) simply belongs to that account.

What it shows, seam by seam:

- **Works as is:** config, state, programs and app folders, the user units with lingering, the dashboard with its
  accounts, grants, locks and audit log.
- **Needs a decision:** root actions from the dashboard (installs, system updates, reboot) ask for the Linux user's
  sudo password, and a service account has none; and the local command line, which other Linux users would reach
  with `sudo -u hamstack hamstack ...` unless a socket is built.
- **Needs someone's graphical session, so not for a service account:** whole-desktop sharing and the desktop menu
  launchers. Programs in the browser (their own virtual displays) work.
- **Not testable in a container:** the sound card. On the EOC computer a person logged in at the desktop may have
  PipeWire holding the radio's card, which a service account cannot take.
- **To guard:** a system install must refuse while another account's hamstack units run (in the spike they held the
  binary and the radios).

## Phases

1. **App folders** for user installs ([app-folders.md](app-folders.md)): the same layout the system install uses
   under `/opt`, and the clean uninstall with a backup.
2. **Accounts in the dashboard** (user install first): several named accounts instead of one password, with the
   three admin levels. The single password becomes the first owner account. Built 2026-12-01 (2a): accounts and
   levels, logins that end per account, two-factor sign-in and its "required" setting, managed from the CLI
   (`hamstack dashboard user`; see [remote-access.md](remote-access.md)). Built too (2b, first part): the Accounts tab
   in Settings for managing accounts and setting up two-factor from the dashboard (a QR code, the key and an
   `otpauth://` link). Groups and per-profile grants built too ("view" and "operate"; `hamstack dashboard
   access`), enforced from one table of every dashboard route, where a route without a rule is refused. "Compose"
   (Pat's mail without connecting) and "manage" wait until something can enforce them.
3. **Radio lock and access requests,** including the forced unlock and the audit log. Built 2026-12-01: locks per
   rig taken by the first operating action, requests with accept/decline and a settable time-out that hands over
   and logs the holder out, handover held while transmitting, admin release, locks kept across restarts, open
   screens closing on handover, the locks bar on every page, and the audit log; grants, groups and the audit log
   are managed and read in Settings, Accounts. Locks apply to rigs; Pat's connect, disconnect and QSY requests take the locks of the rigs it
   can connect through, and reading or writing mail takes none.
4. **System install** (slice 1 built 2026-12-01, owner's choices: a service account, narrow sudo rules, and
   `sudo -u hamstack` for the local command line; `hamstack setup --system winlink ...` and
   `hamstack uninstall --system`; container scenario `system` passes on Debian and Fedora; Arch blocked that day by a
   package mirror. Slice 2 built the same day: package installs (setup's and the dashboard's) and the dashboard's low port go
   through a root-owned helper that checks package names, since a sudo rule allowing the package manager with any
   arguments would allow anything; the account never has general sudo, not even during setup. Moving an existing
   user install into a system install built too (`setup --system --move`). Still to do: the local socket): `setup --system`, system units under the `hamstack` user, `/etc` and `/var/lib` paths, the local
   socket for linked Linux users, and moving a user install into it.
5. **Pat compose-only** (built 2026-12-01: the `compose` grant on a station; Pat's requests told apart by path, with
   `/api/connect` and `/api/qsy` needing operate and taking the rigs' locks, and Pat's settings, which hold the
   Winlink password, admin-only): Pat's own web page has no accounts. The dashboard already relays it, so the relay would allow
   reading and composing and refuse the calls that connect. Which calls those are has to be checked against Pat's API.

## Answered (owner, 2026-12-01)

1. **No sign-in with the computer's passwords (PAM).** Accounts are hamstack's own and are not tied to Linux accounts.
   They are stored with the dashboard's existing PBKDF2-SHA256 hashing (Go standard library; no auth framework or new
   dependency). A Linux user can still be linked to an account so the local CLI needs no password.
2. **A request that times out logs the holder out,** and the lock passes to the requester.
3. **View access needs no login** (built 2026-12-01, `/status`, off by default with a Settings switch; it shows whether a radio is in use, not by
   whom): a read-only status screen (frequencies, modes, whether a radio is in use, service state) is
   open to anyone who can reach the dashboard. Its reach is still set on the Network tab like every other port. It
   shows no mail, settings or logs.
4. **Two-factor sign-in (TOTP, any authenticator app)** is a setting, off by default. Settings shows it as
   recommended, more so when the dashboard is reachable beyond this computer. TOTP is RFC 6238 (HMAC-SHA1, 30 s
   steps) on the standard library. Each account enrolls with a QR code in the dashboard, or its key or
   `otpauth://` address and gets single-use recovery codes, and an
   owner can reset another account's second factor.
5. **A radio program counts as using every rig it affects** (2026-12-01): opening WSJT-X, JS8Call or fldigi stops
   the HF modem of every active rig, so operating one needs a grant on each of those rigs. The other programs
   (FLRig, Xastir, the fl suite) count as every active rig, since they can key a radio too.
6. **The QR code for two-factor setup uses `rsc.io/qr`** (2026-12-01), drawn on the server, so the page loads no
   outside code.
