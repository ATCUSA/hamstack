# Testing

    task check          # what CI runs: gofmt, vet, unit tests (race detector), build, script and privacy checks
    task incus-test     # the real-systemd scenarios in containers (below)

    go test ./...                              # unit tests, a few seconds

    scripts/incus-test.sh                      # the real thing: Debian and Fedora under real systemd
    scripts/incus-test.sh --distro arch        # also: arch (debian, fedora, arch)
    scripts/incus-test.sh --only multirig,sites,direwolf
    scripts/incus-test.sh --fresh              # start from brand new instances
    scripts/incus-test.sh --cleanup            # delete the test instances

`incus-test.sh` needs [incus](https://linuxcontainers.org/incus/). It builds hamstack, creates one
system container per distribution (named `hamstack-test-<distro>`, and it never touches any other
instance), and runs `scripts/incus-scenarios.sh` inside each as an unprivileged user with `sudo`, the way a
real user would. The distributions run in parallel, each with a full log, and you get a summary.

The scenarios (about 190 assertions per distribution) cover: installing the programs; the guided setup;
several rigs at once (their own ports, stopping, disabling, removing); sites and switching between them;
migrating a config and units from the single-radio versions; Direwolf with a CAT radio and with a Digirig
that is not plugged in; doctor (including the old-hamlib check); the group and linger handling across a
new login and a restarted service manager; `pat sync`; a GPS (simulated receiver, a real gpsd); packet listen and call against a real Direwolf; the kernel AX.25 stack (only where the kernel has it: run it in a VM); a reboot (services must come back by themselves);
and the interface driven through tmux. The first run downloads images and builds Mercury, so it takes
several minutes; later runs reuse the instances and take about six.

## Pop!_OS 26.04 (COSMIC) in a VM

Containers have no desktop session, so COSMIC, whole-desktop sharing and a desktop's first run are tested in a VM:

    scripts/popos-vm.sh up        # build it once (OpenTofu makes the VM, Ansible makes it Pop!_OS), snapshot "clean"
    scripts/popos-vm.sh reset     # back to the clean snapshot, in seconds: before or after every test
    scripts/popos-vm.sh push      # put ./bin/hamstack into it
    scripts/popos-vm.sh ssh       # a shell as tester (or: ssh CMD)
    scripts/popos-vm.sh screen    # its desktop, through incus console
    scripts/popos-vm.sh clone 2   # another VM from the clean snapshot (copy-on-write)
    scripts/popos-vm.sh destroy   # remove it, its snapshots and clones
    scripts/incus-test.sh --distro popos --only nopat,tui   # the container scenarios, in the VM

It needs incus, OpenTofu and Ansible (`mise install` gets the last two at the versions in `mise.toml`). The VM is Ubuntu 26.04 (Pop!_OS's base) made Pop!_OS by `scripts/popos-vm/playbook.yml`: Pop's repositories,
verified against their signing key and pinned as Pop!_OS pins them, then `pop-desktop` and COSMIC without recommended
packages, logged in to COSMIC at boot as the test account. Nothing is built from source in it; the tests install
what they test, and `reset` takes them away. It is not an install from the Pop!_OS ISO (that installer cannot be
scripted), and it has no radio or sound card. It uses incus's plain Ubuntu image: incus 7.5.1 reboots its cloud VM
images in a loop (fixed upstream in lxc/incus PR #4087). `incus-test.sh --cleanup` leaves it alone, and `--fresh`
restores its clean snapshot instead of deleting it. It does not sleep (an idle desktop would suspend it off the network).

### A simulated radio link

`scripts/incus-test.sh --distro popos --only simradio` tests a modem pair with no radio and nothing transmitted. Two
rigs use hamlib's dummy radio for rig control and the kernel's ALSA loopback card (`snd-aloop`) for sound, rig `a` on
`plughw:CARD=Loopback,DEV=0` and rig `b` on `DEV=1`: what one plays, the other hears. Direwolf on each, with shared
listening on as it is by default; each calls the other with `hamstack packet call` and the other's
`hamstack packet listen` must show the call. It needs a kernel of its own, so it runs in the VM; in a container it is
skipped. The audio path is perfect (no noise or fading), so it shows the wiring works, not how a modem copes with a
real band.

`scripts/incus-test.sh --only data2gpair` (containers and the VM) does the same for Data2G without any sound card:
Data2G can read and write its audio through two named pipes (its `--audio-io pipe:IN,OUT`), so rig `a` is set to
`pipe:~/sim/ba,~/sim/ab` and rig `b` to the same pipes the other way round (`hamstack rig set RIG audio pipe:IN,OUT`,
Data2G rigs only). Rig `b` listens as K0EOC over its VARA-style command port (the one Pat uses), rig `a` connects
and sends a line on its data port, and `b` must receive it: the call, mode negotiation, data and acknowledgements.
It needs no kernel module, so it runs on Debian, Fedora and Arch as well. ardopcf and Mercury pairs are next.
