#!/usr/bin/env bash
# A Pop!_OS 26.04 (COSMIC) test VM in incus, built repeatably and reset in seconds.
#
#   scripts/popos-vm.sh up        the VM, from the local template if there is one (a minute or two), else built
#                                 (OpenTofu makes it, Ansible makes it Pop!_OS: an hour) and published as the template
#   scripts/popos-vm.sh rebuild   build it again from Ubuntu and Pop's repository, and replace the template
#   scripts/popos-vm.sh reset     back to the clean snapshot (run before or after every test)
#   scripts/popos-vm.sh push      copy ./bin/hamstack into it (as tester's /usr/local/bin/hamstack)
#   scripts/popos-vm.sh ssh [CMD] a shell (or one command) as tester
#   scripts/popos-vm.sh clone N   a second VM from the clean snapshot (copy-on-write: fast), hamstack-test-popos-N
#   scripts/popos-vm.sh screen    the VM's desktop in a viewer (incus console)
#   scripts/popos-vm.sh destroy   remove the VM, its snapshots and clones (the template stays: up is fast again)
#
# Only instances named hamstack-test-popos* are touched. Nothing is built from source in the image: the tests install
# what they test.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
DIR="$HERE/popos-vm"
NAME=hamstack-test-popos
TEMPLATE=hamstack-popos-26.04 # a local incus image of the clean VM
STATE="${XDG_CACHE_HOME:-$HOME/.cache}/hamstack-vm"
KEY="$STATE/id_ed25519"
mkdir -p "$STATE"
[ -f "$KEY" ] || ssh-keygen -q -t ed25519 -N '' -C hamstack-test-vm -f "$KEY"

ip_of() {
  local i ip
  for i in $(seq 1 120); do
    ip=$(incus list "^$1\$" -c 4 -f csv | grep -oE '([0-9]+\.){3}[0-9]+' | head -1 || true)
    [ -n "$ip" ] && { echo "$ip"; return 0; }
    sleep 2
  done
  echo "no address for $1" >&2; return 1
}
sshopts=(-i "$KEY" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5)
wait_ssh() {
  local ip=$1 i
  for i in $(seq 1 120); do ssh "${sshopts[@]}" "tester@$ip" true 2>/dev/null && return 0; sleep 3; done
  echo "no SSH on $ip" >&2; return 1
}

# push_key authorises this computer's current key: a template or snapshot keeps the key it was made with, and the
# key is made again if the cache folder is removed.
push_key() {
  for i in $(seq 1 100); do incus exec "$NAME" -- id -u tester </dev/null >/dev/null 2>&1 && break; sleep 3; done
  incus exec "$NAME" -- install -d -m 700 -o tester -g tester /home/tester/.ssh </dev/null
  incus file push "$KEY.pub" "$NAME/home/tester/.ssh/authorized_keys" --mode 0600 --uid "$(incus exec "$NAME" -- id -u tester </dev/null)" --gid "$(incus exec "$NAME" -- id -g tester </dev/null)" </dev/null
}

case "${1:-}" in
up|rebuild)
  image=images:ubuntu/26.04
  if [ "$1" = up ] && incus image info "$TEMPLATE" >/dev/null 2>&1; then image=$TEMPLATE; fi
  # up on a VM that is already there keeps it and its clean snapshot: re-snapshotting would record whatever the tests
  # left on it as "clean". rebuild starts the VM over.
  fresh=1
  if incus info "$NAME" >/dev/null 2>&1 </dev/null; then
    if [ "$1" = rebuild ]; then incus delete --force "$NAME" </dev/null; else fresh=0; fi
  fi
  (cd "$DIR" && tofu init -input=false >/dev/null && tofu apply -input=false -auto-approve -var "name=$NAME" -var "image=$image")
  # Every incus call here reads nothing: with the script's input left open, "incus snapshot create" waits on it.
  for i in $(seq 1 100); do incus exec "$NAME" -- true </dev/null 2>/dev/null && break; sleep 3; done
  if [ "$fresh" = 0 ]; then
    incus query "/1.0/instances/$NAME/snapshots/clean" >/dev/null 2>&1 </dev/null || { echo "$NAME has no clean snapshot: $0 rebuild" >&2; exit 1; }
    incus start "$NAME" </dev/null 2>/dev/null || true
    push_key; wait_ssh "$(ip_of "$NAME")"
    echo "kept: $NAME and its clean snapshot (start over with: $0 rebuild)"
    exit 0
  fi
  if [ "$image" = "$TEMPLATE" ]; then
    push_key
    wait_ssh "$(ip_of "$NAME")"
    # Templates made before the playbook masked sleep: an idle desktop would suspend the VM off the network.
    incus exec "$NAME" -- systemctl mask sleep.target suspend.target hibernate.target hybrid-sleep.target </dev/null >/dev/null 2>&1
  else
    # The test account (no password: this key and sudo), SSH and Python for Ansible, as the container tests have.
    incus exec "$NAME" -- sh -c 'export DEBIAN_FRONTEND=noninteractive
      for i in $(seq 1 60); do getent hosts archive.ubuntu.com >/dev/null && break; sleep 2; done
      apt-get update -qq && apt-get install -y -qq openssh-server python3 sudo curl gpg >/dev/null
      id tester >/dev/null 2>&1 || useradd -m -s /bin/bash tester
      echo "tester ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/tester; chmod 440 /etc/sudoers.d/tester
      install -d -m 700 -o tester -g tester /home/tester/.ssh
      systemctl enable --now ssh >/dev/null 2>&1' </dev/null
    incus file push "$KEY.pub" "$NAME/home/tester/.ssh/authorized_keys" --mode 0600 --uid "$(incus exec "$NAME" -- id -u tester </dev/null)" --gid "$(incus exec "$NAME" -- id -g tester </dev/null)" </dev/null
    ip=$(ip_of "$NAME"); wait_ssh "$ip"
    printf 'popos ansible_host=%s ansible_user=tester ansible_python_interpreter=/usr/bin/python3 ansible_ssh_private_key_file=%s ansible_ssh_common_args="-o UserKnownHostsFile=/dev/null"\n' "$ip" "$KEY" >"$STATE/inventory"
    ANSIBLE_HOST_KEY_CHECKING=False ansible-playbook -i "$STATE/inventory" "$DIR/playbook.yml" </dev/null
  fi
  incus stop "$NAME" </dev/null
  incus snapshot delete "$NAME" clean </dev/null 2>/dev/null || true
  incus snapshot create "$NAME" clean </dev/null
  if [ "$image" != "$TEMPLATE" ]; then
    echo "publishing the template $TEMPLATE (several minutes, once)"
    incus image delete "$TEMPLATE" </dev/null 2>/dev/null || true
    incus publish "$NAME/clean" --alias "$TEMPLATE" description="Pop!_OS 26.04 COSMIC test VM (scripts/popos-vm.sh)" </dev/null
  fi
  incus start "$NAME" </dev/null
  echo "ready: $NAME (snapshot 'clean', template $TEMPLATE); reset with: $0 reset"
  ;;
reset)
  incus stop --force "$NAME" </dev/null 2>/dev/null || true
  incus snapshot restore "$NAME" clean </dev/null
  incus start "$NAME" </dev/null
  push_key
  wait_ssh "$(ip_of "$NAME")"
  echo "$NAME is back to clean"
  ;;
push)
  ip=$(ip_of "$NAME")
  scp "${sshopts[@]}" "$HERE/../bin/hamstack" "tester@$ip:/tmp/hamstack.new"
  ssh "${sshopts[@]}" "tester@$ip" 'sudo install -m 0755 /tmp/hamstack.new /usr/local/bin/hamstack && hamstack version | head -1'
  ;;
ssh)
  shift; ip=$(ip_of "$NAME")
  exec ssh "${sshopts[@]}" -t "tester@$ip" "$@"
  ;;
clone)
  n=${2:?usage: $0 clone N}
  incus copy "$NAME/clean" "$NAME-$n" </dev/null && incus start "$NAME-$n" </dev/null
  echo "$NAME-$n: $(ip_of "$NAME-$n")"
  ;;
screen)
  exec incus console "$NAME" --type=vga
  ;;
destroy)
  for c in $(incus list "^$NAME-" -c n -f csv </dev/null); do incus delete --force "$c" </dev/null; done
  (cd "$DIR" && tofu destroy -input=false -auto-approve -var "name=$NAME")
  echo "the template $TEMPLATE stays (up starts from it); remove it with: incus image delete $TEMPLATE"
  ;;
*)
  sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'; exit 2
  ;;
esac
