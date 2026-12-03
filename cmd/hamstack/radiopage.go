package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ATCUSA/hamstack/internal/audio"
	"github.com/ATCUSA/hamstack/internal/config"
	"github.com/ATCUSA/hamstack/internal/netinfo"
	"github.com/ATCUSA/hamstack/internal/patcfg"
	"github.com/ATCUSA/hamstack/internal/safetext"
	"github.com/ATCUSA/hamstack/internal/svc"
	"github.com/ATCUSA/hamstack/internal/tui"
	"github.com/ATCUSA/hamstack/internal/units"
	"github.com/ATCUSA/hamstack/internal/usbdev"
	"github.com/ATCUSA/hamstack/internal/versions"
	"github.com/ATCUSA/hamstack/internal/web"
)

// rxTarget is the receive level (band noise, RMS) a data modem works well with: room above it for strong stations.
const rxTarget = -25.0

// RadioPage gathers everything about one rig for its page.
func (webBackend) RadioPage(id string) (web.RadioPage, error) {
	cfg := loadCfg()
	if len(cfg.Rigs) == 0 {
		return web.RadioPage{}, fmt.Errorf("no radio is set up yet (Settings, Rigs, or: hamstack setup)")
	}
	if id == "" {
		id = cfg.Rigs[0].ID
	}
	rig, prof, err := findRig(cfg, id)
	if err != nil {
		return web.RadioPage{}, err
	}
	p := web.RadioPage{ID: rig.ID, Name: orDash(rig.Name), Model: prof.Name}
	if rig.Name == "" {
		p.Name = rig.ID
	}
	for _, r := range cfg.Rigs {
		p.Rigs = append(p.Rigs, web.RadioRef{ID: r.ID, Name: r.Name, Off: r.Off})
	}
	p.Modems = radioModems(cfg, rig)
	for _, m := range config.HFModemKinds {
		if rig.NoCAT || slices.Contains(rig.HFModems(), m) || !config.IsHFModem(rig.Modem) {
			continue
		}
		if _, err := versions.Which(m); err == nil {
			p.Add = append(p.Add, m)
		}
	}
	snap, _ := scanDevices()
	dev := resolveAudio(rig, prof, snap)
	p.Sound = web.RadioSound{Card: cardOf(dev), Device: dev, Shared: rig.SharedAudio, Choices: soundChoices(snap)}
	switch {
	case prof.Audio.Null: // the "No radio" profile: nothing to choose, its modems use no sound card
		p.Sound.Choices = nil
		p.Sound.Note = "this radio model (" + prof.Name + ") uses no sound card: choose the real radio model in Settings, Rigs to use one"
	case dev == "":
		p.Sound.Note = "no sound card found for this radio: choose the radio's sound card below (a radio interface is usually the USB one)"
	case rig.SharedAudio:
		p.Sound.Device = audio.SharedDevice(rig.ID) + " (listening, shared) and " + dev + " (transmitting)"
	}
	p.Pat = radioPat(cfg)
	p.Ports = radioPorts(cfg, rig)
	p.Heard = radioHeard(rig)
	p.Setup = radioSetupRef(rig)
	p.Settings, p.Expert = radioSettings(cfg, rig), cfg.Web != nil && cfg.Web.Expert
	return p, nil
}

func radioModems(cfg config.Config, rig config.Rig) []web.RadioModem {
	var out []web.RadioModem
	kinds := rig.HFModems()
	if rig.Modem != "" && !slices.Contains(kinds, rig.Modem) {
		kinds = append([]string{rig.Modem}, kinds...) // direwolf
	}
	for _, k := range kinds {
		s := units.Service{Kind: k, Rig: rig.ID}
		m := web.RadioModem{Kind: k, Unit: s.Name(), What: serviceWhat(s), State: "standby"}
		if k == rig.Modem {
			m.State = webState(svc.Status(s.Unit()))
			m.Running = m.State == "running"
		} else {
			m.Note = "switch to it to use it: " + orDash(rig.Modem) + " stops"
		}
		switch k {
		case config.Mercury:
			if mercuryUIInstalled() { // Mercury's UI port is not a web page: its own program, in the browser
				m.Link, m.LinkLabel = "/apps/mercury-ui", "Open Mercury UI"
			} else { // recommended with Mercury: its waterfall and link state
				m.Link, m.LinkLabel = "/updates#Programs", "Install Mercury UI (its screen)"
			}
		case config.Data2G:
			if cfg.Data2GPageOn() {
				_, _, _, w := config.Data2GPorts(rig)
				m.Link, m.LinkLabel = ":"+strconv.Itoa(w), "Open web UI"
				if cfg.Data2GRelayed() {
					m.Link = "https::" + strconv.Itoa(config.Data2GPagePort(rig)) // served by the dashboard, over HTTPS
				}
			}
			m.Password = "none"
			if f, err := data2gSettingsFile(rig.ID); err == nil && hasData2GPassword(f) {
				m.Password = "set"
			}
		case config.Xara:
			switch {
			case !rig.XaraScreenOn():
				m.ScreenOff = true
			case m.Running:
				m.Link, m.LinkLabel = "/xara/"+rig.ID+"/", "Open screen"
			default:
				m.Note = strings.TrimPrefix(m.Note+"; its screen shows here while it runs", "; ")
			}
		case config.Ardopcf:
			switch {
			case !ardopScreenOn(rig):
				m.ScreenOff = true
			case m.Running:
				m.Link, m.LinkLabel = "/ardop/"+rig.ID+"/", "Open screen"
			default:
				m.Note = strings.TrimPrefix(m.Note+"; its screen shows here while it runs", "; ")
			}
		}
		if !m.Running && m.Link != "" && !strings.HasPrefix(m.Link, "/") {
			m.Link = "" // a modem's own web UI is only there while it runs
		}
		out = append(out, m)
	}
	return out
}

func radioPat(cfg config.Config) web.RadioPat {
	st, ok := cfg.ActiveStation()
	if !ok || !cfg.PatEnabled() {
		return web.RadioPat{Off: true}
	}
	p := web.RadioPat{Station: st.Callsign}
	changes, err := patcfg.Plan(st.PatConfig, patWiring(cfg))
	if err != nil {
		p.Note = "Pat's config could not be read: " + err.Error()
		return p
	}
	for _, c := range changes {
		p.Changes = append(p.Changes, web.AppChange{Path: c.Path, Old: c.Old, New: c.New, WasSet: c.WasSet})
	}
	return p
}

func radioPorts(cfg config.Config, rig config.Rig) []web.RadioPort {
	held := enforcedPorts(cfg)
	var out []web.RadioPort
	for _, row := range networkRows(cfg, netinfo.Listeners("/")) {
		if !strings.HasSuffix(row.Service, "@"+rig.ID) {
			continue
		}
		out = append(out, web.RadioPort{What: row.What, Port: row.Port, Access: effectiveReach(row.Open, row.Scope, held[row.Port]), Open: row.Open, Note: row.Note})
	}
	return out
}

// RadioLevel measures the rig's receive audio: through the shared card while a modem runs (it keeps running), or
// from the card itself when nothing holds it.
func (webBackend) RadioLevel(id string) (web.RadioLevel, error) {
	cfg := loadCfg()
	rig, prof, err := findRig(cfg, id)
	if err != nil {
		return web.RadioLevel{}, err
	}
	snap, _ := scanDevices()
	dev := resolveAudio(rig, prof, snap)
	if dev == "" {
		return web.RadioLevel{}, fmt.Errorf("no sound card found for this radio")
	}
	l, err := measureCard(rig, dev)
	if err != nil {
		// A sound server that has the card (a modem or program listening through PipeWire) keeps ALSA out: ask it.
		if node := pipeWireSource(cardOf(dev)); node != "" {
			alsaErr := err
			if l, err = audio.MeasurePipeWire(node, 3); err != nil { // both failed: keep ALSA's advice, it says what to do
				err = fmt.Errorf("%w (and through PipeWire: %v)", alsaErr, err)
			}
		}
	}
	if err != nil {
		return web.RadioLevel{}, err
	}
	advice := l.Advice(rxTarget)
	return web.RadioLevel{RMS: l.RMS, Peak: l.Peak, Clipped: l.Clipped, Target: rxTarget, Advice: advice, Good: advice == "good for a data modem"}, nil
}

// measureCard measures the receive audio of a rig's card through ALSA.
func measureCard(rig config.Rig, dev string) (audio.Level, error) {
	device, env := dev, ""
	if rig.SharedAudio {
		var err error
		if device, env, err = sharedAudio(rig, dev); err != nil {
			return audio.Level{}, err
		}
	} else if h := audio.Holders("hw:CARD=" + cardOf(dev) + ",DEV=0"); len(h) > 0 {
		return audio.Level{}, fmt.Errorf("the sound card is in use by %s: turn on shared listening (Sound, above) to measure while the modem runs", strings.Join(h, ", "))
	}
	return audio.Measure(device, env, 3)
}

// pipeWireSource is PipeWire's name for the input of the card with this ALSA id, "" when it offers none.
func pipeWireSource(card string) string {
	index, err := strconv.Atoi(audio.CardIndex(card))
	if err != nil {
		return ""
	}
	b, err := pipeWire.dump()
	if err != nil {
		return ""
	}
	pc, err := audio.PipeWireCard(b, index)
	if err != nil {
		return ""
	}
	return pc.SourceName
}

// radioSettings are a rig's switches for its page, from the same list Settings and the terminal interface use, and
// the dashboard's Tune button, which only matters for a radio.
func radioSettings(cfg config.Config, rig config.Rig) []web.RadioSetting {
	out := []web.RadioSetting{}
	prefix := "rig:" + rig.ID + ":"
	for _, s := range withDefaults(cfg, rigSettings(cfg)) {
		if !strings.HasPrefix(s.Key, prefix) {
			continue
		}
		out = append(out, web.RadioSetting{Key: s.Key, Label: strings.TrimPrefix(s.Label, rigLabel(rig)+": "), Value: s.Value, Hint: s.Hint,
			Level: s.Level, Default: s.Default, Changed: s.Changed})
	}
	if cfg.Web != nil && !rig.NoCAT {
		tune := web.RadioSetting{Key: "rig-tune", Label: "Tune button", Value: map[bool]string{true: "on", false: "off"}[cfg.Web.RigTune], Level: tui.SettingAdvanced,
			Hint: "the Tune button on the Radio card makes the radio transmit a carrier for a few seconds at low power (any radio here); turning it on needs Expert mode"}
		if d, ok := cfg.SettingDefaultFor("rig-tune"); ok {
			tune.Default, tune.Changed = d.Default, !d.IsDefault(cfg)
		}
		out = append(out, tune)
	}
	return out
}

// soundChoices are this computer's sound cards, named as people know them: the USB product name when there is one
// ("USB Audio CODEC"), else the card's own description.
func soundChoices(snap usbdev.Snapshot) []web.SoundChoice {
	var out []web.SoundChoice
	for _, id := range audio.Cards() {
		label := audio.CardName(id)
		for _, s := range snap.Sounds {
			if s.ID == id && s.Product != "" {
				label = s.Product + " (USB)"
			}
		}
		if label == "" {
			label = id
		}
		out = append(out, web.SoundChoice{ID: id, Label: safetext.Line(label)})
	}
	return out
}
