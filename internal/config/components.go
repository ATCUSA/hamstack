package config

import (
	"fmt"
	"slices"
	"strings"
)

// The kinds of service hamstack runs.
const (
	RigCtld  = "rigctld"  // rig control (hamlib): one per rig
	Mercury  = "mercury"  // HF modem: one per rig that uses it
	Direwolf = "direwolf" // VHF/UHF packet soundcard TNC: one per rig that uses it
	Data2G   = "data2g"   // HF data modem (Pat drives it through VARA's interface; on the air it needs Data2G at both ends), an alternative to Mercury: one per rig that uses it
	Ardopcf  = "ardopcf"  // ARDOP HF modem (the name of its catalog entry): Pat connects to it as its ARDOP TNC. One per rig that uses it
	Xara     = "xara"     // VARA-compatible HF modem (Pat drives it through VARA's interface, and it connects to VARA HF stations): one per rig that uses it
	Pat      = "pat"      // Winlink client: one, shared by all rigs
	GPSD     = "gpsd"     // GPS daemon: one, shared by every program that wants a position
)

// Ports. Each rig gets its own so several can run at once: rig control counts up from 4532, and a
// rig's Mercury modem uses a block of ten from 8300 (ARQ control, data, broadcast and web UI are
// derived from it, see MercuryPorts).
const (
	RigPortBase = 4532
	ArqPortBase = 8300
	ArqPortStep = 10
)

// Rig is one physical radio and how it is wired up. A rig is identified by its own name, not by
// the model, so two radios of the same model are two rigs.
type Rig struct {
	ID       string   `json:"id"` // short name used on the command line and in unit names
	Name     string   `json:"name,omitempty"`
	Profile  string   `json:"profile"`              // radio model: hamlib model, baud, USB ids
	CAT      string   `json:"cat,omitempty"`        // exact CAT device (a /dev/serial/by-id path); empty = find it via the profile
	CATID    string   `json:"cat_id,omitempty"`     // USB identity (vid:pid:serial) of the CAT device
	Baud     int      `json:"baud,omitempty"`       // CAT serial speed; 0 = the radio profile's own
	Audio    string   `json:"audio,omitempty"`      // ALSA card id of its sound card
	AudioUSB string   `json:"audio_usb,omitempty"`  // USB identity of the sound card, to find it again if card numbers change
	Modem    string   `json:"modem,omitempty"`      // "", "mercury", "data2g", "ardopcf" or "xara" (HF), or "direwolf" (VHF/UHF packet)
	Alt      []string `json:"alt_modems,omitempty"` // other HF modems set up for this rig, not running: SwitchModem makes one the modem
	// ArdopGUI runs ardopcf with its own web page (spectrum, waterfall, levels) on ArdopGUIPort, shown through the
	// dashboard. The page has no password, listens on every interface and has buttons that make ardopcf send audio, so
	// it is only ever started while hamstack's firewall holds that port to this computer. Unset (the default) means on
	// whenever the firewall does; false turns it off; true asks for it, and says so when the firewall is missing.
	ArdopGUI *bool `json:"ardop_gui,omitempty"`
	// XaraGUI runs xara with its own web page (waterfall, link state) on XaraGUIPort, view-only and on localhost,
	// shown through the dashboard. xara's option to key the radio from that page is never given.
	XaraGUI *bool `json:"xara_gui,omitempty"` // unset: on
	// XaraRegistered starts xara with --registered: the faster speeds of a registered copy of VARA, which its authors
	// say are for someone who holds a VARA licence. Off unless the owner turns it on.
	XaraRegistered bool `json:"xara_registered,omitempty"`
	// XaraMonitor starts xara with --monitor: besides being the rig's modem, it reports the VARA HF links it hears
	// between other stations (who calls whom, link state), shown on the dashboard's Radios page.
	XaraMonitor *bool `json:"xara_monitor,omitempty"` // unset: off (the owner's default since 2026-11-26)
	// RadioAutoTX lets the radio settings check also fix transmit-side settings that are outside their range (RPORT
	// GAIN, say) by itself. Receive-side ones (AGC OFF) always are. Off by default (Advanced).
	RadioAutoTX bool `json:"radio_auto_tx,omitempty"`
	// RadioProfiles are the owner's choices of radio settings profile per program ("wsjtx": "yaesu-ftdx10/ft8", or
	// "none" for no check): a program not listed gets its recommended one (radiosetup.Recommended).
	RadioProfiles map[string]string `json:"radio_profiles,omitempty"`
	// SharedAudio gives the rig's modems a shared view of its sound card (ALSA dsnoop and dmix, set up by hamstack for
	// its own services only) instead of each opening the card alone. Off keeps the direct device.
	SharedAudio bool       `json:"shared_audio,omitempty"`
	NoCAT       bool       `json:"no_cat,omitempty"`   // the radio has no CAT control (its profile has no hamlib model): no rigctld
	Bands       []string   `json:"bands,omitempty"`    // hf, vhf, uhf
	RigPort     int        `json:"rig_port"`           // its rigctld port
	ArqPort     int        `json:"arq_port,omitempty"` // base of its Mercury ports
	Off         bool       `json:"off,omitempty"`      // kept in the config but not run (not at this site, or unplugged)
	Packet      PacketOpts `json:"packet,omitzero"`    // Direwolf's settings for this rig; zero values mean Direwolf's own defaults
}

// PacketOpts are the settings of a rig's Direwolf that people change. Zero means "leave it to Direwolf's default",
// so a rig that never touched them gets exactly the configuration it always had.
type PacketOpts struct {
	Baud     int    `json:"baud,omitempty"`     // modem speed: 300 (HF), 1200 (VHF packet and APRS, the default), 2400, 4800, 9600
	Call     string `json:"call,omitempty"`     // the callsign (with SSID) to use instead of the station's
	TxDelay  int    `json:"txdelay,omitempty"`  // key-up delay in 10 ms units (Direwolf's default is 30)
	TxTail   int    `json:"txtail,omitempty"`   // hold-after delay in 10 ms units (default 10)
	Persist  int    `json:"persist,omitempty"`  // CSMA persistence 0-255 (default 63)
	SlotTime int    `json:"slottime,omitempty"` // CSMA slot time in 10 ms units (default 10)
	Digipeat bool   `json:"digipeat,omitempty"` // repeat other stations' WIDEn-N packets (a transmitting service: see the notice)
}

// Bauds are the modem speeds hamstack offers.
var Bauds = []int{300, 1200, 2400, 4800, 9600}

// Validate checks the values.
func (o PacketOpts) Validate() error {
	if o.Baud != 0 {
		ok := false
		for _, b := range Bauds {
			ok = ok || b == o.Baud
		}
		if !ok {
			return fmt.Errorf("modem speed %d is not one of %v", o.Baud, Bauds)
		}
	}
	if o.Call != "" && !ValidCallsign(o.Call) {
		return fmt.Errorf("%q does not look like a callsign (with an optional -SSID)", o.Call)
	}
	for name, v := range map[string]int{"txdelay": o.TxDelay, "txtail": o.TxTail, "persist": o.Persist, "slottime": o.SlotTime} {
		if v < 0 || v > 255 {
			return fmt.Errorf("%s %d is out of range (0-255)", name, v)
		}
	}
	return nil
}

// ModemBaud is the speed to run: 1200 unless set.
func (o PacketOpts) ModemBaud() int {
	if o.Baud == 0 {
		return 1200
	}
	return o.Baud
}

var validBands = []string{"hf", "vhf", "uhf"}

// NormalizeBands lower-cases, de-duplicates and validates a band list.
func NormalizeBands(in []string) ([]string, error) {
	var out []string
	for _, b := range in {
		b = strings.ToLower(strings.TrimSpace(b))
		if b == "" {
			continue
		}
		if !slices.Contains(validBands, b) {
			return nil, fmt.Errorf("unknown band %q (hf, vhf, uhf)", b)
		}
		if !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	return out, nil
}

// MercuryPorts returns the ports of a rig's Mercury modem, all derived from ArqPort so they never
// collide between rigs: ARQ control, ARQ data, broadcast and the web UI.
func MercuryPorts(r Rig) (arq, data, broadcast, ui int) {
	n := (r.ArqPort - ArqPortBase) / ArqPortStep
	return r.ArqPort, r.ArqPort + 1, 8100 + n, 10000 + n
}

// Data2GWebPortBase is Data2G's own default web UI port; a rig's is this plus its index.
const Data2GWebPortBase = 8400

// Data2GPorts returns the ports of a rig's Data2G modem, derived from ArqPort like Mercury's so the two
// are interchangeable on a rig and rigs never collide: the VARA-style command port (Pat connects here;
// the data port is the next one), the KISS port and the web UI.
func Data2GPorts(r Rig) (command, data, kiss, web int) {
	n := (r.ArqPort - ArqPortBase) / ArqPortStep
	return r.ArqPort, r.ArqPort + 1, 8100 + n, Data2GWebPortBase + n
}

// XaraPorts returns the ports of a rig's xara modem, derived from ArqPort like Mercury's so the VARA-style modems
// are interchangeable on a rig: the command port Pat connects to, and the data port (xara always uses the next one).
func XaraPorts(r Rig) (command, data int) { return r.ArqPort, r.ArqPort + 1 }

// On is a three-state setting's value: unset means def.
func On(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// Set is a three-state setting set to v.
func Set(v bool) *bool { return &v }

// XaraScreenOn says whether xara runs its view-only page for the dashboard (on unless turned off).
func (r Rig) XaraScreenOn() bool { return On(r.XaraGUI, true) }

// XaraMonitorOn says whether xara reports the links it hears (off unless turned on).
func (r Rig) XaraMonitorOn() bool { return On(r.XaraMonitor, false) }

// ArdopScreenAsked says whether ardopcf's page was turned on (explicit) or left to the default (on where the firewall
// holds its port), and off when turned off.
func (r Rig) ArdopScreenAsked() (on, explicit bool) {
	if r.ArdopGUI == nil {
		return true, false
	}
	return *r.ArdopGUI, true
}

// XaraGUIPort is the port of xara's own web page, in the rig's block (after ardopcf's).
func XaraGUIPort(r Rig) int { return r.ArqPort + 7 }

// HFModemKinds are the HF modems, in the order they are offered.
var HFModemKinds = []string{Mercury, Data2G, Ardopcf, Xara}

// Data2GPagePort is where the dashboard serves a rig's Data2G page (HTTPS, behind its login) when it relays it: the
// page's own port plus 1000, so rigs never collide (9400 and up; nothing else of hamstack's is there).
func Data2GPagePort(r Rig) int {
	_, _, _, web := Data2GPorts(r)
	return web + 1000
}

// Data2GRelayed reports whether Data2G's web page is served through the dashboard: it is on, and the dashboard runs.
// Data2G then listens on this computer only, whatever its network setting says. Without the dashboard it keeps the
// network setting it always had.
//
// It is on by default (owner's decision 2026-11-26: safe features are on), so a new install with the dashboard has
// Data2G's page there; "hamstack config set data2g-page off" turns it off. The older "ui" switch turns it on too.
func (c Config) Data2GRelayed() bool { return c.RunsWeb() && (c.UI || On(c.Data2GPage, true)) }

// Data2GPageOn says whether Data2G runs its web front end: served through the dashboard, or on the network with "ui".
func (c Config) Data2GPageOn() bool { return c.UI || c.Data2GRelayed() }

// IsHFModem reports whether a modem kind is an HF modem: it holds the rig's sound card and is keyed through rigctld.
func IsHFModem(m string) bool { return slices.Contains(HFModemKinds, m) }

// IsVARAModem reports whether a modem speaks the VARA-style interface Pat's "varahf" connection uses.
func IsVARAModem(m string) bool { return m == Mercury || m == Data2G || m == Xara }

// ModemChoice is a modem a rig can be set to run, for the pickers in the dashboard and the terminal interface.
type ModemChoice struct {
	Value    string // "" is rig control only
	Label    string
	NeedsCAT bool // keyed through rigctld, so only for a radio with CAT control
}

// ModemChoices are every modem a rig can run, in the order pickers show them. Both interfaces take their list from
// here: a picker missing a modem shows a rig running it as running the first choice, and saving it then stops it.
var ModemChoices = []ModemChoice{
	{Value: "", Label: "Control only (no modem)"},
	{Value: Xara, Label: "xara (VARA-compatible HF)", NeedsCAT: true},
	{Value: Ardopcf, Label: "ardopcf (ARDOP HF)", NeedsCAT: true},
	{Value: Mercury, Label: "Mercury (HF)", NeedsCAT: true},
	{Value: Data2G, Label: "Data2G (HF)", NeedsCAT: true},
	{Value: Direwolf, Label: "Direwolf (VHF/UHF packet)"},
}

// ModemChoicesFor are the modems a radio can run: without CAT control, none keyed through rigctld.
func ModemChoicesFor(noCAT bool) []ModemChoice {
	var out []ModemChoice
	for _, c := range ModemChoices {
		if !noCAT || !c.NeedsCAT {
			out = append(out, c)
		}
	}
	return out
}

// IsModem reports whether a kind is a rig's modem service (an HF modem, or Direwolf for packet).
func IsModem(m string) bool { return IsHFModem(m) || m == Direwolf }

// ArdopPorts returns the ports of a rig's ardopcf, derived from ArqPort like Mercury's so rigs never collide:
// the TCP command port Pat's ARDOP connection uses, and the data port (ardopcf always uses the next one). A rig
// that also has a VARA-style modem gives ardopcf the middle of its block, so Pat can point at both at once; a rig
// with ardopcf alone keeps the ports it always had.
func ArdopPorts(r Rig) (command, data int) {
	if r.hasVARAModem() {
		return r.ArqPort + 4, r.ArqPort + 5
	}
	return r.ArqPort, r.ArqPort + 1
}

// ArdopGUIPort is the port of ardopcf's own web page (spectrum, waterfall, levels), in the rig's block.
func ArdopGUIPort(r Rig) int {
	_, data := ArdopPorts(r)
	return data + 1
}

// HFModems are the HF modems set up for the rig: the one it runs first, then the ones it can switch to.
func (r Rig) HFModems() []string {
	var out []string
	if IsHFModem(r.Modem) {
		out = append(out, r.Modem)
	}
	for _, m := range r.Alt {
		if IsHFModem(m) && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

func (r Rig) hasVARAModem() bool {
	m := r.HFModems()
	return slices.Contains(m, Ardopcf) && slices.ContainsFunc(m, IsVARAModem)
}

// SetAltModems sets the HF modems the rig can switch to (the running one is left out).
func (r *Rig) SetAltModems(list []string) error {
	var out []string
	for _, m := range list {
		m = strings.ToLower(strings.TrimSpace(m))
		switch {
		case m == "" || m == "none":
			continue
		case !IsHFModem(m):
			return fmt.Errorf("%q cannot be switched to: only the HF modems %s can", m, strings.Join(HFModemKinds, ", "))
		case r.NoCAT:
			return fmt.Errorf("%s is keyed through rigctld, and this radio has no CAT control", m)
		case m != r.Modem && !slices.Contains(out, m):
			out = append(out, m)
		}
	}
	r.Alt = out
	return nil
}

// PipeAudioFor refuses a modem other than Data2G on a rig whose sound is two named pipes (Data2G's own way of testing
// without a sound card): another modem would be handed the pipe string as its sound card and fail to start.
func (r Rig) PipeAudioFor(modem string) error {
	if strings.HasPrefix(r.Audio, "pipe:") && modem != Data2G {
		return fmt.Errorf("rig %s's sound is two named pipes, which only Data2G can use: give it a sound card first (hamstack rig set %s audio CARD)", r.ID, r.ID)
	}
	return nil
}

// SwitchModem makes another of the rig's HF modems the one it runs; the one it ran becomes an alternative.
func (r *Rig) SwitchModem(to string) error {
	to = strings.ToLower(to)
	if to == r.Modem {
		return nil
	}
	if !slices.Contains(r.Alt, to) {
		return fmt.Errorf("rig %s has no %s set up to switch to (its modems: %s)", r.ID, to, strings.Join(r.HFModems(), ", "))
	}
	if err := r.PipeAudioFor(to); err != nil {
		return err
	}
	alt := []string{}
	if IsHFModem(r.Modem) {
		alt = append(alt, r.Modem)
	}
	for _, m := range r.Alt {
		if m != to && m != r.Modem {
			alt = append(alt, m)
		}
	}
	r.Modem, r.Alt = to, alt
	return nil
}

// DirewolfPorts returns the AGW and KISS ports of a rig's Direwolf, derived like Mercury's so rigs never
// collide. The first rig gets Direwolf's own defaults, 8000 and 8001.
func DirewolfPorts(r Rig) (agw, kiss int) {
	n := (r.ArqPort - ArqPortBase) / ArqPortStep
	return 8000 + 2*n, 8001 + 2*n
}

// ActiveRigs are the rigs that are not switched off.
func (c Config) ActiveRigs() []Rig {
	var out []Rig
	for _, r := range c.Rigs {
		if !r.Off {
			out = append(out, r)
		}
	}
	return out
}

// RigByID finds a rig (including a switched-off one).
func (c *Config) RigByID(id string) (*Rig, bool) {
	for i := range c.Rigs {
		if c.Rigs[i].ID == id {
			return &c.Rigs[i], true
		}
	}
	return nil, false
}

// PatEnabled reports whether Pat is part of the setup.
// PatEnabled says whether Pat is part of the setup: once a station (a callsign) exists, unless turned off. Pat is
// Winlink, which needs a licence: a computer with no station runs everything else without it.
func (c Config) PatEnabled() bool { return !c.NoPat && len(c.Stations) > 0 }

// PatRelayed says whether the dashboard serves Pat's page behind its login (and Pat listens on this computer only).
func (c Config) PatRelayed() bool { return c.RunsWeb() && c.PatEnabled() && On(c.PatPage, true) }

// PatPagePort is where the dashboard serves Pat's page, for Pat on port: 1000 above it (8081 -> 9081), clear of the
// Data2G pages (9400 and up).
func PatPagePort(port int) int { return port + 1000 }

// PatAccess is who Pat's own web server lets in for a station: this computer only while the dashboard serves its
// page, otherwise the station's access (or the network setting that overrides it).
func (c Config) PatAccess(st Station) string {
	if c.PatRelayed() {
		return AccessLocal
	}
	return c.NetworkAccess("pat", st.EffectiveAccess())
}

// Has reports whether a kind of service is part of the setup.
func (c Config) Has(kind string) bool {
	switch kind {
	case Pat:
		return c.PatEnabled()
	case GPSD:
		return c.RunsGPSD()
	case RigCtld:
		for _, r := range c.ActiveRigs() {
			if !r.NoCAT {
				return true
			}
		}
	case Mercury, Data2G, Ardopcf, Xara, Direwolf:
		for _, r := range c.ActiveRigs() {
			if r.Modem == kind {
				return true
			}
		}
	}
	return false
}

// Components lists the kinds of service in use, in start order.
func (c Config) Components() []string {
	var out []string
	for _, k := range []string{RigCtld, Mercury, Data2G, Ardopcf, Xara, Direwolf, Pat} {
		if c.Has(k) {
			out = append(out, k)
		}
	}
	return out
}

// NeedsRadio reports whether any rig is in use.
func (c Config) NeedsRadio() bool { return len(c.ActiveRigs()) > 0 }

// NeedsStation reports whether the setup needs a callsign (Pat, or a modem that identifies itself).
func (c Config) NeedsStation() bool {
	return c.Has(Pat) || c.Has(Mercury) || c.Has(Data2G) || c.Has(Ardopcf) || c.Has(Xara) || c.Has(Direwolf)
}

// PatPacketRig is the rig Pat's packet (AX.25) connections use: the first active rig with Direwolf. Pat
// has a single AX.25 setting, so with several Direwolf rigs this one is wired to Pat.
func (c Config) PatPacketRig() (Rig, bool) {
	for _, r := range c.ActiveRigs() {
		if r.Modem == Direwolf {
			return r, true
		}
	}
	return Rig{}, false
}

// PatHFRig is the rig Pat's VARA HF connection uses: the first active rig with a VARA-style modem (Mercury, Data2G
// or xara, which speak the same interface; ardopcf is Pat's ARDOP connection, not this one). Pat has a single HF modem setting, so with several HF rigs this
// one is wired to Pat.
func (c Config) PatHFRig() (Rig, bool) {
	for _, r := range c.ActiveRigs() {
		if IsVARAModem(r.Modem) {
			return r, true
		}
	}
	// A rig running ardopcf now that can switch to a VARA-style modem: Pat's VARA connection points at that one,
	// so it is ready when the switch is made.
	for _, r := range c.ActiveRigs() {
		for _, m := range r.Alt {
			if IsVARAModem(m) && !r.NoCAT {
				return r, true
			}
		}
	}
	return Rig{}, false
}

// AddRig validates and adds a rig, giving it free ports if it has none.
func (c *Config) AddRig(r Rig) error {
	if !ValidID(r.ID) {
		return fmt.Errorf("rig id %q must be lowercase letters, digits, - or _", r.ID)
	}
	if r.Profile == "" {
		return fmt.Errorf("rig %s needs a radio profile (see: hamstack profiles)", r.ID)
	}
	switch r.Modem {
	case "", Direwolf:
	case Mercury, Data2G, Ardopcf, Xara:
		if r.NoCAT {
			return fmt.Errorf("%s is keyed through rigctld, and this radio has no CAT control: use direwolf, or a radio with CAT", r.Modem)
		}
	default:
		return fmt.Errorf("unknown modem %q (mercury, data2g, ardopcf, xara, direwolf, or none)", r.Modem)
	}
	var err error
	if r.Bands, err = NormalizeBands(r.Bands); err != nil {
		return err
	}
	for _, o := range c.Rigs {
		if o.ID == r.ID {
			return fmt.Errorf("a rig named %q already exists", r.ID)
		}
	}
	if r.RigPort == 0 {
		r.RigPort = c.nextRigPort()
	}
	if r.ArqPort == 0 {
		r.ArqPort = c.nextArqPort()
	}
	// A new rig listens through the shared view of its sound card, so a monitor or a level check can listen while its
	// modem runs (owner's decision 2026-11-26: safe features are on by default). Rigs that exist keep what they have.
	r.SharedAudio = true
	c.Rigs = append(c.Rigs, r)
	return nil
}

func (c Config) nextRigPort() int {
	used := map[int]bool{}
	for _, r := range c.Rigs {
		used[r.RigPort] = true
	}
	p := RigPortBase
	for used[p] {
		p++
	}
	return p
}

func (c Config) nextArqPort() int {
	used := map[int]bool{}
	for _, r := range c.Rigs {
		used[r.ArqPort] = true
	}
	p := ArqPortBase
	for used[p] {
		p += ArqPortStep
	}
	return p
}

// RemoveRig deletes a rig from the config.
func (c *Config) RemoveRig(id string) error {
	for i, r := range c.Rigs {
		if r.ID == id {
			c.Rigs = append(c.Rigs[:i], c.Rigs[i+1:]...)
			c.forgetRig(id)
			return nil
		}
	}
	return fmt.Errorf("no rig %q (see: hamstack rigs)", id)
}

// migrate upgrades a config written before rigs existed: one radio profile plus a component list
// becomes one rig and a Pat on/off switch. It reports whether anything changed.
func (c *Config) migrate() bool {
	if c.LegacyProfile == "" && len(c.Chosen) == 0 {
		return false
	}
	chosen := func(k string) bool { return len(c.Chosen) == 0 || slices.Contains(c.Chosen, k) }
	if len(c.Rigs) == 0 && c.LegacyProfile != "" && (chosen(RigCtld) || chosen(Mercury)) {
		r := Rig{ID: c.LegacyProfile, Profile: c.LegacyProfile, RigPort: RigPortBase, ArqPort: ArqPortBase}
		if !ValidID(r.ID) {
			r.ID = "main"
		}
		if chosen(Mercury) {
			r.Modem = Mercury
		}
		c.Rigs = []Rig{r}
	}
	c.NoPat = !chosen(Pat)
	c.LegacyProfile, c.Chosen = "", nil
	return true
}

// RigByIDValue is RigByID returning a copy.
func (c Config) RigByIDValue(id string) (Rig, bool) {
	for _, r := range c.Rigs {
		if r.ID == id {
			return r, true
		}
	}
	return Rig{}, false
}

// onOff reads an on/off value as the settings accept it.
func onOff(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "true", "yes", "1":
		return true, nil
	case "off", "false", "no", "0":
		return false, nil
	}
	return false, fmt.Errorf("%q is not on or off", v)
}

// AppSetupOn says whether hamstack sets up a radio program by itself when it starts (see Config.AppSetup).
func (c Config) AppSetupOn(app string) bool {
	return On(c.AppSetup, true) && !slices.Contains(c.AppSetupOff, app)
}

// SetAppSetup turns the automatic setup of one program off (after its setup was undone) or back on.
func (c *Config) SetAppSetup(app string, on bool) {
	c.AppSetupOff = slices.DeleteFunc(c.AppSetupOff, func(a string) bool { return a == app })
	if !on {
		c.AppSetupOff = append(c.AppSetupOff, app)
	}
}
