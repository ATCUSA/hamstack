# Radios, sites and stations

## Rigs: one or several radios
A **rig** is one radio you own and how it is wired up: its model (profile), the serial port and sound
card it uses, an optional modem, its bands, and its own ports. Several can run at once, for example
an HF rig with Mercury and a VHF/UHF rig.

    hamstack rig add hf   --profile ic7300mk2 --modem mercury --bands hf    # detects its USB devices if plugged in
    hamstack rig add vhf  --profile ftdx10 --bands vhf
    hamstack rigs                          # what you have, and whether each radio is plugged in
    hamstack rig identify vhf              # unplug / replug to find (or re-find) its USB devices
    hamstack rig disable vhf               # keep it in the config but do not run it
    hamstack rig set hf modem none         # also: name, profile, alt, bands, cat, audio
    hamstack pat on|off                    # Winlink client, shared by all rigs (runs once a station is added)

### The Radios page

The dashboard's **Radios** page puts everything about one radio in one place, with a tab per radio:

- **Radio:** its controls: frequency, mode, power, meters, Tune.
- **Modems:** each modem it runs or can switch to. Each has Open web UI or Open screen, Start/Stop/Log, and Use
  instead for one on standby. **Also set up** adds an installed modem to switch to.
- **Sound:** the sound card, shared listening on or off, and **Check receive level**. That records 3 seconds of
  the radio's audio (through the shared card, so the modem keeps running), compares it with about −25 dBFS, and
  says what to change. On the command line: `hamstack audio level RIG`.
- **Pat:** whether Pat's settings match this radio's modems and ports, with Apply.
- **Ports:** who can reach each of its ports.

Seen on a Raspberry Pi with an FT-DX10: the page, and a level check reading −24.2 dBFS while Mercury ran. The
Radio setup section (below) checks the radio's own settings.

### More than one HF modem on a rig

A rig can have ARDOP (ardopcf) and a VARA-style modem (Mercury, Data2G or xara) set up together, but it runs one at a
time. Each modem opens the radio's sound card for itself, and the radio has one transmitter.

    hamstack rig set hf alt ardopcf        # hf keeps its modem and can also switch to ardopcf ("none" clears)
    hamstack rig switch hf ardopcf         # stops the modem it runs (and stops it starting at login), starts ardopcf

The Radio page has a **Switch to …** button for each one. On the Services page, an installed modem that no rig
uses can be added to a rig this way. Switching is refused while the radio is transmitting.

With both kinds on a rig, ardopcf listens on ports of its own in the rig's block (ARQ port + 4 and + 5). That way
`hamstack pat sync` points Pat's ARDOP and VARA connections at both, and either works after a switch. A rig with
ardopcf alone keeps the ports it always had.

Tested in an incus container (Debian, real systemd): adding, switching both ways, Pat's addresses. Switching on a
real radio has not been tried.

### xara: a VARA-compatible modem

[xara](https://github.com/anelson/xara) is an open-source (MIT) modem for Linux that its authors say is compatible
with VARA HF 4.9.0 and VARA FM 4.4.0. Pat drives it through its VARA HF connection, like Mercury and Data2G. Unlike
those two, it can connect to gateways that run VARA, not only to stations running the same modem. Winlink lists
gateways that accept xara under the service code `XARA`.

**Installing it.** xara has no release builds, so `hamstack install xara` builds its latest tagged release from
source (anelson/xara) with your distribution's Rust and cargo, which it installs with the build libraries (ALSA,
PulseAudio). It needs Rust 1.85 or newer: Debian 13, Ubuntu 25.04 and later, Fedora and Arch have it; Ubuntu 24.04
does not. cargo downloads xara's Rust libraries from crates.io, the slow part; the build itself took under a minute
in the test containers. It installs `xara` and `xara-monitor` in `~/.local/bin`. A xara you built yourself and put on
your PATH works too.

    hamstack rig set hf alt xara      # or: hamstack rig set hf modem xara
    hamstack rig switch hf xara
    hamstack pat sync                 # Pat's VARA HF address becomes xara's command port

hamstack runs it with the station's callsign, the rig's sound card (the shared card when shared listening is on),
PTT through the rig's rigctld, the command port in the rig's block (the same one Mercury or Data2G would use, so
Pat's address does not change between them), and 2300 Hz to start. Pat switches between 500 and 2300 Hz itself. The
command and data ports listen on this computer only, and its KISS port is left off. Like the other HF modems it has
the transmit watchdog, and the radio is unkeyed when it stops.

**Its screen.** xara has a web page of its own: waterfall, link state and levels. It is on by default; turn it off
with `hamstack rig set hf xara-gui off` (or back on from the Radios page). hamstack starts it view only: xara's option to key
the radio or change settings from the page (`--ui-control`) is never given, so the page needs no token. It listens on
this computer only (port + 7 in the rig's block), and the dashboard shows it at **Open screen**, behind its login.

**Monitor.** xara can also report the VARA HF links it hears between other stations: who calls whom, and when a
link ends. It is off by default; turn it on under **Heard on the air** on the Radios page, in Settings, or with
`hamstack rig set hf xara-monitor on`. It only listens, while xara goes on being the rig's modem. What it hears shows
on that page; it is xara's own `--monitor` output, read from its log and cleaned before it is shown. Winlink messages
are compressed, so they show as a size, not their text. A busy channel it does not decode (another mode, or a VARA
signal too weak) shows only as BUSY on xara's screen. The `--monitor` option is in the NR5P fork's xara; anelson's,
the one hamstack builds, has a separate listen-only program, `xara-monitor`, instead, which hamstack installs but does
not run yet. With a xara that lacks `--monitor`, hamstack leaves the setting off and says so in the log.

**Faster speeds.** xara can use the speeds of a registered copy of VARA, which its authors say are for someone who
holds a VARA licence. It takes two things, both off by default and both Expert settings: a xara built with the
feature (`hamstack install xara --registered`, the checkbox in the dashboard's install dialog, or "xara: build with
registered speeds" in Settings; updates build the same kind; for a xara already installed, `hamstack reinstall xara
--registered`, or the rebuild the dashboard offers when the setting changes), and the rig's switch, which makes hamstack pass
`--registered`: `hamstack rig set hf xara-registered on` (from the dashboard both need Expert mode and the dashboard password again). A plain build
refuses `--registered` ("not built with registered features").

Tested: the command line, the unit and the screen relay, in unit tests; switching, in incus with a stand-in xara;
`hamstack install xara` (v0.1.3) on Debian 13 (with `--registered`), Fedora and Arch in incus, 2026-12-02: both
programs built and installed, `xara --version` ran. Not run there on a radio or a sound card.
On a Raspberry Pi 5 with a Yaesu FT-DX10, NR5P's xara built in under two minutes, ran on the shared sound card, and
called a VARA gateway on 20 m, keying and unkeying cleanly (the gateway did not answer). No connection yet.

### Radio setup: the radio's own settings

A data mode needs the radio set for it: a data mode, the computer's audio as its source, AGC on, no noise blanker or
DSP in the way. On the Radios page, **Radio setup** checks the radio's settings through rigctld against an openRMS
Rigs profile: a list of settings written for one radio and one way of operating ("FT-DX10 Winlink over VARA HF",
"FT-DX10 FT8/FT4 over USB").

**Which profile.** Each program that uses the radio gets the profile recommended for it, and the check uses the
profile of the program that has the radio now: the rig's modem, or WSJT-X, JS8Call or fldigi while one is open
(hamstack stops the modem for it).

| Program | Recommended profile |
| --- | --- |
| ardopcf | Winlink over ARDOP |
| xara | Winlink over VARA HF |
| Mercury, Data2G | Winlink over VARA HF, labelled as the closest there is |
| WSJT-X | FT8/FT4 over USB |
| JS8Call | FT8/FT4 over USB, labelled as the closest |
| fldigi | PSK31, labelled as the closest (the RTTY one is there too) |

The Radio setup section lists the rig's programs, each with a list of the radio's profiles to pick another from, or
**None** for no check; the recommended one is marked. On the command line, `hamstack rig profiles hf` shows the same,
and `hamstack rig set hf radio-profile fldigi=yaesu-ftdx10/rtty-afsk` picks one (`=default` goes back to the
recommended one, `=none` turns the check off for that program). In the terminal interface it is `p` on the Rigs tab. Where a radio has two profiles for the same thing
(the IC-7300 MK2 has FT8 over USB and over its LAN port), the one for a USB cable is recommended, since that is how
hamstack drives the radio.

**Check against** chooses which profile to check with; each is named with the programs it is recommended for, and the
one in use is marked. **Check the radio's settings** reads each setting and shows it beside the profile's value. A
setting is either as the profile has it, **outside its range** (wrong: AGC off, RPORT GAIN below 30), or **differs
from the suggestion** (within range but not the suggested value: a power level you chose). **Fix** sets one, and reads
it back. Fix is offered only for the profile in use. Checking against another profile (SSB, say) is only a look,
because its settings, such as the microphone as the transmit audio source, would undo what the modem needs.

By itself, hamstack fixes only settings that are **outside their range and receive-side**, such as AGC off, which
clipped the FT-DX10's receive audio. It does this when a program takes the radio (a modem starting, or WSJT-X,
JS8Call or fldigi started from the dashboard or a hamstack menu entry), and again after each band change while the
program runs and the radio is not transmitting, because the FT-DX10 keeps AGC per band (on the test radio it was AUTO on 40 and 20 m and
still OFF on 80 m). The modem's log (or, for a program, its launch log) says what was changed. Across the bundled
profiles, that is AGC off on the FT-DX10 and the USB receive level outside 0.1 to 0.6 on the IC-7300. Transmit-side settings outside their range (RPORT GAIN,
data mod source) wait for **Fix**. An Advanced setting, "fix transmit-side radio settings by itself"
(`hamstack rig set hf radio-auto-tx on`), makes those automatic too. A setting that only differs from the suggestion
is never changed without you, and neither is a check-only one or one made on the radio itself (shown with its menu).
Nothing is set while the radio transmits.

The profiles are openRMS Rigs data (CC-BY-SA-4.0, by openRMS Rigs contributors), bundled in hamstack
(`internal/radiosetup`, see its NOTICE.md). Nothing is fetched while it runs. A profile's raw commands are only its
radio's settings-menu reads and writes (a test checks every one). Only Yaesu-style text CAT is sent; the IC-7300's
binary CI-V steps show as settings to make on the radio.

Tested: unit tests against a simulated FT-DX10 (the check, Fix, the band watch, nothing while transmitting, the
profile per program, WSJT-X's fixes beside it). On the
real FT-DX10, hamlib reads AGC (6 for AUTO), NB, NR, ANF, MN, APF, power and mode; it cannot read COMP (shown as
"can't be read"); a menu read takes about 0.4 s. Bundled profiles: FT-DX10, IC-7300 and IC-7300 MK2.

### Shared sound card (experimental)

A modem opens the radio's sound card for itself. A second program, such as another modem or something listening
to the radio, then gets "Device or resource busy". With shared audio on, hamstack gives the rig's modems a shared
view of the card instead. It is on for rigs added from now on (`hamstack rig set hf shared-audio off` turns it off);
rigs that already existed keep what they had, so a working station's sound does not change under it:

    hamstack rig set hf shared-audio on    # then restart the rig's modem
    hamstack audio test hf                 # records twice at once from the shared card; plays nothing
    hamstack audio device hf               # the device name and the one setting another program needs to use it

This uses ALSA's own sharing, with no sound server and no root:

- **dsnoop** lets several programs read the receive audio;
- **dmix** mixes what they play;
- a **plug** device converts to each program's sample rate.

hamstack writes the configuration per rig into its state folder (`~/.local/state/hamstack/alsa/RIG.conf`). It
gives it only to the programs it starts, through `ALSA_CONFIG_PATH`, so the system's ALSA setup, `~/.asoundrc` and
the desktop's sound are not changed. The card's channel count and sample rate come from
`/proc/asound/CARD/stream0`; a CM108 interface such as the Digirig captures in mono.

Used by: Mercury, ardopcf and Direwolf. Not yet by Data2G, which picks its card from its own device list.

Only listening is shared. A modem transmits on the card itself, not through the mixing layer: ardopcf once hung
there with the radio keyed. Only one program may transmit anyway.

Limits:

- It cannot share a card that a sound server (PipeWire, PulseAudio) has open at the same time. The level check
  (`hamstack audio level RIG`) then records through PipeWire instead, so it reads after PipeWire's input volume.
- Until hamstack arbitrates who may transmit, a rig still runs one modem at a time (`hamstack rig switch`).

Tested on a Raspberry Pi with a Yaesu FT-DX10's built-in USB CODEC (stereo, 48 kHz):

- Mercury ran on the shared device;
- `hamstack audio test` recorded with two more programs at the same time;
- Mercury stayed up.

ardopcf also ran on it, with two more programs recording at the same time. ardopcf is strict about periods: it
wants exactly 10 ms for playback, and about 600 frames for capture, set before the rate. So the shared card runs
capture in 50 ms periods and playback in 10 ms periods; at any sample rate those convert to whole frames.

Not yet tested: a real connection through it, any other interface, and Direwolf on it.

### Transmit watchdog

While a rig's HF modem (ardopcf, Mercury, Data2G) runs, hamstack watches the radio's PTT through rigctld every
second. If the radio stays keyed for more than 30 seconds, hamstack unkeys it and restarts the modem; the modem's
log says why. These modems send bursts of a few seconds and then listen, so a key held that long means the modem
has hung. This happened once on a test station: ardopcf hung with the radio keyed for several minutes, and Pat's
abort could not release it. Programs that key the radio themselves, such as WSJT-X and Fldigi, stop the HF modem
first, so the watchdog never cuts their transmissions.

Tested in an incus container (Debian, real systemd) with hamlib's dummy radio keyed by hand: unkeyed after 30 s,
and the modem was restarted.

### Programs that reach the radio through PipeWire

WSJT-X Improved's Qt 6 build and JS8Call reach the sound card through PipeWire (or PulseAudio), not ALSA. On a
Raspberry Pi 5 with a Yaesu FT-DX10's USB codec, PipeWire was once found offering the card for listening only: its
output was missing until WirePlumber, PipeWire's session manager, was restarted. WSJT-X then had no output. It
quietly fell back to "TCI audio" for both input and output, and heard nothing. Why PipeWire lost the output is not
established. A modem holding the card's output while WirePlumber started was the first guess, but holding it that
way on purpose did not reproduce it.

So when one of these programs starts from hamstack, hamstack first stops the HF modem, then checks with `pw-dump`
what PipeWire offers of each rig's card. If a direction is missing and nothing holds it, hamstack restarts
WirePlumber (a user service) so it sets the card up again, and says so in the program's log
(`hamstack logs vnc@wsjtx`). Programs already recording through PipeWire kept running through a restart.

The program must also not open the card while a modem still has it. PipeWire then fails the program's stream ("Device or
resource busy" in its log) and does not try again, so the program has no sound until it is started again. This
happened on the Pi when WSJT-X was started from its own menu entry while xara ran. Started from the dashboard or from
hamstack's menu entry (`hamstack launch`), hamstack stops the modem and waits until the card is free first. hamstack's
menu entries hide the programs' own ones for that reason (see the README, Desktop launchers).

Tested: restarting WirePlumber by hand gave the output back, and WSJT-X then received. The automatic restart is
covered by unit tests only; it has not yet been seen to run on its own, because the fault has not come back.

### ardopcf's screen

ardopcf has a web page of its own: spectrum, waterfall, constellation, receive levels, busy and PTT indicators,
and a log. It also has a drive-level slider and Two-tone and ID buttons. Those make ardopcf send audio to the
radio, and the radio transmits if it keys on audio (VOX or DATA VOX). The page has no password and listens on
every network interface (checked with ardopcf 1.0.4.1.3 in an incus container). So hamstack:

- turns it **on by itself only where hamstack's firewall helper is installed and has approved the page's port**
  (installing the helper again approves a port added since). Without the helper it stays off, quietly;
- lets you turn it off per rig (`hamstack rig set hf ardop-gui off`), or ask for it explicitly
  (`hamstack rig set hf ardop-gui on`, or **Turn on ARDOP screen** on the Radio page, which asks for the dashboard
  password again and says what is missing when the firewall helper is not there);
- each time ardopcf starts, applies the firewall rule that keeps the port to this computer first. If that fails,
  ardopcf starts without the page and its log says why;
- shows the page only through the dashboard (**Open ARDOP screen** on the Radio page, `/ardop/RIG/`), behind its
  login, refusing other sites. The connection closes when the login ends.

Its port is the one after ardopcf's data port (ARQ port + 2, or + 6 on a rig that also has a VARA-style modem).

### Demo mode: a simulated radio

To try modems without a radio, demo mode adds two rigs on hamlib's dummy radio (it answers frequency, mode and PTT,
and transmits nothing), wired to each other through the kernel's ALSA loopback sound card: what one plays, the other
hears. They are two stations on one simulated band.

```sh
hamstack demo on --modem xara      # or ardopcf, data2g, direwolf, mercury: one must be chosen
hamstack demo                      # is it on, and with which modem
hamstack demo off                  # the rigs removed, and what demo mode did to the system undone
```

In the dashboard it is in Settings, Expert (Expert mode on): choose the modem and **Turn on**. It needs a station
(the modems identify with its callsign). It shows its plan and asks first, because it loads a kernel module
(`snd-aloop`, with one substream per end so each end has exactly one partner) and writes
`/etc/modules-load.d/hamstack-demo.conf` and `/etc/modprobe.d/hamstack-demo.conf` so the card is there after a
reboot. Turning it off removes those, and unloads the module only if demo mode loaded it. A container cannot load
kernel modules, and a system install's service account may not: demo mode says so and changes nothing. The "No
radio" profile has no sound card at all, so the sound-card modems stop at once on it and point here.

The rigs are `sim-a` (the loopback card's first end) and `sim-b` (the other); switch their modem like any rig's. On
the loopback card hamstack gives xara a 200 ms TX queue instead of its 40 ms default, which ran dry about ten times a
second in a VM. Tested in the Pop!_OS VM (scenario `hfpair`): demo mode on and off, and xara to xara, Mercury to
Mercury and ardopcf to ardopcf, one rig connecting and sending a line and the other receiving it; Direwolf to Direwolf
(scenario `simradio`). Only on the Pop!_OS VM's kernel so far; Pat through such a link is not tested yet.

### Mercury's screen: Mercury UI

Mercury's UI port is a WebSocket for its own desktop program, not a web page. hamstack builds that program
(`hamstack install mercury-ui`, or Updates, Programs; it needs Mercury and adds it) without the modem inside, and
runs it in the browser like the other desktop programs: **Open Mercury UI** on the Radios page, or Apps. In it,
Remote is preselected at 127.0.0.1 port 10000: press **Connect**. A second Mercury rig uses its own UI port
(10000 plus the rig's number; the Services list says which).

Mercury's UI port has no password, can make Mercury transmit, and listens on every interface. So, with Mercury UI
installed, Mercury opens it only where hamstack's firewall helper is installed and has approved the port, applying
the rule that keeps it to this computer each time Mercury starts; otherwise Mercury starts without it and its log
says why. The exception is the Expert setting "Mercury's UI port on the network" (`hamstack config set ui on`): it
opens the port to the whole network, with no firewall check, for mercury-qt on another computer. The rule stays in
place while the helper has approved the port, even after Mercury UI is removed. Tested in incus containers; not yet with a radio.
The proxy is tested against a stand-in for ardopcf's page. The real page has been seen to start and serve its
script; it has not been watched on a real radio.

`setup` creates the first rig for you. Systemd units are templates (`hamstack-rigctld@hf`,
`hamstack-mercury@hf`) so adding a rig never needs new unit files, and they hold no device paths: each
runs `hamstack run`, which finds the radio's serial port and sound card when the service starts, using the
USB identity (vendor, product, serial number) saved with the rig. A radio on another USB port, or moved to
another site, keeps working.

Service names are `rigctld@hf`, `mercury@hf` and `pat`. Commands take a service (`mercury@hf`), a kind
(`mercury`: every one), a rig (`hf`: everything of that rig) or `all`.

Each rig gets its own ports: rig control counts up from 4532, and a rig's Mercury uses a block of ten from
8300 (its web UI, broadcast and message history are separate too). Ports are kept when a rig is removed so
the others never move under Pat's config. Pat has one HF modem setting, so with several Mercury rigs Pat's
is wired to the first; `doctor` checks that it points at a Mercury that exists. Configs from before rigs
existed are migrated automatically.

## Choosing a radio
The guided setup (and the Rigs tab) shows a short list first: the dummy radio (testing without hardware), a Digirig, eight common rigs (IC-7300,
IC-7300 MK2, IC-705, IC-7610, FT-991A, FT-710, FT-DX10) and FLRig (control through flrig). Anything else is one search away: `s`, then type part of
a name (`kx3`, `ic 7100`, `yaesu`). The list is every radio the *installed* hamlib supports (it offers to install hamlib first), matched
loosely (spaces and dashes ignored, letters in order), paged. A radio without a profile gets one made and saved on the spot, asking the serial speed
(it shows the range hamlib says the model supports). Profiles other than the dummy, Digirig, IC-7300 MK2 and FT-DX10 were written from hamlib's list and
typical settings, not tested with the radio: check the CAT rate on the radio matches.

With a radio that is not plugged in, setup finishes and says which services will wait; they show **no radio** (not a failure) and start as soon as it is
plugged in and you run `hamstack start`. A Digirig with Mercury switches that rig to Direwolf (it has no CAT control to key Mercury with) and says so.

## Sites: home, the EOC, the club
A site is a place you operate from. It records which of your rigs are there, which station (callsign) is
active, and the grid square, so moving between places is one command instead of a dozen.

    hamstack site add home                  # save what is set up now (rigs, station, grid) as "home"
    hamstack site add eoc --rigs vhf,dig --station eoc --grid FN31pr
    hamstack site use eoc                   # its rigs on, the others off, its station and grid; services restarted
    hamstack sites                          # your places, and how many of each one's radios are plugged in now
    hamstack site here                      # which site do the plugged-in radios match?  (--switch to go there)
    hamstack pat sync                       # wire Pat's config to the rigs and grid you are at now

The current site is a live view: enabling or adding a rig, or switching station, is recorded in it, and
`config set grid` changes the current site's grid (or the default when you have no sites). `site use`
restarts things only if the stack was running, and stops the rigs that are not part of the new site.

hamstack suggests a site but never switches by itself: `doctor` and `sites` say when the radios plugged in
belong to a different site. Radios are recognised by the USB identity saved with each rig, so a rig with no
saved device (the dummy radio) takes no part in the matching.

Moving to a new site changes the grid and the radios, but Pat's own config is never rewritten behind your
back. `doctor` warns when Pat's locator, HF modem or packet TNC no longer match, and `hamstack pat sync`
fixes exactly those settings (the locator, the rig connections, the VARA HF address, the AGWPE address),
keeping everything else, passwords included, and leaving a `.hamstack-bak` copy.

## Stations (several callsigns)
A *station* is an operating identity: a callsign with its own Pat config, mailbox and
web UI port, for example a personal call, a club call and an emergency-communications call.
Stations are yours to define; none are built in, and they are kept in `~/.config/hamstack/`.

    hamstack station add club --callsign K0CLUB --name "Club"   # starter Pat config created if missing
    hamstack station import-pat                                 # adopt existing ~/.config/pat/*.json as stations
    hamstack stations                                           # list
    hamstack use club                                           # switch: regenerates config, restarts mercury + pat

Radios (profiles) and stations are independent: any station works with any radio.
hamstack never stores your Winlink password; it lives in the station's Pat config.
Only one station is active (and can use the radio) at a time. Pat logs go to
`~/.local/state/hamstack/`.
