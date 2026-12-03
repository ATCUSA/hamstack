#!/usr/bin/env bash
# Runs inside a test instance, as the unprivileged user "tester", and checks that hamstack really works on
# this distribution under real systemd. Started by scripts/incus-test.sh; usable by hand too:
#   bash incus-scenarios.sh [scenario ...]        (no arguments: every scenario)
# Each assertion prints PASS: or FAIL:, and each scenario ends with a SCENARIO summary line.

export XDG_RUNTIME_DIR="/run/user/$(id -u)"
export DBUS_SESSION_BUS_ADDRESS="unix:path=$XDG_RUNTIME_DIR/bus"
export PATH="$HOME/.local/bin:/usr/local/bin:$PATH"
export TERM="${TERM:-xterm-256color}"

PASS=0; FAILS=0
ok()   { echo "PASS: $*"; PASS=$((PASS + 1)); }
bad()  { echo "FAIL: $*"; FAILS=$((FAILS + 1)); }

# check DESCRIPTION COMMAND...: passes when the command succeeds.
check() { local d="$1"; shift; if "$@" >/dev/null 2>&1; then ok "$d"; else bad "$d"; fi; }
# fails DESCRIPTION COMMAND...: passes when the command fails.
fails() { local d="$1"; shift; if "$@" >/dev/null 2>&1; then bad "$d (it succeeded)"; else ok "$d"; fi; }
# expect_out DESCRIPTION REGEX COMMAND...: passes when the output matches the regex.
expect_out() {
  local d="$1" re="$2"; shift 2
  local out; out=$("$@" 2>&1)
  if grep -Eq -- "$re" <<<"$out"; then ok "$d"; else bad "$d (wanted /$re/, got: $(head -c 300 <<<"$out" | tr '\n' '|'))"; fi
}
# expect_no DESCRIPTION REGEX COMMAND...: passes when the output does NOT match the regex.
expect_no() {
  local d="$1" re="$2"; shift 2
  local out; out=$("$@" 2>&1)
  if grep -Eq -- "$re" <<<"$out"; then bad "$d (found /$re/: $(grep -E -- "$re" <<<"$out" | head -2 | tr '\n' '|'))"; else ok "$d"; fi
}
eq() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1 (got '$2', wanted '$3')"; fi; }

port_open()   { hamstack wait-port "$1" "${2:-6}" >/dev/null 2>&1; }
port_closed() { ! hamstack wait-port "$1" 1 >/dev/null 2>&1; }
unit_of()     { case "$1" in *@*) echo "hamstack-${1%@*}@${1#*@}.service" ;; *) echo "hamstack-$1.service" ;; esac; }
active()      { [ "$(systemctl --user is-active "$(unit_of "$1")" 2>/dev/null)" = active ]; }
wait_active() { local i; for i in $(seq 1 "${2:-20}"); do active "$1" && return 0; sleep 1; done; return 1; }
hamlib_minor() { rigctld --version 2>/dev/null | sed -n 's/.*Hamlib \([0-9]*\.[0-9]*\).*/\1/p' | head -1; }

# reset puts hamstack back to nothing: no units, no config, no state.
reset() {
  hamstack units remove >/dev/null 2>&1
  local tok; tok=$(mktemp)
  [ -s "$HOME/.config/hamstack/github-token" ] && cp -p "$HOME/.config/hamstack/github-token" "$tok"
  rm -rf "$HOME/.config/hamstack" "$HOME/.local/state/hamstack"
  if [ -s "$tok" ]; then mkdir -p "$HOME/.config/hamstack" && install -m 0600 "$tok" "$HOME/.config/hamstack/github-token"; fi # kept: GitHub's limit
  rm -f "$tok"
  rm -f "$HOME/.config/systemd/user/hamstack-"*.service
  systemctl --user daemon-reload 2>/dev/null
  systemctl --user reset-failed 2>/dev/null
  return 0
}

# need_programs makes sure the three programs are installed (the install scenario does it properly).
need_programs() {
  if command -v rigctld >/dev/null && command -v pat >/dev/null && command -v mercury >/dev/null; then return 0; fi
  hamstack install hamlib pat mercury --yes >/tmp/hamstack-install.log 2>&1
}

# ---------------------------------------------------------------------------------------------------------

sc_install() {
  hamstack install hamlib pat mercury --yes >/tmp/hamstack-install.log 2>&1
  eq "install exits 0" "$?" 0
  check "rigctld is on PATH" command -v rigctld
  check "pat is on PATH" command -v pat
  check "mercury is on PATH" command -v mercury
  expect_out "a second install has nothing to do" "Nothing to install" hamstack install hamlib pat mercury --yes
  expect_no "versions reads every program's version" "version unknown" hamstack versions --offline
  expect_out "versions shows pat" "^pat +[0-9]" hamstack versions --offline
  # What hamstack downloads lives in its own app folder, linked onto PATH (docs/app-folders.md).
  hamstack install pat --force --yes >/tmp/hamstack-install-pat.log 2>&1
  eq "pat reinstalls" "$?" 0
  expect_out "pat is linked from its app folder" "share/hamstack/apps/pat/bin/pat" readlink -f "$(command -v pat)"
  expect_out "versions still reads pat" "^pat +[0-9]" hamstack versions --offline
}

sc_setup() {
  need_programs; reset
  hamstack setup --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-setup.log 2>&1
  eq "guided setup exits 0" "$?" 0
  for s in rigctld@dummy mercury@dummy pat; do wait_active "$s" || true; check "$s is running" active "$s"; done
  for p in 4532 8300 8080; do check "port $p is open" port_open "$p"; done
  expect_out "the station was created" "k0test" hamstack stations
  hamstack doctor >/tmp/hamstack-doctor.log 2>&1
  eq "doctor finds no failure on a fresh setup" "$?" 0
  expect_out "setup wired Pat to the rigs by itself" "already matches" hamstack pat sync
  # Menu entries: only on a computer with a desktop installed (a session file), and a removal sticks. Entries left by an
  # earlier run are cleared first: setup keeps existing ones up to date even without a desktop.
  hamstack launcher remove >/dev/null 2>&1; hamstack config set launchers on >/dev/null 2>&1
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-setup1.log 2>&1
  eq "setup runs again with the same callsign" "$?" 0
  expect_no "no desktop here: setup wrote no menu entries" "hamstack-.*desktop$" bash -c "ls ~/.local/share/applications 2>/dev/null"
  sudo mkdir -p /usr/share/xsessions && echo "[Desktop Entry]" | sudo tee /usr/share/xsessions/hamstack-test.desktop >/dev/null
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-setup2.log 2>&1
  expect_out "with a desktop, setup writes the menu entries" "hamstack-tui.desktop" ls ~/.local/share/applications
  expect_out "and says how to turn them off" "turn off: hamstack launcher remove" cat /tmp/hamstack-setup2.log
  hamstack launcher remove >/dev/null 2>&1
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/dev/null 2>&1
  expect_no "removed menu entries are not put back by the next setup" "hamstack-.*desktop$" bash -c "ls ~/.local/share/applications 2>/dev/null"
  sudo rm -f /usr/share/xsessions/hamstack-test.desktop
  # Settings that differ from their defaults are listed, one goes back, and the full reset puts the rest back.
  hamstack config set ui on >/dev/null 2>&1
  expect_out "a changed setting is listed with the way back" "hamstack config default ui" hamstack config changed
  expect_out "one setting goes back to its default" "back to its default \(off\)" hamstack config default ui
  hamstack config set ui on >/dev/null 2>&1; hamstack network access mercury@dummy/8300 all >/dev/null 2>&1
  expect_out "the full reset lists what it changes and keeps a copy" "config.json.before-reset-" hamstack config reset --yes
  expect_out "after it, every setting is at its default" "Every setting is at its default" hamstack config changed
  check "and the services still run" active rigctld@dummy  # By activity: the radio, then what to do; Winlink's modem is named, none is assumed.
  reset
  expect_out "Winlink with a radio needs a modem choice" "choose how it reaches Winlink" hamstack setup --radio dummy --activities winlink --callsign K0TEST --yes --skip-groups --skip-install
  hamstack setup --radio dummy --activities ft8,winlink --winlink-modem ardopcf --callsign K0TEST --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-acts.log 2>&1
  eq "setup by activity exits 0" "$?" 0
  expect_out "the radio gets the chosen modem" "dummy .*ardopcf" hamstack rigs
  expect_out "and Pat runs" "^pat +active" hamstack status
  reset
  hamstack setup --no-radio --activities winlink --callsign K0TEST --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-acts2.log 2>&1
  eq "no radio: Winlink over the internet" "$?" 0
  expect_out "no rig is set up" "No rigs|no rigs" hamstack rigs
}

sc_multirig() {
  need_programs; reset
  hamstack rig add hf --profile dummy --modem mercury --bands hf >/dev/null 2>&1
  hamstack rig add vhf --profile dummy --modem mercury --bands vhf >/dev/null 2>&1
  hamstack station add me --callsign K0TEST >/dev/null 2>&1
  hamstack units install >/dev/null 2>&1
  hamstack start >/dev/null 2>&1; sleep 4
  for s in rigctld@hf mercury@hf rigctld@vhf mercury@vhf pat; do check "$s is running" active "$s"; done
  for p in 4532 4533 8300 8310; do check "port $p is open" port_open "$p"; done
  eq "each rig's Mercury has its own ports" "$(grep -h '^arq_tcp_base_port' ~/.config/hamstack/rigs/*/mercury.ini | sort | tr '\n' ' ')" "arq_tcp_base_port = 8300 arq_tcp_base_port = 8310 "
  eq "and its own message history" "$(grep -h '^path' ~/.config/hamstack/rigs/*/mercury.ini | sort -u | wc -l)" 2
  hamstack stop vhf >/dev/null 2>&1; sleep 1
  check "stopping one rig leaves the other running" active mercury@hf
  fails "the stopped rig's services are down" active mercury@vhf
  hamstack rig disable vhf >/dev/null 2>&1
  eq "a disabled rig has no unit instances left running" "$(systemctl --user list-units 'hamstack-*@vhf.service' --no-legend | wc -l)" 0
  hamstack rig enable vhf >/dev/null 2>&1; hamstack start >/dev/null 2>&1; sleep 3
  check "an enabled rig starts again" active mercury@vhf
  hamstack rig set hf modem none >/dev/null 2>&1; sleep 1
  fails "removing a rig's modem stops it" active mercury@hf
  check "the other rig's modem is untouched" active mercury@vhf
  hamstack rig remove vhf >/dev/null 2>&1
  expect_no "removing the last Mercury rig removes its template" "mercury@" bash -c "ls ~/.config/systemd/user | grep hamstack"
  check "rig control for the remaining rig still runs" active rigctld@hf
}

sc_sites() {
  need_programs; reset
  hamstack config set grid EM10dg >/dev/null 2>&1
  hamstack rig add hf --profile dummy --modem mercury >/dev/null 2>&1
  hamstack rig add eoc --profile dummy --modem mercury >/dev/null 2>&1
  hamstack station add me --callsign K0HOM >/dev/null 2>&1
  hamstack station add eoc --callsign K0EOC --addr localhost:8081 >/dev/null 2>&1
  hamstack site add home --rigs hf --station me --grid EM10dg >/dev/null 2>&1
  hamstack site add eoc --rigs eoc --station eoc --grid FN31pr >/dev/null 2>&1
  hamstack site use home >/dev/null 2>&1
  hamstack units install >/dev/null 2>&1; hamstack start >/dev/null 2>&1; sleep 4
  check "at home: the home rig runs" active mercury@hf
  fails "at home: the EOC rig is off" active mercury@eoc
  hamstack site use eoc >/dev/null 2>&1; sleep 4
  fails "at the EOC: the home rig has stopped" active mercury@hf
  check "at the EOC: the EOC rig runs" active mercury@eoc
  check "at the EOC: Pat runs with the EOC station" port_open 8081
  expect_out "at the EOC: Mercury has the EOC callsign" "callsign = K0EOC" cat ~/.config/hamstack/rigs/eoc/mercury.ini
  expect_out "the header reports the site" "site: +eoc" hamstack config
  hamstack site use home >/dev/null 2>&1; sleep 4
  check "back home: the home rig runs again" active mercury@hf
  expect_out "back home: Mercury has the home callsign" "callsign = K0HOM" cat ~/.config/hamstack/rigs/hf/mercury.ini
  hamstack site use eoc >/dev/null 2>&1; hamstack stop >/dev/null 2>&1; hamstack site use home >/dev/null 2>&1; sleep 1
  eq "switching with nothing running starts nothing" "$(systemctl --user list-units 'hamstack-*' --state=active --no-legend | wc -l)" 0
}

sc_migrate() {
  need_programs; reset
  mkdir -p ~/.config/hamstack/pat ~/.config/systemd/user
  echo '{"mycall":"K0TEST","http_addr":"localhost:8080"}' > ~/.config/hamstack/pat/me.json
  # a config and units exactly as the single-radio versions of hamstack wrote them
  cat > ~/.config/hamstack/config.json <<EOF
{"profile":"dummy","ui":false,"active":"me","grid":"EM10dg","stations":[{"id":"me","callsign":"K0TEST","pat_config":"$HOME/.config/hamstack/pat/me.json","http_addr":"localhost:8080"}]}
EOF
  for u in rigctld mercury pat; do printf '[Unit]\nDescription=old single-radio unit\n[Service]\nExecStart=/bin/sleep 3600\n' > ~/.config/systemd/user/hamstack-$u.service; done
  systemctl --user daemon-reload; systemctl --user start hamstack-rigctld.service hamstack-mercury.service
  expect_out "the old config is read as one rig with Mercury" "dummy: dummy, modem mercury" hamstack config
  expect_out "and Pat stays on" "pat: +on" hamstack config
  expect_out "and the grid is kept" "grid: +EM10dg" hamstack config
  hamstack units install >/dev/null 2>&1
  fails "the old fixed rigctld unit is gone" test -e ~/.config/systemd/user/hamstack-rigctld.service
  fails "the old fixed mercury unit is gone" test -e ~/.config/systemd/user/hamstack-mercury.service
  check "the rigctld template is installed" test -e ~/.config/systemd/user/hamstack-rigctld@.service
  check "the mercury template is installed" test -e ~/.config/systemd/user/hamstack-mercury@.service
  eq "the old services were stopped" "$(pgrep -fc 'sleep 3600')" 0
  hamstack start >/dev/null 2>&1; sleep 4
  for s in rigctld@dummy mercury@dummy pat; do check "$s runs after migration" active "$s"; done
  hamstack config set grid EM10dg >/dev/null 2>&1     # any change saves the config, which rewrites it in the new form
  expect_out "once saved, the config is in the new form" '"rigs"' cat ~/.config/hamstack/config.json
  # a rig has its own "profile" (indented), so look only at the top level for the old settings
  expect_no "and no longer holds the old top-level settings" '^  "(components|profile)"' cat ~/.config/hamstack/config.json
}

sc_direwolf() {
  need_programs
  hamstack install direwolf --yes >/tmp/hamstack-direwolf.log 2>&1
  eq "direwolf installs" "$?" 0
  check "direwolf runs" bash -c 'direwolf -h 2>&1 | grep -q "Dire Wolf"'
  expect_out "its version is read" "^direwolf +[0-9]" hamstack versions --offline
  reset
  hamstack rig add pkt --profile dummy --modem direwolf >/dev/null 2>&1
  hamstack rig add pkt2 --profile dummy --modem direwolf >/dev/null 2>&1
  hamstack rig add dig --profile digirig --modem direwolf >/dev/null 2>&1
  hamstack station add me --callsign K0PKT >/dev/null 2>&1
  hamstack units install >/dev/null 2>&1
  hamstack start >/dev/null 2>&1; sleep 5
  check "direwolf runs for a rig keyed through rigctld" active direwolf@pkt
  check "and for a second one" active direwolf@pkt2
  for p in 8000 8001 8002 8003; do check "direwolf port $p is open" port_open "$p"; done
  if command -v ss >/dev/null; then
    eq "the two direwolf processes listen on exactly their own four ports" "$(ss -ltnp 2>/dev/null | grep direwolf | awk '{print $4}' | sed 's/.*://' | sort -n | tr '\n' ' ')" "8000 8001 8002 8003 "
  fi
  expect_out "the generated config keys the radio through rigctld" "PTT RIG 2 localhost:4532" cat ~/.config/hamstack/rigs/pkt/direwolf.conf
  expect_out "and removes the default KISS port" "KISSPORT 0" cat ~/.config/hamstack/rigs/pkt/direwolf.conf
  sleep 2
  eq "a Digirig rig with nothing plugged in fails once" "$(systemctl --user show hamstack-direwolf@dig.service -p ExecMainStatus --value)" 3
  eq "and does not restart in a loop" "$(systemctl --user show hamstack-direwolf@dig.service -p NRestarts --value)" 0
  hamstack station add pktstn --callsign K0PKS --addr localhost:8099 >/dev/null 2>&1
  expect_out "a new station's Pat config uses the first direwolf's AGWPE port" '"addr": "localhost:8000"' cat ~/.config/hamstack/pat/pktstn.json
  expect_out "doctor sees the packet TNC" "pkt: packet TNC port +port 8000 is in use by the hamstack direwolf@pkt" hamstack doctor
  # rigctld does not exit promptly while a client (Direwolf, Mercury) is attached, so stopping things in the
  # wrong order costs systemd's 90 second timeout. Removing everything must take seconds.
  local t0=$SECONDS; hamstack units remove >/dev/null 2>&1; local took=$((SECONDS - t0))
  if [ "$took" -lt 25 ]; then ok "removing the services is quick (${took}s)"; else bad "removing the services took ${took}s: something was stopped in the wrong order"; fi
}

sc_doctor() {
  need_programs; reset
  hamstack rig add main --profile dummy --modem mercury >/dev/null 2>&1
  hamstack station add me --callsign K0TEST >/dev/null 2>&1
  hamstack units install >/dev/null 2>&1; hamstack start >/dev/null 2>&1; sleep 4
  hamstack doctor >/tmp/hamstack-doctor.log 2>&1
  eq "a healthy setup passes doctor" "$?" 0
  expect_no "and shows no failure" "\[FAIL\]" cat /tmp/hamstack-doctor.log
  # An IC-7300 MK2 needs hamlib 4.7 or newer; doctor must say so on an older one, and not otherwise.
  hamstack rig add icom --profile ic7300mk2 --no-detect >/dev/null 2>&1
  case "$(hamlib_minor)" in
    4.[0-6]) expect_out "an old hamlib is reported as unable to drive the IC-7300 MK2" "icom: radio supported by hamlib +hamlib 4\.[0-6][^ ]* has no driver" hamstack doctor ;;
    *)       expect_out "a current hamlib supports the IC-7300 MK2" "icom: radio supported by hamlib +Icom IC-7300 MK2" hamstack doctor ;;
  esac
  expect_out "a radio that is not plugged in is a warning, not a failure" "icom: radio \(CAT port\)" hamstack doctor
  hamstack rig remove icom >/dev/null 2>&1
}

sc_groups() {
  reset
  local serial; serial=$(hamstack groups 2>/dev/null | awk 'NR==2{print $1}')
  [ -n "$serial" ] || { bad "could not tell which group owns serial ports"; return; }
  local uid; uid=$(id -u)
  # Every check below goes through a brand new login (a new process), because this script's own process keeps
  # whatever groups it started with. A rerun must not depend on how an earlier run left things.
  local fresh="sudo -u $USER -H env XDG_RUNTIME_DIR=$XDG_RUNTIME_DIR DBUS_SESSION_BUS_ADDRESS=$DBUS_SESSION_BUS_ADDRESS PATH=$PATH"
  baseline() {
    sudo gpasswd -d "$USER" "$serial" >/dev/null 2>&1; sudo gpasswd -d "$USER" audio >/dev/null 2>&1
    sudo systemctl restart "user@$uid.service"; sleep 4          # the service manager forgets the groups too
  }
  baseline
  $fresh hamstack linger on >/dev/null 2>&1                      # services run with nobody logged in, so audio matters too
  $fresh hamstack rig add icom --profile ic7300mk2 --no-detect >/dev/null 2>&1   # a radio with a serial port, so doctor checks access to it
  expect_out "not in the $serial group: groups says so" "^$serial .* no +no +no" $fresh hamstack groups
  expect_out "and offers the fix" "Fix: hamstack groups fix" $fresh hamstack groups
  # A login that started before the fix, and asks afterwards:
  ( $fresh bash -c 'sleep 8; hamstack groups' >/tmp/groups-late.txt 2>&1 ) & local probe=$!
  sleep 2
  $fresh hamstack groups fix --yes >/tmp/hamstack-groups.log 2>&1
  eq "groups fix exits 0" "$?" 0
  wait "$probe"
  expect_out "now a member, but a login that began before it does not have it" "^$serial .*yes +no" cat /tmp/groups-late.txt
  expect_out "and it is told to log in again" "log out and back in" cat /tmp/groups-late.txt
  expect_out "a new login has it, but the service manager does not yet" "^$serial .*yes +yes +no" $fresh hamstack groups
  sudo systemctl restart "user@$uid.service"; sleep 4
  expect_out "after the user manager restarts the services have it too" "^$serial .*yes +yes +yes" $fresh hamstack groups
  expect_out "and doctor agrees" "serial port permission +you are in the \"$serial\" group and your services have it" $fresh hamstack doctor
  baseline                                                       # leave things as we found them
}

sc_linger() {
  need_programs; reset
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/dev/null 2>&1
  hamstack linger off >/dev/null 2>&1
  expect_out "linger off is reported" "linger is off" hamstack linger
  expect_out "doctor warns that services start at login, not boot" "start at boot +services start when you log in" hamstack doctor
  hamstack linger on >/dev/null 2>&1
  expect_out "linger on is reported" "linger is on" hamstack linger
  expect_out "doctor is satisfied" "start at boot +services start at boot" hamstack doctor
}

sc_patsync() {
  need_programs; reset
  hamstack config set grid EM10dg >/dev/null 2>&1
  hamstack rig add hf --profile dummy --modem mercury >/dev/null 2>&1
  hamstack station add me --callsign K0TEST >/dev/null 2>&1
  hamstack rig add eoc --profile dummy --modem mercury >/dev/null 2>&1
  hamstack site add home --rigs hf --grid EM10dg >/dev/null 2>&1
  hamstack site add eoc --rigs eoc --grid FN31pr >/dev/null 2>&1
  hamstack site use eoc >/dev/null 2>&1
  python3 - <<EOF
import json, os
p = os.path.expanduser("~/.config/hamstack/pat/me.json")
d = json.load(open(p)); d["secure_login_password"] = "sekret-do-not-touch"; d["listen"] = ["telnet"]
json.dump(d, open(p, "w"), indent=2)
EOF
  cp ~/.config/hamstack/pat/me.json /tmp/me-before.json
  expect_out "doctor notices Pat's locator is for the old place" "Pat locator +Pat's locator is EM10dg but your grid here is FN31pr" hamstack doctor
  expect_out "and that Pat's HF modem points at the old rig" "Pat HF modem +Pat's VARA HF address uses port 8300" hamstack doctor
  hamstack pat sync >/dev/null 2>&1
  eq "pat sync exits 0" "$?" 0
  expect_out "the locator moved" '"locator": "FN31pr"' cat ~/.config/hamstack/pat/me.json
  expect_out "the HF modem moved to the EOC rig's Mercury" '"addr": "localhost:8310"' cat ~/.config/hamstack/pat/me.json
  expect_out "the password was not touched" "sekret-do-not-touch" cat ~/.config/hamstack/pat/me.json
  expect_out "unrelated settings were kept" '"telnet"' cat ~/.config/hamstack/pat/me.json
  eq "a backup of the previous file was kept, byte for byte" "$(cmp -s /tmp/me-before.json ~/.config/hamstack/pat/me.json.hamstack-bak && echo same)" same
  expect_out "doctor is now satisfied about the locator" "Pat locator +Pat's locator \(FN31pr\) matches" hamstack doctor
  expect_out "a second sync changes nothing" "already matches" hamstack pat sync
}

sc_reboot_prepare() {
  need_programs; reset
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/dev/null 2>&1
  hamstack linger on >/dev/null 2>&1
  wait_active pat || true
  check "services are running and enabled before the reboot" active mercury@dummy
  eq "and enabled at login" "$(systemctl --user is-enabled hamstack-mercury@dummy.service)" enabled
}

sc_reboot_check() {
  local s
  for s in rigctld@dummy mercury@dummy pat; do wait_active "$s" 60 || true; check "$s came back by itself after the reboot" active "$s"; done
  for p in 4532 8300; do check "port $p is open after the reboot" port_open "$p"; done
}

sc_tui() {
  need_programs; reset
  if ! command -v tmux >/dev/null; then
    if command -v apt-get >/dev/null; then sudo apt-get install -y tmux >/dev/null 2>&1
    elif command -v dnf >/dev/null; then sudo dnf install -y tmux >/dev/null 2>&1
    elif command -v pacman >/dev/null; then sudo pacman -S --noconfirm tmux >/dev/null 2>&1; fi
  fi
  command -v tmux >/dev/null || { bad "tmux is not available, so the interface cannot be driven"; return; }
  local t=hstest
  cap() { tmux capture-pane -t "$t" -p 2>/dev/null; }
  snd() { tmux send-keys -t "$t" "$@"; sleep 0.8; }
  tmux kill-session -t "$t" 2>/dev/null     # only our own session: never the whole tmux server
  tmux new-session -d -s "$t" -x 110 -y 30 "env XDG_RUNTIME_DIR=$XDG_RUNTIME_DIR DBUS_SESSION_BUS_ADDRESS=$DBUS_SESSION_BUS_ADDRESS PATH=$PATH hamstack"
  sleep 3
  grep -q "How do you want to use it" <(cap) && ok "first run offers the two ways in before anything else" || bad "no first-run offer: $(cap | head -8 | tr '\n' '|')"
  grep -q "With the web dashboard" <(cap) && grep -q "From the terminal only" <(cap) && ok "the web dashboard, or the terminal only" || bad "the two paths are not offered"
  snd 3; snd Enter; sleep 2
  check "declining is remembered" test -f ~/.config/hamstack/.declined-first-run
  grep -q "Welcome to hamstack" <(cap) && ok "a fresh install is welcomed" || bad "no welcome screen: $(cap | head -5 | tr '\n' '|')"
  grep -q "Enter" <(cap) && ok "and told how to start the guided setup" || bad "welcome does not mention Enter"
  snd 2; snd a; snd 2                                    # Rigs, add, the dummy radio
  grep -q "Name this rig" <(cap) && ok "adding a rig asks for a name" || bad "no name prompt"
  snd Enter; snd 4; sleep 2                              # accept the name, choose mercury (control only, xara, ardopcf, mercury)
  expect_out "the rig was added from inside the interface" '"id": "dummy"' cat ~/.config/hamstack/config.json
  snd 4; snd a; snd K 0 T E S T; snd Enter; snd Enter; sleep 2
  expect_out "a station was added from inside the interface" "K0TEST" hamstack stations
  snd 1; snd U; sleep 3; snd S; sleep 6
  for s in rigctld@dummy mercury@dummy pat; do wait_active "$s" 20 || true; check "$s was started from inside the interface" active "$s"; done
  snd 3; snd a; snd h o m e; snd Enter; sleep 2          # typing a word that is also a key name must still be text
  expect_out "a site named like a key (home) was saved" '"id": "home"' cat ~/.config/hamstack/config.json
  snd 6; sleep 5
  grep -qE "up to date|update available" <(cap) && ok "Programs compares with upstream" || bad "Programs shows no versions: $(cap | sed -n 3,8p | tr '\n' '|')"
  snd q; sleep 1
  fails "q quits the interface" tmux has-session -t "$t"
  tmux kill-session -t "$t" 2>/dev/null
}

# nmea SENTENCE: wraps a sentence body in $...*CS with its checksum.
nmea() { local b="$1" c=0 i; for ((i = 0; i < ${#b}; i++)); do c=$((c ^ $(printf '%d' "'${b:i:1}"))); done; printf '$%s*%02X\r\n' "$b" "$c"; }

# A fake GPS receiver: a pty pair that a background loop writes a fixed position into (the ARRL's
# Newington, Connecticut: FN31pr). gpsd opens the other end like a real receiver's serial port.
gps_fake_start() {
  command -v socat >/dev/null || {
    if command -v apt-get >/dev/null; then sudo apt-get install -y socat >/dev/null 2>&1
    elif command -v dnf >/dev/null; then sudo dnf install -y socat >/dev/null 2>&1
    elif command -v pacman >/dev/null; then sudo pacman -S --noconfirm socat >/dev/null 2>&1; fi; }
  command -v socat >/dev/null || return 1
  rm -f "$HOME/gps-in" "$HOME/gps-dev"
  setsid socat pty,raw,echo=0,link="$HOME/gps-in" pty,raw,echo=0,link="$HOME/gps-dev" >/dev/null 2>&1 &
  echo $! >"$HOME/gps-socat.pid"
  local i; for i in $(seq 1 20); do [ -e "$HOME/gps-dev" ] && [ -e "$HOME/gps-in" ] && break; sleep 0.25; done
  [ -e "$HOME/gps-dev" ] || return 1
  (
    while sleep 0.5; do
      nmea "GPGGA,123519,4142.882,N,07243.632,W,1,08,0.9,545.4,M,46.9,M,,"
      nmea "GPRMC,123519,A,4142.882,N,07243.632,W,022.4,084.4,230394,003.1,W"
      nmea "GPGSA,A,3,04,05,09,12,24,,,,,,,,2.5,1.3,2.1"
    done >"$HOME/gps-in"
  ) >/dev/null 2>&1 &
  echo $! >"$HOME/gps-writer.pid"
}
gps_fake_stop() {
  local f; for f in gps-writer gps-socat; do
    [ -f "$HOME/$f.pid" ] && kill "$(cat "$HOME/$f.pid")" 2>/dev/null; rm -f "$HOME/$f.pid"
  done
  rm -f "$HOME/gps-in" "$HOME/gps-dev"
  pkill -u "$(id -u)" -x socat 2>/dev/null
  return 0
}

sc_gps() {
  need_programs; reset; gps_fake_stop
  fails "no GPS is set up yet" hamstack gps grid --timeout 2s
  expect_out "gps with nothing set up says so" "No GPS set up" hamstack gps
  hamstack install gpsd --yes >/tmp/hamstack-gpsd-install.log 2>&1
  eq "hamstack install gpsd exits 0" "$?" 0
  local g=""; for g in "$(command -v gpsd)" /usr/sbin/gpsd /usr/bin/gpsd; do [ -x "$g" ] && break; done
  check "gpsd is installed" test -x "$g"
  expect_out "installing it again is skipped" "already installed" hamstack install gpsd --yes
  # Debian starts a system-wide gpsd; stop it so it does not hold the fake receiver (doctor reports it below).
  local sys_active=""; sys_active=$(systemctl is-active gpsd.socket 2>/dev/null)
  gps_fake_start || { bad "could not create a fake GPS receiver (socat)"; return; }
  expect_out "gps use rejects a path that is not there" "does not exist" hamstack gps use /nonexistent/gps
  expect_out "gps use takes the fake receiver" "gpsd on port 2948" hamstack gps use "$HOME/gps-dev"
  hamstack station add me --callsign K0TEST >/dev/null 2>&1
  hamstack rig add dummy --profile dummy >/dev/null 2>&1
  hamstack units install >/dev/null 2>&1
  check "the gpsd unit file was written" test -f "$HOME/.config/systemd/user/hamstack-gpsd.service"
  expect_no "the unit holds no device or port" "ttyACM|gps-dev|2948" cat "$HOME/.config/systemd/user/hamstack-gpsd.service"
  hamstack start gpsd >/dev/null 2>&1
  wait_active gpsd 15; check "gpsd runs as a hamstack user service" active gpsd
  check "on its own port, not gpsd's standard 2947" port_open 2948
  expect_out "gps status shows a 3D fix" "3D fix" bash -c 'for i in $(seq 1 30); do o=$(hamstack gps 2>&1); grep -q "3D fix" <<<"$o" && break; sleep 1; done; echo "$o"'
  expect_out "gps grid reads the position" "FN31pr" hamstack gps grid --timeout 30s
  expect_out "8-character grid" "FN31pr21" hamstack gps grid --timeout 30s --chars 8
  hamstack config set grid EM10 >/dev/null 2>&1
  expect_out "gps grid offers to save when it differs" "Save it with" hamstack gps grid --timeout 30s
  eq "nothing was saved without --save" "$(hamstack config show 2>&1 | grep -c FN31pr)" 0
  expect_out "gps grid --save saves it" "saved as the grid for default" hamstack gps grid --timeout 30s --save
  expect_out "the saved grid is in the config" "FN31pr" hamstack config show
  hamstack pat sync >/dev/null 2>&1
  expect_out "pat sync points Pat's gpsd at hamstack's" '"addr": "localhost:2948"' cat "$HOME/.config/hamstack/pat/me.json"
  expect_out "doctor sees the receiver" "GPS receiver +OK|GPS receiver .*gps-dev" hamstack doctor
  expect_out "doctor sees a fix" "GPS fix +3D fix, grid FN31pr" hamstack doctor
  if [ "$sys_active" = active ]; then
    expect_out "doctor warns about the system-wide gpsd" "system gpsd" hamstack doctor
  else
    expect_no "doctor does not warn when no system gpsd runs" "system gpsd" hamstack doctor
  fi
  # The receiver goes away: the service must stop quietly, not restart in a loop.
  gps_fake_stop; hamstack restart gpsd >/dev/null 2>&1; sleep 9
  eq "an unplugged receiver leaves gpsd stopped" "$(systemctl --user is-active hamstack-gpsd.service)" failed
  eq "and it did not loop" "$(systemctl --user show -p NRestarts --value hamstack-gpsd.service)" 0
  expect_out "doctor says the receiver is missing" "GPS receiver +GPS receiver not found" hamstack doctor
  # An existing gpsd elsewhere: nothing of ours runs.
  hamstack gps use --addr "localhost:2948" >/dev/null 2>&1
  expect_out "an external gpsd is reported as such" "runs elsewhere" hamstack gps
  eq "no gpsd unit is kept for it" "$(ls "$HOME/.config/systemd/user/" | grep -c gpsd)" 0
  hamstack gps remove >/dev/null 2>&1
  expect_out "removing it" "No GPS set up" hamstack gps
}

sc_ax25() {
  reset
  hamstack install direwolf hamlib --yes >/tmp/hamstack-dw.log 2>&1
  hamstack pat off >/dev/null 2>&1
  hamstack station add me --callsign K0TEST >/dev/null 2>&1
  hamstack rig add pkt --profile dummy --modem direwolf >/dev/null 2>&1
  hamstack units install >/dev/null 2>&1
  hamstack start pkt >/dev/null 2>&1                      # the rig's rigctld and its Direwolf
  wait_active direwolf@pkt 20; check "Direwolf runs" active direwolf@pkt
  check "and offers its AGW port" port_open 8000
  # hamstack's own packet tools: Direwolf's AGW port, no kernel, no root.
  expect_out "packet listen connects to Direwolf's AGW port" "Listening to localhost:8000" timeout 4 hamstack packet listen
  expect_out "packet call dials as the station" "Calling K9TEST as K0TEST" timeout 6 hamstack packet call K9TEST </dev/null
  expect_out "packet call takes digipeaters" "Calling K9TEST via WIDE1-1,WIDE2-1 as K0TEST" timeout 6 hamstack packet call K9TEST WIDE1-1,WIDE2-1 </dev/null
  fails "packet call refuses a bad callsign" hamstack packet call "not a call"
  fails "packet call refuses a bad digipeater" hamstack packet call K9TEST "x;y"
  expect_out "packet listen names the rig that has no Direwolf" "has no Direwolf modem" hamstack packet listen --rig nosuch

  if ! ls /lib/modules/"$(uname -r)"/kernel/net/ax25/ax25.ko* >/dev/null 2>&1 && [ ! -d /sys/module/ax25 ]; then
    expect_out "no kernel AX.25: status says so plainly" "no AX.25 support" hamstack ax25
    fails "no kernel AX.25: setup refuses rather than half-installing" hamstack ax25 setup --yes
    expect_out "and points at the packet tools" "hamstack packet" hamstack ax25 setup --yes
    echo "NOTE: this kernel has no AX.25 module (containers share the host's kernel): kernel steps are skipped here; run this scenario in a VM"
    return
  fi
  expect_out "ax25 status before setup" "not set up" hamstack ax25
  expect_out "setup dry run shows the plan" "axports" hamstack ax25 setup --dry-run
  eq "a dry run changed nothing" "$(grep -c hamstack /etc/ax25/axports 2>/dev/null || echo 0)" 0
  hamstack ax25 setup --yes >/tmp/hamstack-ax25-setup.log 2>&1
  eq "ax25 setup exits 0" "$?" 0
  check "the AX.25 tools are installed" test -x /usr/sbin/kissattach -o -x /usr/bin/kissattach
  expect_out "axports has the port with the station's callsign" "hamstack[[:space:]]+K0TEST[[:space:]]+1200" cat /etc/ax25/axports
  check "the kernel modules are loaded" test -d /sys/module/ax25
  check "and again at boot" test -f /etc/modules-load.d/hamstack-ax25.conf
  for i in $(seq 1 15); do [ -e /tmp/kisstnc ] && break; sleep 1; done
  wait_active direwolf@pkt 20; port_open 8000
  check "Direwolf offers its KISS pseudo-terminal after setup" test -e /tmp/kisstnc
  hamstack ax25 setup --yes >/dev/null 2>&1
  eq "setup is repeatable" "$?" 0
  eq "and does not add the port twice" "$(grep -c '^hamstack' /etc/ax25/axports)" 1
  check "and did not restart Direwolf for nothing" test -e /tmp/kisstnc
  hamstack ax25 attach >/tmp/hamstack-attach.log 2>&1
  eq "ax25 attach exits 0" "$?" 0
  check "kissattach created an AX.25 interface" test -d /sys/class/net/ax0
  expect_out "status shows it attached" "^ +attached" hamstack ax25
  expect_no "ax25 call gets as far as axcall" "not set up|not installed|no AX.25 interface" timeout 5 hamstack ax25 call K9TEST </dev/null
  expect_no "ax25 listen starts axlisten" "no AX.25 port data|not installed" timeout 3 hamstack ax25 listen
  hamstack ax25 detach >/dev/null 2>&1
  sleep 1
  fails "detach removes the interface" test -d /sys/class/net/ax0
}

sc_network() {
  need_programs; reset
  expect_out "network with nothing set up says so" "Nothing is set up yet" hamstack network
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui on --yes --skip-groups --skip-install </dev/null >/dev/null 2>&1
  hamstack stop >/dev/null 2>&1                     # setup --yes starts the services itself: stop them for this check
  for i in $(seq 1 20); do port_closed 8300 && break; sleep 1; done
  expect_out "not running yet is shown as such" "mercury@dummy +HF modem: ARQ control.* +8300 +not running" hamstack network
  hamstack start >/dev/null 2>&1
  wait_active pat 20; port_open 8300
  expect_out "rigctld is local only" "rigctld@dummy +rig control \(hamlib\) +4532 +this computer only" hamstack network
  expect_out "Mercury's ARQ port is live" "8300 +(this computer only|ANY computer on your network)" hamstack network
  expect_out "Mercury's UI port is flagged as open to the network without a password" "UI port \(mercury-qt\) +10000 +ANY computer on your network +no password" hamstack network
  expect_out "and the warning says what to do" "hamstack config set ui off" hamstack network
  expect_out "Pat's web UI is listed" "pat +Winlink web UI \(K0TEST\) +8080 +this computer only" hamstack network
  expect_out "this computer's address is shown" "This computer: [0-9]+\." hamstack network
  expect_out "the AX.25 state is shown" "AX.25 \(the Linux kernel's packet stack\)" hamstack network
}

# The transmit watchdog: with the HF modem running, a radio left keyed (a hung modem) is unkeyed after 30 s and the
# modem restarted. The dummy radio is keyed by hand here; nothing reaches the air.
sc_txguard() {
  need_programs; reset
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/dev/null 2>&1
  wait_active mercury@dummy 20 || true
  check "mercury runs" active mercury@dummy
  local pid0; pid0=$(systemctl --user show -p MainPID --value hamstack-mercury@dummy.service)
  # hamlib's own client to rigctld (model 2): nc's options differ between distributions (Debian's -q is not in the
  # netcat Fedora and Arch ship).
  timeout 5 rigctl -m 2 -r 127.0.0.1:4532 T 1 >/dev/null 2>&1
  eq "the dummy radio is keyed" "$(timeout 5 rigctl -m 2 -r 127.0.0.1:4532 t 2>/dev/null | tail -1)" 1
  sleep 36
  eq "the watchdog unkeyed it" "$(timeout 5 rigctl -m 2 -r 127.0.0.1:4532 t 2>/dev/null | tail -1)" 0
  wait_active mercury@dummy 20 || true
  check "mercury runs again" active mercury@dummy
  local pid1; pid1=$(systemctl --user show -p MainPID --value hamstack-mercury@dummy.service)
  if [ "$pid0" != "$pid1" ]; then ok "mercury was restarted"; else bad "mercury was not restarted (pid $pid0)"; fi
  reset
}

# A rig with two HF modems runs one at a time: switching stops and disables one and enables and starts the other.
# (ardopcf cannot run here, with no sound card: the check is that it is the one enabled, and Mercury stopped.)
sc_modemswitch() {
  need_programs; reset
  command -v ardopcf >/dev/null || hamstack install ardopcf --yes >/tmp/hamstack-ardopcf.log 2>&1
  check "ardopcf is installed" command -v ardopcf
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/dev/null 2>&1
  wait_active mercury@dummy 20 || true
  check "mercury runs first" active mercury@dummy
  check "a modem to switch to can be added" hamstack rig set dummy alt ardopcf
  expect_out "rigs shows what it can switch to" "mercury \(or ardopcf\)" hamstack rigs
  hamstack rig switch dummy ardopcf >/tmp/hamstack-switch.log 2>&1
  local i; for i in $(seq 1 10); do active mercury@dummy || break; sleep 1; done
  fails "mercury stopped after the switch" active mercury@dummy
  expect_no "mercury no longer starts at login" "^enabled" systemctl --user is-enabled hamstack-mercury@dummy.service
  eq "ardopcf is the one enabled" "$(systemctl --user is-enabled hamstack-ardopcf@dummy.service 2>/dev/null)" enabled
  expect_out "rigs shows the switch" "ardopcf \(or mercury\)" hamstack rigs
  hamstack pat sync >/dev/null 2>&1
  check "Pat's ARDOP points at ardopcf's own port" grep -q '"localhost:8304"' "$HOME/.config/hamstack/pat/k0test.json"
  check "Pat's VARA still points at Mercury" grep -q '"localhost:8300"' "$HOME/.config/hamstack/pat/k0test.json"
  hamstack rig switch dummy mercury >/dev/null 2>&1
  wait_active mercury@dummy 20 || true
  check "switching back starts mercury again" active mercury@dummy
  fails "and ardopcf is not running" active ardopcf@dummy
  hamstack stop mercury@dummy >/dev/null 2>&1
  eq "stopping a modem leaves it stopped, not failed" "$(systemctl --user is-active hamstack-mercury@dummy.service 2>/dev/null)" inactive
  hamstack start mercury@dummy >/dev/null 2>&1; wait_active mercury@dummy 20 || true
  # xara: hamstack builds it from source with cargo (the real build is slow and is run by hand, see
  # docs/radios-and-sites.md); here, its plan. Then a stand-in on PATH answers --version; the dummy radio has no sound
  # card, so the service stops at that check, which still shows the unit runs it.
  rm -rf "$HOME/.local/share/hamstack/apps/xara" "$HOME/.local/bin/xara" "$HOME/.local/bin/xara-monitor" # a real build left by hand
  expect_out "install xara plans a cargo build" "cargo build --release --locked -p xara \(" hamstack install xara --dry-run
  expect_out "with --registered, the registered feature" "cargo build --release --locked -p xara --features registered" hamstack install xara --registered --dry-run
  expect_out "install mercury-ui plans a Go build of Mercury's own program" "Compile mercury-ui: go build -trimpath" hamstack install mercury-ui --dry-run --force
  fails "a dry run does not save the registered choice" grep -q xara_registered_build "$HOME/.config/hamstack/config.json"
  expect_out "install --list says xara is built from source" "xara .*built from source" hamstack install --list
  check "xara can be added before it is installed" hamstack rig set dummy alt xara
  expect_out "switching to xara before it is installed is refused, saying how to get it" "keeps mercury: xara is not installed.*hamstack install xara" hamstack rig switch dummy xara
  check "and mercury keeps running" active mercury@dummy
  expect_out "run says how to get it too" "xara is not installed: run hamstack install xara" hamstack run xara dummy
  mkdir -p "$HOME/.local/bin"; printf '#!/bin/sh\n[ "$1" = --version ] && echo "xara 0.0.0" && exit 0\necho "$*" > "$HOME/xara-args"\nsleep 600\n' > "$HOME/.local/bin/xara"; chmod 755 "$HOME/.local/bin/xara"
  expect_out "an installed xara is found with its version" "xara +0\.0\.0" hamstack versions --offline
  hamstack rig switch dummy xara >/tmp/hamstack-switch.log 2>&1
  for i in $(seq 1 10); do active mercury@dummy || break; sleep 1; done
  fails "mercury stopped for xara" active mercury@dummy
  eq "xara is the one enabled" "$(systemctl --user is-enabled hamstack-xara@dummy.service 2>/dev/null)" enabled
  expect_out "its unit runs hamstack run xara" "run xara dummy" systemctl --user show -p ExecStart hamstack-xara@dummy.service
  expect_out "with xara there, it gets as far as the sound card (the dummy radio has none)" "no sound card, and xara needs one" hamstack run xara dummy
  expect_out "units show gives xara's command line" "xara --call K0TEST --hf 2300 --audio alsa .*--ptt rigctld:127.0.0.1:[0-9]+ --addr 127.0.0.1 --port 8300 --kiss-port off" hamstack units show
  hamstack pat sync >/dev/null 2>&1
  check "Pat's VARA points at xara's port (the one Mercury had)" grep -q '"localhost:8300"' "$HOME/.config/hamstack/pat/k0test.json"
  hamstack rig switch dummy mercury >/dev/null 2>&1
  wait_active mercury@dummy 20 || true
  check "and back to mercury" active mercury@dummy
  rm -f "$HOME/.local/bin/xara" "$HOME/xara-args"
  reset
}

# The dashboard's sudo password for jobs, with the real sudo: a second account "pwuser" that needs its password, the
# password passed on descriptor 3 the way a dashboard job passes it, and a fake "sudo" first on its PATH that only
# records that it ran. Covers the commands password jobs run (system update, install, a source build, dashboard
# repair) and checks the password appears in no output and never reaches the fake.
sudo_pw_prepare() {
  sudo sh -c 'id pwuser >/dev/null 2>&1 || useradd -m -s /bin/bash pwuser
    echo "pwuser ALL=(ALL) ALL" > /etc/sudoers.d/pwuser; chmod 440 /etc/sudoers.d/pwuser
    pw=$(head -c 24 /dev/urandom | base64 | tr -dc A-Za-z0-9 | head -c 16); echo "pwuser:$pw" | chpasswd
    for f in /home/pwuser/pw /home/tester/sudo-pw; do install -m 600 /dev/null "$f"; printf %s "$pw" > "$f"; done
    chown pwuser /home/pwuser/pw; chown tester /home/tester/sudo-pw
    install -m 600 -o pwuser /dev/null /home/pwuser/bad; printf %s "wrong-$pw" > /home/pwuser/bad
    install -d -o pwuser -g pwuser /home/pwuser/.local /home/pwuser/.local/bin
    printf "#!/bin/sh\necho \"\$*\" >> /home/pwuser/fake-sudo-ran\nexec /usr/bin/sudo \"\$@\"\n" > /home/pwuser/.local/bin/sudo
    chown pwuser /home/pwuser/.local/bin/sudo; chmod 755 /home/pwuser/.local/bin/sudo; rm -f /home/pwuser/fake-sudo-ran'
}
# as_pw FILE COMMAND: runs COMMAND as pwuser with a dashboard job's environment and the password from FILE on fd 3.
as_pw() {
  local file="$1"; shift
  sudo runuser -u pwuser -- env -i HOME=/home/pwuser USER=pwuser LOGNAME=pwuser PATH=/home/pwuser/.local/bin:/usr/local/bin:/usr/bin:/bin \
    HAMSTACK_SUDO=fd HAMSTACK_SUDO_N=1 TERM=dumb NO_COLOR=1 DEBIAN_FRONTEND=noninteractive \
    sh -c "cd /home/pwuser && $* 3<$file </dev/null" 2>&1
}
no_leak() { if grep -qF -f "$HOME/sudo-pw" "$2"; then bad "$1: the password is in the output"; else ok "$1: the password is in no output"; fi; }
no_bypass() {  # a sudo that is not priv's (or a terminal prompt) shows up as one of these
  if grep -qiE 'a password is required|a terminal is required|no tty present' "$2"; then bad "$1: a sudo call did not get the password ($(grep -iE 'password is required|terminal is required|no tty' "$2" | head -1))"; else ok "$1: every sudo got the password"; fi
}
# pw_step NAME COMMAND: runs COMMAND as pwuser with the job password; checks it succeeds, leaks nothing and that
# every sudo got the password. On a failure it shows the end of the output (only once it is known to hold no password).
pw_step() {
  local name="$1" o=/tmp/hamstack-sudo.out; shift
  as_pw pw "$@" >$o; local r=$?
  eq "$name with the job password" "$r" 0
  no_leak "$name" $o; no_bypass "$name" $o
  if [ "$r" -ne 0 ] && ! grep -qF -f "$HOME/sudo-pw" $o; then tail -6 $o | sed 's/^/    | /'; fi
}
sc_sudo() {
  sudo_pw_prepare || { bad "could not create the password account"; return; }
  local o=/tmp/hamstack-sudo.out
  pw_step "system update" hamstack system update --yes
  pw_step "install of a packaged program (gpsd)" hamstack install gpsd --yes
  pw_step "source build (ardopcf)" hamstack install ardopcf --yes
  check "the source build put ardopcf in the account's ~/.local/bin" sudo test -x /home/pwuser/.local/bin/ardopcf
  pw_step "dashboard repair" hamstack dashboard repair --yes
  as_pw pw hamstack network firewall install --yes >$o; eq "firewall install with the job password" "$?" 0; no_leak "firewall install" $o
  eq "the firewall's sudo rule is 0440" "$(sudo stat -c %a /etc/sudoers.d/hamstack-network-"$(id -u pwuser)" 2>/dev/null)" 440
  check "visudo finds every sudoers file valid" sudo visudo -c
  if sudo grep -q -- '-S' /home/pwuser/fake-sudo-ran 2>/dev/null; then bad "the sudo first on PATH was given the password"; else ok "the sudo first on PATH was never given the password"; fi
  as_pw bad hamstack system allow --yes >$o; local r=$?
  check "a wrong password fails" test "$r" -ne 0
  eq "a wrong password is one sudo try" "$(grep -c 'incorrect password attempt' $o)" 1
  check "visudo still finds every sudoers file valid" sudo visudo -c
  # tester has a NOPASSWD rule: sudo never reads the password, which must not reach the command instead.
  HAMSTACK_SUDO=fd hamstack system allow --yes 3<"$HOME/sudo-pw" </dev/null >$o 2>&1; eq "system allow with a password and a NOPASSWD rule" "$?" 0
  no_leak "system allow (NOPASSWD)" $o
  hamstack system disallow --yes >/dev/null 2>&1
  # tidy: the account, its firewall pieces and its files
  sudo sh -c 'systemctl disable --now hamstack-network-access.service >/dev/null 2>&1
    rm -f /etc/systemd/system/hamstack-network-access.service /etc/sudoers.d/hamstack-network-* /etc/sudoers.d/pwuser /usr/local/libexec/hamstack-network-access.py*
    rm -rf /etc/hamstack-network-access; for t in $(nft list tables 2>/dev/null | awk "/hamstack_/{print \$3}"); do nft delete table inet "$t"; done
    systemctl daemon-reload; userdel -r pwuser 2>/dev/null; rm -f /home/tester/sudo-pw' >/dev/null 2>&1
  rm -f $o
}

sc_apps() {
  reset
  expect_out "install --list shows every program" "fldigi .*wsjtx-improved .*js8call .*xastir" bash -c 'hamstack install --list | tr "\n" " "'
  expect_out "and how each would be installed here" "(distribution package|built from source|AUR only)" hamstack install --list
  expect_out "versions lists the new programs too" "flrig" hamstack versions --offline
  # hamlib may already be there (the install scenario runs first in the same instance): either way the reason shows.
  expect_out "a dependency is pulled in, with the reason" "(also installing hamlib|hamlib is already installed) \(needed by mercury\)" hamstack install mercury --dry-run
  expect_out "suggestions are listed, never added silently" "Suggested with these" hamstack install fldigi --dry-run
  expect_no "and not installed unasked" "Install flrig|flrig" bash -c 'hamstack install fldigi --dry-run 2>&1 | sed -n "/Plan:/,\$p"'
  fails "conflicting programs refuse to install together" hamstack install wsjtx wsjtx-improved --dry-run
  expect_out "and say which" "wsjtx.*wsjtx-improved|cannot both be installed" hamstack install wsjtx wsjtx-improved --dry-run
  fails "an unknown program is refused" hamstack install nosuchprogram --dry-run
  if command -v pacman >/dev/null; then
    expect_out "Arch: a program only the AUR has says so, and does not build AUR packages" "only in the AUR" hamstack install ax25 --yes
    expect_out "Arch: but it can be built from source" "Building xastir .* from source" hamstack install xastir --from-source --dry-run
  else
    hamstack install flamp --yes >/tmp/hamstack-flamp.log 2>&1
    eq "a distribution package installs" "$?" 0
    expect_out "and is then known with its version" "flamp +[0-9]+\.[0-9]+" hamstack versions --offline
    expect_out "a source build is planned for the newest release" "Download flamp .* source" hamstack install flamp --from-source --dry-run
    expect_out "with the disclaimer" "installs compilers and development libraries" hamstack install flamp --from-source --dry-run
  fi
  # The guided setup with no radio and none of the activities installs programs and sets nothing up.
  if ! command -v pacman >/dev/null; then
    printf '0\n0\nflmsg\n\ny\n' | hamstack setup >/tmp/hamstack-pick.log 2>&1
    expect_out "setup can just install chosen programs" "(already installed|Install flmsg)" cat /tmp/hamstack-pick.log
    check "and sets nothing up" test ! -e "$HOME/.config/hamstack/config.json"
  fi
  # A rig's Direwolf can be configured.
  hamstack pat off >/dev/null 2>&1
  hamstack station add me --callsign K0TEST >/dev/null 2>&1
  hamstack rig add pkt --profile dummy --modem direwolf >/dev/null 2>&1
  expect_out "direwolf show gives the defaults" "modem speed:  1200 baud \(the default\)" hamstack direwolf show
  hamstack direwolf set pkt baud 9600 >/dev/null 2>&1; hamstack direwolf set pkt call K0TEST-10 >/dev/null 2>&1; hamstack direwolf set pkt txdelay 40 >/dev/null 2>&1
  expect_out "settings reach the generated configuration" "MODEM 9600" hamstack direwolf show
  expect_out "with the callsign and SSID" "MYCALL K0TEST-10" hamstack direwolf show
  expect_out "and the timing" "TXDELAY 40" hamstack direwolf show
  fails "a bad setting is refused" hamstack direwolf set pkt baud 1234
  expect_out "digipeating comes with a warning" "harms a whole area" hamstack direwolf set pkt digipeat on
  expect_out "and writes the digipeater rule" "DIGIPEAT 0 0" hamstack direwolf show
  hamstack direwolf set pkt digipeat off >/dev/null 2>&1
  mkdir -p "$HOME/.config/hamstack/rigs/pkt"; echo "PBEACON delay=1 every=30" > "$HOME/.config/hamstack/rigs/pkt/direwolf.extra"
  expect_out "the user's own lines are kept, last" "your own lines: 1" hamstack direwolf show
  # WSJT-X 3.2.1 links jt9 with -z noexecstack, but its Fortran needs an executable stack: unmarked, jt9 crashes on
  # the first signal it decodes. Checked where an earlier run built WSJT-X and a signal generator exists (ft8sim, from
  # Debian's package), on a copy unmarked as the build leaves it, in a scratch HOME.
  if [ -x "$HOME/.local/bin/jt9" ] && command -v ft8sim >/dev/null && command -v python3 >/dev/null; then
    local jh; jh=$(mktemp -d); mkdir -p "$jh/.local/bin"
    cp "$HOME/.local/bin/jt9" "$jh/.local/bin/jt9"
    python3 - "$jh/.local/bin/jt9" <<'PY'
import struct, sys
p = sys.argv[1]; b = bytearray(open(p, "rb").read())
phoff = struct.unpack_from("<Q", b, 0x20)[0]; es, n = struct.unpack_from("<HH", b, 0x36)
for i in range(n):
    o = phoff + i * es
    if struct.unpack_from("<I", b, o)[0] == 0x6474e551:
        struct.pack_into("<I", b, o + 4, struct.unpack_from("<I", b, o + 4)[0] & ~1)
open(p, "wb").write(b)
PY
    (cd "$jh" && ft8sim "CQ K1ABC FN31" 1500 0 0 0 1 -5 >/dev/null 2>&1)
    fails "an unmarked jt9 crashes on a signal" bash -c "cd '$jh' && timeout 60 .local/bin/jt9 -8 -d 3 000000_000001.wav 2>&1 | grep -q K1ABC"
    expect_out "doctor finds it" "built programs .*jt9.*executable stack" env HOME="$jh" XDG_CONFIG_HOME="$jh/.config" hamstack doctor
    expect_out "app repair marks it" "marked .*jt9 as needing an executable stack" env HOME="$jh" XDG_CONFIG_HOME="$jh/.config" hamstack app repair
    expect_out "and the marked jt9 decodes" "CQ K1ABC FN31" bash -c "cd '$jh' && timeout 60 .local/bin/jt9 -8 -d 3 000000_000001.wav"
    expect_no "doctor is then quiet about it" "built programs" env HOME="$jh" XDG_CONFIG_HOME="$jh/.config" hamstack doctor
    rm -rf "$jh"
  else
    echo "SKIP: jt9 executable stack (no WSJT-X built here, or no ft8sim)"
  fi
}

# The dashboard's page relays: with the dashboard on, Pat listens on this computer only and the dashboard serves its
# page on Pat's port plus 1000 over HTTPS, to dashboard logins only. The password is set from standard input.
sc_relay() {
  need_programs; reset
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-relay-setup.log 2>&1
  eq "setup exits 0" "$?" 0
  hamstack web on --yes --port 8443 </dev/null >/tmp/hamstack-web-on.log 2>&1
  eq "the dashboard turns on" "$?" 0
  expect_out "the password is set from standard input" "password saved" bash -c "printf 'relay-test-pass\n' | hamstack web password --stdin"
  hamstack restart >/tmp/hamstack-relay-restart.log 2>&1
  wait_active web 30 || true; wait_active pat 30 || true
  check "the dashboard runs" active web
  check "Pat runs" active pat
  local i; for i in $(seq 1 30); do port_open 9080 1 && break; sleep 1; done
  expect_out "Pat listens on this computer only" "127\.0\.0\.1:8080 " ss -ltn
  expect_out "the dashboard serves Pat's page on 9080" ":9080 " ss -ltn
  eq "Pat's page without a login is refused" "$(curl -sk -o /dev/null -w '%{http_code}' https://127.0.0.1:9080/)" 401
  local jar; jar=$(mktemp)
  curl -sk -c "$jar" -o /dev/null --data-urlencode "password=relay-test-pass" https://127.0.0.1:8443/login
  eq "logged in, Pat's page comes through" "$(curl -sk -b "$jar" -o /dev/null -w '%{http_code}' https://127.0.0.1:9080/ui)" 200
  expect_out "and it is Pat's" "Pat" curl -sk -b "$jar" https://127.0.0.1:9080/ui
  # Pat's form windows are sandboxed: their submit carries no login cookie, only the pass made when they opened.
  local pass; pass=$(curl -sk -b "$jar" -b forminstance=1 -o /dev/null -w '%{redirect_url}' "https://127.0.0.1:9080/api/forms?template=x.txt" | sed -n 's/.*hsform=\([A-Z0-9]*\).*/\1/p')
  eq "a sandboxed form's submit is refused without a pass" "$(curl -sk -H 'Origin: null' -o /dev/null -w '%{http_code}' -d a=b "https://127.0.0.1:9080/api/form?template=x.txt")" 401
  eq "with its pass it reaches Pat (which has no such form)" "$(curl -sk -H 'Origin: null' -o /dev/null -w '%{http_code}' -d a=b "https://127.0.0.1:9080/api/form?template=x.txt&hsform=$pass")" 404
  expect_out "the Network list shows both ports" "Winlink web UI \(through the dashboard\) +9080" hamstack network
  eq "the status screen is off unless turned on" "$(curl -sk -o /dev/null -w '%{http_code}' https://127.0.0.1:8443/api/status)" 404
  hamstack config set status-page on >/dev/null 2>&1 || true
  expect_out "turned on, it needs no login" '"station":' curl -sk https://127.0.0.1:8443/api/status
  # Accounts (docs/multi-user.md): a member logs in by name, sees the station, and changes no settings.
  expect_out "a member account is added" "account k0club added" bash -c "printf 'member-test-pass\n' | hamstack dashboard user add K0CLUB --stdin"
  local mjar; mjar=$(mktemp)
  eq "the member logs in by name" "$(curl -sk -c "$mjar" -o /dev/null -w '%{http_code}' --data-urlencode name=k0club --data-urlencode password=member-test-pass https://127.0.0.1:8443/login)" 303
  eq "the member sees the station" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' https://127.0.0.1:8443/api/state)" 200
  eq "the member changes no settings" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' -H 'X-Hamstack: 1' -H 'Origin: https://127.0.0.1:8443' -d '{"action":"test"}' https://127.0.0.1:8443/api/manage)" 403
  eq "without a grant the member is refused Pat's mail" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' https://127.0.0.1:9080/ui)" 403
  expect_out "a grant to compose on the station" "may now compose" hamstack dashboard access grant k0club station:k0test compose
  eq "with it, Pat's mail comes through" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' https://127.0.0.1:9080/ui)" 200
  eq "but not connecting (it transmits)" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' https://127.0.0.1:9080/api/connect)" 403
  eq "nor Pat's settings (they hold the Winlink password)" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' https://127.0.0.1:9080/api/config)" 403
  expect_out "reading mail took no radio" '"locks":null' curl -sk -b "$jar" https://127.0.0.1:8443/api/locks
  hamstack dashboard access grant k0club rig:dummy operate >/dev/null
  # One operator per radio: the owner operates the rig, and the member must ask for it.
  curl -sk -b "$jar" -o /dev/null -X POST -H 'X-Hamstack: 1' -H 'Origin: https://127.0.0.1:8443' -H 'Content-Type: application/json' -d '{}' https://127.0.0.1:8443/api/rig/dummy/set
  expect_out "the owner now holds the rig" '"holder":"owner"' curl -sk -b "$jar" https://127.0.0.1:8443/api/locks
  eq "the member is told the rig is the owner's" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' -X POST -H 'X-Hamstack: 1' -H 'Origin: https://127.0.0.1:8443' -H 'Content-Type: application/json' -d '{}' https://127.0.0.1:8443/api/rig/dummy/set)" 409
  eq "and can ask for it" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' -X POST -H 'X-Hamstack: 1' -H 'Origin: https://127.0.0.1:8443' https://127.0.0.1:8443/api/locks/dummy/request)" 200
  expect_out "the owner sees the request" '"by":"k0club"' curl -sk -b "$jar" https://127.0.0.1:8443/api/locks
  expect_out "the audit log has it" 'lock.request' curl -sk -b "$jar" https://127.0.0.1:8443/api/audit
  hamstack dashboard user remove k0club >/dev/null
  sleep 6 # logins of a removed account end within seconds
  eq "a removed account's login ends" "$(curl -sk -b "$mjar" -o /dev/null -w '%{http_code}' https://127.0.0.1:8443/api/state)" 401
  eq "the owner's login is untouched" "$(curl -sk -b "$jar" -o /dev/null -w '%{http_code}' https://127.0.0.1:8443/api/state)" 200
  rm -f "$jar" "$mjar"
  # On 443 the kernel's limit goes down to 80, and plain http://HOST/ is sent on to https://.
  hamstack web on --yes --port 443 </dev/null >/tmp/hamstack-web-443.log 2>&1
  eq "on 443 user services may listen from port 80" "$(cat /proc/sys/net/ipv4/ip_unprivileged_port_start)" 80
  local j; for j in $(seq 1 20); do port_open 80 1 && break; sleep 1; done
  eq "plain http://HOST/ is redirected to https://" "$(curl -s -o /dev/null -w '%{http_code} %{redirect_url}' http://127.0.0.1/)" "308 https://127.0.0.1/"
}

# The system install (docs/multi-user.md): the station run by a "hamstack" service account, with nobody logged in.
sc_system() {
  need_programs; reset
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-sys-own.log 2>&1
  local i; for i in $(seq 1 30); do systemctl --user list-units --no-legend --state=active 'hamstack-*' | grep -q . && break; sleep 1; done
  check "this account's own station runs first" bash -c "systemctl --user list-units --no-legend --state=active 'hamstack-*' | grep -q ."
  expect_out "it refuses while this account's own hamstack runs" "hamstack is running for $(id -un)" bash -c "hamstack setup --system winlink --yes </dev/null"
  reset
  local before; before=$(sudo ls /etc/sudoers.d /etc/sysctl.d; sysctl -n net.ipv4.ip_unprivileged_port_start)
  # The account looks releases up too: give it the same GitHub token, if there is one (a file, mode 0600).
  [ -s "$HOME/.config/hamstack/github-token" ] && sudo install -D -m 0600 "$HOME/.config/hamstack/github-token" /var/lib/hamstack/.config/hamstack/github-token
  # Not --skip-install: the account installs its own programs, through its root helper (names checked).
  hamstack setup --system winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups </dev/null >/tmp/hamstack-sys.log 2>&1
  eq "setup --system exits 0" "$?" 0
  check "the hamstack account exists" id hamstack
  expect_out "it has no login shell" "nologin" getent passwd hamstack
  expect_out "its services start at boot" "Linger=yes" loginctl show-user hamstack -p Linger
  local u; u=$(id -u hamstack)
  local i; for i in $(seq 1 30); do sudo runuser -u hamstack -- env XDG_RUNTIME_DIR=/run/user/$u systemctl --user is-active -q hamstack-rigctld@dummy.service && break; sleep 1; done
  eq "rig control runs as hamstack" "$(sudo runuser -u hamstack -- env XDG_RUNTIME_DIR=/run/user/$u systemctl --user is-active hamstack-rigctld@dummy.service)" active
  check "it runs from its own copy of hamstack" sudo test -x /var/lib/hamstack/.local/bin/hamstack
  check "its update-and-restart rule is in place" sudo test -e /etc/sudoers.d/hamstack-system-hamstack
  expect_out "its root helper is root's" "^0 755" sudo stat -c '%u %a' /usr/local/lib/hamstack/hamstack-root
  fails "it may not run anything else as root" sudo runuser -u hamstack -- sudo -n true
  sudo runuser -u hamstack -- env HOME=/var/lib/hamstack XDG_RUNTIME_DIR=/run/user/$u /var/lib/hamstack/.local/bin/hamstack install gpsd --force --yes </dev/null >/tmp/hamstack-sys-gpsd.log 2>&1
  eq "it installs a program through the helper" "$?" 0
  local start; start=$(sysctl -n net.ipv4.ip_unprivileged_port_start)
  sudo runuser -u hamstack -- env HOME=/var/lib/hamstack XDG_RUNTIME_DIR=/run/user/$u /var/lib/hamstack/.local/bin/hamstack dashboard on --port 443 --yes </dev/null >/tmp/hamstack-sys-web.log 2>&1
  eq "its dashboard on port 443 (the helper lowers the port limit when it is above 443)" "$(sysctl -n net.ipv4.ip_unprivileged_port_start)" "$(( start < 443 ? start : 443 ))"
  sudo runuser -u hamstack -- sh -c 'mkdir -p /var/lib/hamstack/.config/pat && echo "{}" > /var/lib/hamstack/.config/pat/config.json && chmod 600 /var/lib/hamstack/.config/pat/config.json'
  rm -rf /tmp/hamstack-sys-backup
  hamstack uninstall --system --backup /tmp/hamstack-sys-backup --remove-data --yes </dev/null >/tmp/hamstack-sys-un.log 2>&1
  eq "uninstall --system exits 0" "$?" 0
  fails "the account is gone" id hamstack
  fails "its home is gone" sudo test -e /var/lib/hamstack
  fails "its rules are gone" sudo test -e /etc/sudoers.d/hamstack-system-hamstack
  fails "its helper is gone" sudo test -e /usr/local/lib/hamstack/hamstack-root
  expect_out "the backup has Pat's settings, private and the admin's" "^600 $(id -un)$" stat -c '%a %U' /tmp/hamstack-sys-backup/.config/pat/config.json
  eq "sudoers.d, sysctl.d and the port limit are as they were" "$(sudo ls /etc/sudoers.d /etc/sysctl.d; sysctl -n net.ipv4.ip_unprivileged_port_start)" "$before"
  rm -rf /tmp/hamstack-sys-backup
}

# A fresh hamstack with no station and no Pat: programs install and the dashboard runs; a station brings Pat in.
sc_nopat() {
  reset
  hamstack install fldigi --yes </dev/null >/tmp/hamstack-nopat-install.log 2>&1
  eq "fldigi installs with no station" "$?" 0
  expect_out "start with nothing set up says so, and succeeds" "Nothing to start" hamstack start
  hamstack web on --yes --port 8443 --access network </dev/null >/tmp/hamstack-nopat-web.log 2>&1
  eq "the dashboard turns on with no station and no Pat" "$?" 0
  local i; for i in $(seq 1 20); do systemctl --user is-active -q hamstack-web.service && break; sleep 1; done
  eq "and runs" "$(systemctl --user is-active hamstack-web.service)" active
  local lan; lan=$(ip -4 -o addr show scope global | awk '{sub(/\/.*/, "", $4); print $4; exit}')
  for i in $(seq 1 10); do curl -sk -o /dev/null "https://127.0.0.1:8443/" && break; sleep 1; done
  check "on the network, it answers on its LAN address" curl -sk -o /dev/null "https://$lan:8443/"
  check "and on localhost too" curl -sk -o /dev/null "https://127.0.0.1:8443/"
  # The support report: the dashboard's log in it (read from this user's journal), the computer's name hidden.
  rm -rf /tmp/hamstack-report && mkdir -p /tmp/hamstack-report
  hamstack report --since -10min /tmp/hamstack-report/r.zip >/dev/null 2>&1
  eq "a support report is written" "$?" 0
  (cd /tmp/hamstack-report && python3 -c 'import zipfile; zipfile.ZipFile("r.zip").extractall()')
  check "with the dashboard's log lines in it" grep -q "hamstack-web" /tmp/hamstack-report/logs/hamstack-web.service.log
  check "and the computer's name hidden" bash -c 'f=(/tmp/hamstack-report/summary.txt /tmp/hamstack-report/logs/hamstack-web.service.log); test -r "${f[0]}" && test -r "${f[1]}" && ! grep -qF -- "$(hostname)" "${f[@]}"'
  expect_out "a time the journal cannot take is refused" "not a time the journal understands" hamstack report --since '1h; id' /tmp/hamstack-report/x.zip
  fails "no Pat service without a station" test -e "$HOME/.config/systemd/user/hamstack-pat.service"
  command -v pat >/dev/null || hamstack install pat --yes </dev/null >/tmp/hamstack-nopat-pat.log 2>&1 # not left by an earlier scenario
  expect_out "a station (its id lowercased) brings Pat in" "Start Pat with" hamstack station add Home --callsign K0TEST
  check "Pat's service is written" test -e "$HOME/.config/systemd/user/hamstack-pat.service"
  hamstack start pat >/dev/null 2>&1
  for i in $(seq 1 20); do systemctl --user is-active -q hamstack-pat.service && break; sleep 1; done
  eq "and Pat runs" "$(systemctl --user is-active hamstack-pat.service)" active
  # Pat's program gone: start skips Pat and starts the rest.
  local pb; pb=$(command -v pat); hamstack units remove >/dev/null 2>&1; sudo mv "$pb" "$pb.away"
  expect_out "a station whose Pat is missing: Pat is skipped" "pat: skipped" hamstack start
  eq "and the dashboard still runs" "$(systemctl --user is-active hamstack-web.service)" active
  sudo mv "$pb.away" "$pb"
  reset
  # A setup without Winlink: a callsign for the packet modem, and no Pat in what it says or runs.
  hamstack setup --components rigctld,direwolf --radio dummy --callsign K0TEST --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-nowl.log 2>&1
  eq "a setup without Winlink succeeds" "$?" 0
  expect_no "and says nothing of Pat or Winlink" "Pat|Winlink" cat /tmp/hamstack-nowl.log
  expect_no "the network list leaves Pat out" "Pat and" hamstack network
  expect_no "doctor has no Pat checks" "Pat " hamstack doctor
  reset
}

# A simulated radio link: two rigs on hamlib's dummy radio, wired to each other through the kernel's ALSA loopback
# card (what one plays, the other hears), so a modem pair is tested with nothing transmitted. Needs its own kernel:
# runs in the Pop!_OS VM; a container shares the host's kernel and cannot load the module, so it is skipped there.
sc_simradio() {
  reset
  if systemd-detect-virt -q -c; then
    echo "SKIP: simulated radio (a container cannot load snd-aloop; run it in the VM)"
    return
  fi
  sudo modprobe snd-aloop pcm_substreams=1
  check "the loopback card is there" grep -q Loopback /proc/asound/cards
  hamstack install direwolf hamlib --yes </dev/null >/tmp/hamstack-sim-install.log 2>&1
  eq "Direwolf and hamlib install" "$?" 0
  mkdir -p ~/.config/hamstack/profiles
  echo '{"id": "simradio", "name": "Simulated radio", "rig": {"model": 1}, "audio": {}, "notes": "For tests: nothing is transmitted."}' >~/.config/hamstack/profiles/simradio.json
  hamstack station add home --callsign K0TEST >/dev/null 2>&1
  hamstack pat off >/dev/null 2>&1
  hamstack rig add a --profile simradio --modem direwolf --bands vhf >/dev/null 2>&1
  hamstack rig add b --profile simradio --modem direwolf --bands vhf >/dev/null 2>&1
  check "a rig takes an ALSA device by name" hamstack rig set a audio plughw:CARD=Loopback,DEV=0
  check "and the other rig the loopback's other end" hamstack rig set b audio plughw:CARD=Loopback,DEV=1
  expect_out "a device name with anything else in it is refused" "is not a sound card" hamstack rig set a audio $'plughw:0\nPTT RIG'
  hamstack start >/tmp/hamstack-sim-start.log 2>&1
  local i; for i in $(seq 1 20); do systemctl --user is-active -q hamstack-direwolf@a && systemctl --user is-active -q hamstack-direwolf@b && break; sleep 1; done
  eq "both Direwolfs run, each listening through its rig's shared device" "$(systemctl --user is-active hamstack-direwolf@a hamstack-direwolf@b | sort -u)" active
  sleep 3
  (timeout 20 hamstack packet listen --rig b >/tmp/hamstack-sim-b.txt 2>&1 &)
  sleep 3
  timeout 8 hamstack packet call K0EOC --rig a </dev/null >/dev/null 2>&1
  sleep 3
  check "rig b hears rig a's call over the simulated link" grep -q "Fm K0TEST To K0EOC <SABM" /tmp/hamstack-sim-b.txt
  (timeout 20 hamstack packet listen --rig a >/tmp/hamstack-sim-a.txt 2>&1 &)
  sleep 3
  timeout 8 hamstack packet call N0CALL --rig b </dev/null >/dev/null 2>&1
  sleep 3
  check "and rig a hears rig b" grep -q "Fm K0TEST To N0CALL <SABM" /tmp/hamstack-sim-a.txt
  hamstack stop >/dev/null 2>&1
}

# Demo mode and HF modem pairs over it (hamstack demo on: two rigs on the simulated radio, wired together through the
# kernel's loopback card): for xara, Mercury and ardopcf in turn, sim-b listens, sim-a connects and sends a line, sim-b
# must receive it. xara and Mercury take VARA-style commands; ardopcf takes ARDOP's (its data frames carry a 2-byte
# length). The pairs need the VM; in a container only the refusal is checked.
sc_hfpair() {
  reset
  hamstack station add home --callsign K0TEST >/dev/null 2>&1
  hamstack pat off >/dev/null 2>&1
  if systemd-detect-virt -q -c; then
    expect_out "demo mode is refused in a container, and says why" "container cannot load kernel modules" hamstack demo on --modem xara --yes
    expect_out "and nothing was added" "Demo mode is off" hamstack demo
    return
  fi
  hamstack install hamlib mercury ardopcf xara --yes </dev/null >/tmp/hamstack-hfpair-install.log 2>&1
  eq "hamlib, Mercury, ardopcf and xara install" "$?" 0
  expect_out "demo mode wants a modem chosen, none assumed" "choose the modem" hamstack demo on --yes
  hamstack demo on --modem xara --yes </dev/null >/tmp/hamstack-demo-on.log 2>&1
  eq "demo mode turns on" "$?" 0
  expect_out "with two rigs on the loopback card's two ends" "sim-b +Simulated radio.*Loopback" hamstack rigs
  expect_out "and says it is on" "Demo mode is on: rigs sim-a \(xara\), sim-b \(xara\)" hamstack demo
  local py; py=$(mktemp -d)
  cat >"$py/hf-link.py" <<'PY'
# B listens, A connects, A sends a line on its data port, B must receive it. argv: vara|ardop A_CMD B_CMD SECONDS
import socket, sys, time, select
proto, a_cmd, b_cmd = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
def conn(p):
    s = socket.create_connection(("127.0.0.1", p), timeout=5); s.setblocking(False); return s
def send(s, line): s.sendall((line + "\r").encode())
A, B = conn(a_cmd), conn(b_cmd)
ad = bd = None
if proto == "ardop":
    ad, bd = conn(a_cmd + 1), conn(b_cmd + 1)
    for s in (A, B): send(s, "INITIALIZE")
    send(B, "MYCALL K0EOC"); send(B, "LISTEN TRUE"); send(A, "MYCALL K0TEST"); time.sleep(1); send(A, "ARQCALL K0EOC 5")
else:
    send(B, "MYCALL K0EOC"); send(B, "LISTEN ON"); send(A, "MYCALL K0TEST"); time.sleep(1); send(A, "CONNECT K0TEST K0EOC")
msg = b"hello over the simulated link"; log = {A: [], B: []}; pend = {A: "", B: ""}; got = b""; sent = False
deadline = time.time() + float(sys.argv[4])
while time.time() < deadline:
    r, _, _ = select.select([x for x in (A, B, ad, bd) if x], [], [], 1)
    for s in r:
        data = s.recv(4096)
        if s is bd: got += data; continue
        if s is ad: continue
        pend[s] += data.decode(errors="replace").replace("\n", "\r")
        *lines, pend[s] = pend[s].split("\r")  # a record cut across two reads waits for its end
        for line in lines:
            if line.strip(): print(f"{time.strftime('%H:%M:%S')} {'A' if s is A else 'B'}: {line.strip()}", flush=True); log[s].append(line.strip())
    up = lambda x: any(l.startswith("CONNECTED") for l in log[x])
    if not sent and up(A) and (proto == "ardop" or up(B)):
        if proto == "ardop": ad.sendall(len(msg).to_bytes(2, "big") + msg)
        else: ad, bd = conn(a_cmd + 1), conn(b_cmd + 1); ad.sendall(msg + b"\r\n")
        sent = True
    if msg in got:
        print("B RECEIVED:", msg.decode()); send(A, "DISCONNECT"); time.sleep(3); sys.exit(0)
print("NOT RECEIVED; B data so far:", got[:200]); sys.exit(1)
PY
  local m proto i
  for m in xara mercury ardopcf; do
    proto=vara; [ "$m" = ardopcf ] && proto=ardop
    hamstack stop >/dev/null 2>&1
    hamstack rig set sim-a modem $m >/dev/null 2>&1; hamstack rig set sim-b modem $m >/dev/null 2>&1
    hamstack start >/tmp/hamstack-hfpair-start.log 2>&1
    for i in $(seq 1 30); do ss -ltn | grep -q ':8300 ' && ss -ltn | grep -q ':8310 ' && break; sleep 1; done
    eq "both rigs run $m on the loopback card" "$(systemctl --user is-active hamstack-$m@sim-a hamstack-$m@sim-b | sort -u)" active
    expect_out "b receives what a sends, over a $m connection" "B RECEIVED: hello over the simulated link" timeout 280 python3 -I "$py/hf-link.py" $proto 8300 8310 240
  done
  rm -rf "$py"
  hamstack demo off --yes </dev/null >/tmp/hamstack-demo-off.log 2>&1
  eq "demo mode turns off" "$?" 0
  expect_no "and its rigs are gone" "sim-a|sim-b" hamstack rigs
  check "and its boot file too" test ! -e /etc/modules-load.d/hamstack-demo.conf
  hamstack stop >/dev/null 2>&1
}

# A Data2G pair with no sound card: each rig's Data2G reads the other's transmit audio through two named pipes
# (Data2G's own --audio-io), on hamlib's dummy radio. B listens, A connects and sends a line, B must receive it: the
# whole link (call, mode negotiation, data, acknowledgements) with nothing transmitted. No kernel module: it runs in
# the containers too.
sc_data2gpair() {
  reset
  hamstack install data2g hamlib --yes </dev/null >/tmp/hamstack-d2gpair-install.log 2>&1
  eq "Data2G and hamlib install" "$?" 0
  mkdir -p ~/.config/hamstack/profiles ~/sim && rm -f ~/sim/ab ~/sim/ba && mkfifo ~/sim/ab ~/sim/ba
  echo '{"id": "simradio", "name": "Simulated radio", "rig": {"model": 1}, "audio": {}, "notes": "For tests: nothing is transmitted."}' >~/.config/hamstack/profiles/simradio.json
  hamstack station add home --callsign K0TEST >/dev/null 2>&1
  hamstack pat off >/dev/null 2>&1
  hamstack rig add a --profile simradio --modem data2g >/dev/null 2>&1
  hamstack rig add b --profile simradio --modem data2g >/dev/null 2>&1
  check "a Data2G rig takes two named pipes for its sound" hamstack rig set a audio "pipe:$HOME/sim/ba,$HOME/sim/ab"
  check "and the other rig their other ends" hamstack rig set b audio "pipe:$HOME/sim/ab,$HOME/sim/ba"
  expect_out "a rig on pipes cannot switch to a modem that would take them for a sound card" "only Data2G can use" hamstack rig set a modem direwolf
  local since; since=$(date '+%Y-%m-%d %H:%M:%S')
  hamstack start >/tmp/hamstack-d2gpair-start.log 2>&1
  local i; for i in $(seq 1 30); do ss -ltn | grep -q ':8310 ' && ss -ltn | grep -q ':8300 ' && break; sleep 1; done
  eq "both Data2Gs run, on the pipes" "$(systemctl --user is-active hamstack-data2g@a hamstack-data2g@b | sort -u)" active
  expect_out "Data2G is given the pipes" "audio: in $HOME/sim/ba, out $HOME/sim/ab" journalctl --user -u hamstack-data2g@a -q --no-pager --since "$since"
  local py; py=$(mktemp -d)
  cat >"$py/d2g-link.py" <<'PY'
# Two Data2G modems on one machine: B listens, A connects, A sends a line, B must receive it.
import socket, sys, time, select
a_cmd, b_cmd = int(sys.argv[1]), int(sys.argv[2])
def conn(p):
    s = socket.create_connection(("127.0.0.1", p), timeout=5); s.setblocking(False); return s
def send(s, line): s.sendall((line + "\r").encode())
A, B = conn(a_cmd), conn(b_cmd)
send(B, "MYCALL K0EOC"); send(B, "LISTEN ON")
send(A, "MYCALL K0TEST"); time.sleep(1); send(A, "CONNECT K0TEST K0EOC")
log = {A: [], B: []}; pend = {A: "", B: ""}; names = {A: "A", B: "B"}
deadline = time.time() + float(sys.argv[3]); ad = bd = None; got = b""
while time.time() < deadline:
    socks = [A, B] + [x for x in (ad, bd) if x]
    r, _, _ = select.select(socks, [], [], 1)
    for s in r:
        data = s.recv(4096)
        if s is bd: got += data; continue
        if s is ad: continue
        pend[s] += data.decode(errors="replace").replace("\n", "\r")
        *lines, pend[s] = pend[s].split("\r")  # a record cut across two reads waits for its end
        for line in lines:
            if line.strip(): print(f"{time.strftime('%H:%M:%S')} {names[s]}: {line.strip()}", flush=True); log[s].append(line.strip())
    up = lambda x: any(l.startswith("CONNECTED") for l in log[x])
    if up(A) and up(B) and ad is None:
        ad, bd = conn(a_cmd + 1), conn(b_cmd + 1); ad.sendall(b"hello over the simulated link\r\n")
    if b"hello over the simulated link" in got:
        print("B RECEIVED:", got.decode(errors="replace").strip()); send(A, "DISCONNECT"); time.sleep(3); sys.exit(0)
print("NOT RECEIVED; B data so far:", got[:200]); sys.exit(1)
PY
  expect_out "b receives what a sends, over a Data2G connection" "B RECEIVED: hello over the simulated link" timeout 150 python3 -I "$py/d2g-link.py" 8300 8310 120; rm -rf "$py"
  hamstack stop >/dev/null 2>&1
}

# Moving an account's station into a system install (setup --system --move).
sc_system_move() {
  need_programs; reset
  hamstack setup winlink --components rigctld,mercury,pat --radio dummy --callsign K0TEST --ui off --yes --skip-groups --skip-install </dev/null >/tmp/hamstack-move-own.log 2>&1
  eq "this account has a station" "$?" 0
  [ -s "$HOME/.config/hamstack/github-token" ] && sudo install -D -m 0600 "$HOME/.config/hamstack/github-token" /var/lib/hamstack/.config/hamstack/github-token
  hamstack setup --system --move --yes </dev/null >/tmp/hamstack-move.log 2>&1
  eq "the move exits 0" "$?" 0
  fails "this account's services are gone" bash -c "ls $HOME/.config/systemd/user/hamstack-*.service"
  check "this account's settings stay" test -e "$HOME/.config/hamstack/config.json"
  local u i; u=$(id -u hamstack)
  for i in $(seq 1 30); do sudo runuser -u hamstack -- env XDG_RUNTIME_DIR=/run/user/$u systemctl --user is-active -q hamstack-rigctld@dummy.service && break; sleep 1; done
  eq "rig control runs as hamstack" "$(sudo runuser -u hamstack -- env XDG_RUNTIME_DIR=/run/user/$u systemctl --user is-active hamstack-rigctld@dummy.service)" active
  expect_out "the station came along, its Pat config path rewritten" "/var/lib/hamstack/.config/hamstack/pat/k0test.json" sudo cat /var/lib/hamstack/.config/hamstack/config.json
  expect_out "Pat's config is private and the account's" "^600 hamstack$" sudo stat -c '%a %U' /var/lib/hamstack/.config/hamstack/pat/k0test.json
  hamstack uninstall --system --remove-data --yes </dev/null >/tmp/hamstack-move-un.log 2>&1
  fails "and the system install comes out again" id hamstack
}

# One program out and back: hamstack remove takes out what it installed for a program (here flamp's packages) and
# nothing else; uninstall with a program name refuses rather than removing hamstack; reinstall puts it back. xara's
# rebuild with registered speeds is checked as a plan (building it takes many minutes).
sc_removeapp() {
  reset
  if ! command -v apt-get >/dev/null && ! command -v dnf >/dev/null; then echo "SKIP: remove (flamp is in Debian and Fedora; not packaged here)"; return; fi
  has_flamp() { dpkg -s flamp >/dev/null 2>&1 || rpm -q flamp >/dev/null 2>&1; }
  rm -f "$HOME/.local/bin/flamp" # a source build left by another scenario: this one is about the package
  if has_flamp; then sudo apt-get remove -y -qq flamp >/dev/null 2>&1 || sudo dnf remove -y -q flamp >/dev/null 2>&1; fi
  hamstack install flamp --yes </dev/null >/tmp/hamstack-removeapp-install.log 2>&1
  check "flamp installs" has_flamp
  expect_out "uninstall with a program name refuses and names remove" "hamstack remove flamp" hamstack uninstall --yes flamp
  check "and hamstack is still there" hamstack version
  hamstack reinstall flamp --yes </dev/null >/tmp/hamstack-removeapp-reinstall1.log 2>&1
  eq "reinstalling an installed program exits 0" "$?" 0
  check "and it is still installed, as a package" has_flamp
  expect_no "a package is installed again, not built from source" "Build flamp from source|cmake|make install" cat /tmp/hamstack-removeapp-reinstall1.log
  expect_out "remove shows its plan first" "packages hamstack added for flamp" hamstack remove flamp --dry-run
  check "the dry run changes nothing" has_flamp
  hamstack remove flamp --yes </dev/null >/tmp/hamstack-removeapp-remove.log 2>&1
  eq "remove exits 0" "$?" 0
  fails "flamp is gone" has_flamp
  check "hamstack itself still runs" hamstack version
  expect_out "a second remove has nothing on record" "no record of installing flamp" hamstack remove flamp --yes
  hamstack reinstall flamp --yes </dev/null >/tmp/hamstack-removeapp-reinstall.log 2>&1
  check "reinstall puts it back" has_flamp
  hamstack remove flamp --yes </dev/null >/dev/null 2>&1
  expect_out "a xara rebuild with registered speeds builds that feature" "cargo build .*--features registered" hamstack reinstall xara --registered --dry-run
}

# ---------------------------------------------------------------------------------------------------------

ALL="install setup multirig sites migrate direwolf doctor groups linger patsync gps ax25 network relay apps tui modemswitch txguard sudo"

run_scenario() {
  local name="$1" fn="sc_${1//-/_}" p0=$PASS f0=$FAILS t0=$SECONDS
  if ! declare -F "$fn" >/dev/null; then echo "FAIL: no scenario named $name"; FAILS=$((FAILS + 1)); return; fi
  echo "=== $name"
  "$fn"
  echo "SCENARIO $name pass=$((PASS - p0)) fail=$((FAILS - f0)) seconds=$((SECONDS - t0))"
}

main() {
  local list=("$@")
  [ ${#list[@]} -eq 0 ] && read -ra list <<<"$ALL"
  for s in "${list[@]}"; do run_scenario "$s"; done
  echo "TOTAL pass=$PASS fail=$FAILS"
  [ "$FAILS" -eq 0 ]
}
main "$@"

