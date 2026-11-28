package main

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"
)

// Configuration page (admin/configure.php) framework. Each section lives in
// its own configure_<id>.go and registers a builder (what to show) and an
// applier (what the posted form changes).

// cfgControl is one form element. Kind: text, password, select, radio,
// toggle (Pi-Star toggle-round-flat checkbox: posts "ON", or "OFF" when
// unchecked), hidden, static (plain text), button (Text label, Attrs["action"]).
type cfgControl struct {
	Kind    string            `json:"kind"`
	Name    string            `json:"name,omitempty"`
	Value   string            `json:"value,omitempty"`
	Text    string            `json:"text,omitempty"`
	Options []linkOption      `json:"options,omitempty"`
	Attrs   map[string]string `json:"attrs,omitempty"`
}

// cfgTooltip is the classic <a class="tooltip">Label<span><b>Title</b>Body</span></a>;
// line breaks in Body are rendered as <br />.
type cfgTooltip struct {
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
}

type cfgCell struct {
	Header   bool         `json:"header,omitempty"` // <th>
	Colspan  int          `json:"colspan,omitempty"`
	Align    string       `json:"align,omitempty"`
	Style    string       `json:"style,omitempty"`
	Label    string       `json:"label,omitempty"`
	Tooltip  *cfgTooltip  `json:"tooltip,omitempty"`
	Controls []cfgControl `json:"controls,omitempty"`
}

type cfgRow struct {
	ID    string    `json:"id,omitempty"`
	Cells []cfgCell `json:"cells"`
}

type cfgSection struct {
	ID    string   `json:"id"`
	Title string   `json:"title"` // <h2>
	Rows  []cfgRow `json:"rows"`
	// Apply shows the section's "Apply Changes" button after the table.
	Apply bool `json:"apply"`
	// Form "config" (default) or a separate form such as "adminPassForm".
	Form string `json:"form,omitempty"`
}

// cfgContext gives builders and appliers the current state.
type cfgContext struct {
	St  configState
	Now time.Time
}

func (c *cfgContext) get(file, section, key string) string {
	return unquote(c.St.get(file, section, key))
}
func (c *cfgContext) has(file string) bool { return c.St.has(file) }
func (c *cfgContext) marker(name string) (string, bool) {
	m := c.St.System.Markers[name]
	if m == nil {
		return "", false
	}
	return *m, true
}

// cfgForm holds the posted values by control name.
type cfgForm map[string]string

func (f cfgForm) has(name string) bool { _, ok := f[name]; return ok }

// cfgPlan accumulates what Apply changes.
type cfgPlan struct {
	ctx    *cfgContext
	change configChange
}

func (p *cfgPlan) set(file, section, key, value string) {
	if p.change.Changes == nil {
		p.change.Changes = map[string]map[string]map[string]*string{}
	}
	if p.change.Changes[file] == nil {
		p.change.Changes[file] = map[string]map[string]*string{}
	}
	if p.change.Changes[file][section] == nil {
		p.change.Changes[file][section] = map[string]*string{}
	}
	p.change.Changes[file][section][key] = &value
}

func (p *cfgPlan) del(file, section, key string) {
	p.set(file, section, key, "")
	p.change.Changes[file][section][key] = nil
}

// value returns the planned value if any, else the stored one.
func (p *cfgPlan) value(file, section, key string) string {
	if v, ok := p.change.Changes[file][section][key]; ok {
		if v == nil {
			return ""
		}
		return unquote(*v)
	}
	return p.ctx.get(file, section, key)
}

func (p *cfgPlan) system(op string, value any) {
	if p.change.System == nil {
		p.change.System = map[string]any{}
	}
	p.change.System[op] = value
}

// modemSet stages a change of the active controller marker's INI (the
// [BrandMeister]/[TGIF] passwords) as system op "modem_ini"; nil removes the
// key. Sections merge their changes into one operation.
func (p *cfgPlan) modemSet(section, key string, value *string) {
	ops, _ := p.change.System["modem_ini"].(map[string]map[string]*string)
	if ops == nil {
		ops = map[string]map[string]*string{}
	}
	if ops[section] == nil {
		ops[section] = map[string]*string{}
	}
	ops[section][key] = value
	p.system("modem_ini", ops)
}

// cfgError is shown to the operator; the whole Apply is refused.
type cfgError string

func (e cfgError) Error() string { return string(e) }

type cfgSectionImpl struct {
	ID    string
	Order int
	// Build returns nil when the classic page hides the section.
	Build func(c *cfgContext) *cfgSection
	// Apply reads only the controls Build rendered (absent names are left alone).
	Apply func(c *cfgContext, form cfgForm, p *cfgPlan) error
	// EveryWrite stages classic every-save changes that an Apply which writes
	// radio configuration anyway makes in full, defaults for missing keys
	// included (planCfgApply rule 3). It runs whether or not the section is
	// shown, with the state the form's mode switches leave, and must decide
	// itself whether its files are in use; files that do not exist are never
	// created.
	EveryWrite func(c *cfgContext, p *cfgPlan)
	// Reveal stages the keys that decide which of the section's rows the page
	// shows for a posted form, as the mode switches do for whole sections
	// (CFG-01): the DMR Master decides the Hotspot Security rows (issue #32).
	// It runs on the state the mode switches leave, must decide itself whether
	// its section is shown, and stages nothing for a value it does not accept.
	Reveal func(c *cfgContext, form cfgForm, p *cfgPlan)
}

var cfgSections []cfgSectionImpl

func registerCfgSection(s cfgSectionImpl) {
	cfgSections = append(cfgSections, s)
	sort.SliceStable(cfgSections, func(i, j int) bool { return cfgSections[i].Order < cfgSections[j].Order })
}

// The classic Apply stops and restarts every radio service; the helper skips
// units that are not installed. Gateways first, controllers last.
var cfgRadioUnits = []string{
	"dmrgateway.service", "ysfgateway.service", "ysf2dmr.service", "ysf2nxdn.service", "ysf2p25.service",
	"dgidgateway.service", "ysfparrot.service", "p25gateway.service", "p25parrot.service", "nxdngateway.service",
	"nxdnparrot.service", "nxdn2dmr.service", "m17gateway.service", "dmr2ysf.service", "dmr2nxdn.service",
	"dapnetgateway.service", "aprsgateway.service", "mobilegps.service", "ircddbgateway.service",
	"timeserver.service", "gospot-remote.service", "gospot-watchdog.service",
	"mmdvmhost.service", "dstarrepeater.service",
}

// System operations that touch no radio configuration: the classic password
// and Auto AP PSK forms restart nothing.
var cfgQuietOps = map[string]bool{"password": true, "autoap_psk": true}

type cfgPage struct {
	CSRF     string       `json:"csrf"`
	Revision string       `json:"revision"`
	Sections []cfgSection `json:"sections"`
	// Pending: forms whose Apply writes something although untouched.
	Pending []string `json:"pending,omitempty"`
}

func buildCfgPage(c *cfgContext) []cfgSection {
	var out []cfgSection
	for _, s := range cfgSections {
		if sec := s.Build(c); sec != nil {
			out = append(out, *sec)
		}
	}
	return out
}

// cfgEffective is c as the mode switches in form would leave it (CFG-01):
// the MMDVMHost Configuration toggles stage Enable/Enabled keys, and those
// keys decide which sections the page shows. Only those keys are overlaid;
// a form the general applier refuses leaves the sections as they are. Then each section's
// Reveal overlays the keys that decide its own rows (issue #32: the DMR
// Master and the Hotspot Security rows), so the page and the appliers show
// and read the rows of the posted choice before anything is saved.
func cfgEffective(c *cfgContext, form cfgForm) *cfgContext {
	p := &cfgPlan{ctx: c}
	eff := c
	if applyCtl(c, form, p) == nil {
		eff = cfgOverlay(c, p.change.Changes, func(key string) bool { return key == "Enable" || key == "Enabled" })
	}
	r := &cfgPlan{ctx: eff}
	for _, s := range cfgSections {
		if s.Reveal != nil {
			s.Reveal(eff, form, r)
		}
	}
	return cfgOverlay(eff, r.change.Changes, func(string) bool { return true })
}

// cfgOverlay is c with the planned changes to keys that keep accepts applied
// to the files that exist; c itself when nothing differs.
func cfgOverlay(c *cfgContext, changes map[string]map[string]map[string]*string, keep func(key string) bool) *cfgContext {
	files := map[string]map[string]map[string]string{}
	maps.Copy(files, c.St.Files)
	cloned := map[string]bool{} // files copied before the first change
	for file, sections := range changes {
		for section, keys := range sections {
			for key, v := range keys {
				if !keep(key) || files[file] == nil {
					continue
				}
				cur, present := files[file][section][key]
				if (v == nil && !present) || (v != nil && present && cur == *v) {
					continue
				}
				if !cloned[file] {
					files[file], cloned[file] = cloneINI(files[file]), true
				}
				if files[file][section] == nil {
					files[file][section] = map[string]string{}
				}
				if v == nil {
					delete(files[file][section], key)
				} else {
					files[file][section][key] = *v
				}
			}
		}
	}
	if len(cloned) == 0 {
		return c
	}
	st := c.St
	st.Files = files
	return &cfgContext{St: st, Now: c.Now}
}

func cloneINI(in map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(in))
	for section, keys := range in {
		out[section] = maps.Clone(keys)
	}
	return out
}

// runCfgAppliers runs the applier of every section the form shows. With
// CFG-01 that is decided by the form's own mode switches (cfgEffective), so
// switching a mode on and filling in its section is one Apply. The general
// applier, which stages the switches, still sees the stored state.
//
// vis is the form whose mode switches decide visibility: the posted form, also
// when planCfgApply runs the same sections on the displayed values.
func runCfgAppliers(c *cfgContext, revision string, form, vis cfgForm) (*cfgPlan, error) {
	p := &cfgPlan{ctx: c}
	p.change.Revision = revision
	eff := cfgEffective(c, vis)
	for _, s := range cfgSections {
		if s.Build(eff) == nil || s.Apply == nil {
			continue
		}
		ctx := eff
		if s.ID == "general" {
			ctx = c
		}
		if err := s.Apply(ctx, form, p); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// cfgDisplayed is the value every named control shows on the page (the first
// control wins, as in Configure.svelte).
func cfgDisplayed(c *cfgContext) map[string]string {
	return cfgDisplayedIn(buildCfgPage(c))
}

func cfgDisplayedIn(page []cfgSection) map[string]string {
	out := map[string]string{}
	for _, s := range page {
		for _, row := range s.Rows {
			for _, cell := range row.Cells {
				for _, ctl := range cell.Controls {
					switch ctl.Kind {
					case "static", "button", "link":
						continue
					}
					if _, seen := out[ctl.Name]; ctl.Name != "" && !seen {
						out[ctl.Name] = ctl.Value
					}
				}
			}
		}
	}
	return out
}

// planCfgRaw is what the appliers stage for form, minus anything already
// stored, with the restart decision; section tests exercise it directly.
func planCfgRaw(c *cfgContext, revision string, form cfgForm) (configChange, error) {
	p, err := runCfgAppliers(c, revision, form, form)
	if err != nil {
		return configChange{}, err
	}
	dropStored(c, &p.change)
	finishCfgPlan(&p.change)
	if err := cfgRadioStart(c, &p.change); err != nil {
		return configChange{}, err
	}
	return p.change, nil
}

// planCfgApply returns the helper request for a posted form. Only what the
// operator's edits cause is kept: a change the same form would also plan with
// every field left as displayed (classic defaults and normalisation the
// appliers stage on any save) is dropped, as is anything already stored, so
// an untouched form writes and restarts nothing.
func planCfgApply(c *cfgContext, revision string, form cfgForm) (configChange, error) {
	p, err := runCfgAppliers(c, revision, form, form)
	if err != nil {
		return configChange{}, err
	}
	// The base run shows the same sections as the posted form (CFG-01), with
	// every field as displayed: the stored page for what it shows (the mode
	// switches included, so a switched mode stays an edit), the preview for
	// the fields a switched-on mode revealed.
	shown, revealed := cfgDisplayed(c), cfgDisplayedIn(buildCfgPage(cfgEffective(c, form)))
	baseForm := cfgForm{}
	for k, v := range form {
		if d, ok := shown[k]; ok {
			v = d
		} else if d, ok := revealed[k]; ok {
			v = d
		}
		baseForm[k] = v
	}
	base, err := runCfgAppliers(c, revision, baseForm, form)
	if err != nil {
		base = &cfgPlan{ctx: c}
	}
	dropStored(c, &p.change)
	staged := map[string]map[string]map[string]*string{}
	for file, sections := range p.change.Changes {
		staged[file] = map[string]map[string]*string{}
		for section, keys := range sections {
			staged[file][section] = maps.Clone(keys)
		}
	}
	same := func(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for file, sections := range p.change.Changes {
		for section, keys := range sections {
			for key, v := range keys {
				if bv, staged := base.change.Changes[file][section][key]; staged && same(v, bv) {
					delete(keys, key)
				}
			}
			if len(keys) == 0 {
				delete(sections, section)
			}
		}
		if len(sections) == 0 {
			delete(p.change.Changes, file)
		}
	}
	// A file the edit changes also gets the classic changes to keys it
	// already has (migrations such as dropping YSFGateway's old [aprs.fi]),
	// so it is never left half-migrated; defaults for missing keys are still
	// not added.
	for file := range p.change.Changes {
		for section, keys := range staged[file] {
			for key, v := range keys {
				if _, present := c.St.Files[file][section][key]; !present {
					continue
				}
				if p.change.Changes[file][section] == nil {
					p.change.Changes[file][section] = map[string]*string{}
				}
				p.change.Changes[file][section][key] = v
			}
		}
	}
	// Without any controller marker the page shows MMDVMHost as "not set,
	// default" (l.4022); Apply then creates the marker, as the reference does
	// on every Apply, although the untouched form plans it too (issue #28).
	noMarker := !ctlHasMarker(c, "mmdvmhost") && !ctlHasMarker(c, "dstarrepeater")
	for op, v := range p.change.System {
		if op == "controller" && noMarker {
			continue
		}
		if bv, staged := base.change.System[op]; staged && reflect.DeepEqual(v, bv) {
			delete(p.change.System, op)
		}
	}
	// An Apply that writes radio configuration restarts every radio service
	// anyway, so it also completes the files the classic page completes on
	// every save (the YSFGateway migration, file logging of the programs
	// GoSpot reads), missing keys included. An untouched form still writes
	// nothing.
	if len(p.change.Changes) > 0 {
		eff := cfgEffective(c, form)
		for _, s := range cfgSections {
			if s.EveryWrite != nil {
				s.EveryWrite(eff, p)
			}
		}
		dropStored(c, &p.change)
	}
	finishCfgPlan(&p.change)
	if err := cfgRadioStart(c, &p.change); err != nil {
		return configChange{}, err
	}
	return p.change, nil
}

// cfgMMDVMModes are the [<mode>] sections whose Enable=1 makes MMDVMHost
// open the modem.
var cfgMMDVMModes = []string{"D-Star", "DMR", "System Fusion", "P25", "NXDN", "M17", "POCSAG", "FM", "AX.25"}

// cfgRadioAfter is the radio as an Apply leaves it: the controller, the
// Radio/Modem Type of its marker and the MMDVMHost modes that are on.
func cfgRadioAfter(c *cfgContext, ch *configChange) (controller, hardware string, modes []string) {
	switch {
	case ch.System["controller"] != nil:
		controller, _ = ch.System["controller"].(string)
	case ctlHasMarker(c, "mmdvmhost"):
		controller = "mmdvmhost"
	case ctlHasMarker(c, "dstarrepeater"):
		controller = "dstarrepeater"
	}
	hardware = ctlModemHardware(c)
	if m, ok := ch.System["modem"].(map[string]string); ok {
		if hw, ok := m["Hardware"]; ok {
			hardware = hw
		}
	}
	if !c.has(ctlMM) {
		return controller, hardware, nil
	}
	for _, mode := range cfgMMDVMModes {
		v := c.get(ctlMM, mode, "Enable")
		if planned, ok := ch.Changes[ctlMM][mode]["Enable"]; ok {
			v = ""
			if planned != nil {
				v = unquote(*planned)
			}
		}
		if v == "1" {
			modes = append(modes, mode)
		}
	}
	return controller, hardware, modes
}

// cfgRadioStart checks an Apply that restarts the radio (issue #30).
// MMDVMHost with a mode on needs a Radio/Modem Type: its handler writes
// [Modem] Protocol and UARTPort, without which MMDVMHost aborts at start, so
// such an Apply is refused (on a board with a controller marker, where the
// page shows the Radio/Modem Type row). One that leaves MMDVMHost able to run also asks
// the helper to enable its unit and the watchdog: the classic image started
// both at boot, GoSpot installs them disabled.
func cfgRadioStart(c *cfgContext, ch *configChange) error {
	if ch.Restart == nil {
		return nil
	}
	controller, hardware, modes := cfgRadioAfter(c, ch)
	if controller != "mmdvmhost" || len(modes) == 0 {
		return nil
	}
	// Without any controller marker the page cannot show Radio/Modem Type;
	// that Apply creates the marker (issue #28) and the next one needs the modem.
	noMarker := !ctlHasMarker(c, "mmdvmhost") && !ctlHasMarker(c, "dstarrepeater")
	if hardware == "" && !noMarker {
		return ctlErr("Radio/Modem Type: choose your modem first (General Configuration). MMDVMHost cannot start "+
			"with %s on and no Radio/Modem Type; nothing was changed.", strings.Join(modes, ", "))
	}
	if hardware != "" {
		ch.Enable = []string{modemUnit, watchdogUnit}
	}
	return nil
}

// dropStored removes changes that match the files already.
func dropStored(c *cfgContext, ch *configChange) {
	for file, sections := range ch.Changes {
		for section, keys := range sections {
			for key, v := range keys {
				stored, present := c.St.Files[file][section][key]
				if (v == nil && !present) || (v != nil && present && *v == stored) {
					delete(keys, key)
				}
			}
			if len(keys) == 0 {
				delete(sections, section)
			}
		}
		if len(sections) == 0 {
			delete(ch.Changes, file)
		}
	}
}

// finishCfgPlan normalises empty maps and decides the restart: any file
// change or a system operation other than the quiet ones restarts the radio.
func finishCfgPlan(ch *configChange) {
	if len(ch.Changes) == 0 {
		ch.Changes = nil
	}
	if len(ch.System) == 0 {
		ch.System = nil
	}
	restart := len(ch.Changes) > 0
	for op := range ch.System {
		restart = restart || !cfgQuietOps[op]
	}
	ch.Restart = nil
	if restart {
		ch.Restart = append([]string{}, cfgRadioUnits...)
	}
}

func serveConfigure(w http.ResponseWriter, r *http.Request, run configHelperFunc) {
	state, err := readConfigState(r.Context(), run)
	if err != nil {
		http.Error(w, "Не удалось прочитать конфигурацию", 502)
		return
	}
	c := &cfgContext{St: state, Now: time.Now()}
	switch r.Method {
	case http.MethodGet:
		csrf := editorToken(w, r)
		if csrf == "" {
			return
		}
		page := buildCfgPage(c)
		writeJSON(w, 200, cfgPage{CSRF: csrf, Revision: state.Revision, Sections: page, Pending: cfgPending(c, page)})
	case http.MethodPost:
		var in struct {
			Revision string  `json:"revision"`
			Form     cfgForm `json:"form"`
			// Preview: the sections this form's mode switches would show;
			// nothing is written (CFG-01).
			Preview bool `json:"preview"`
			// Plan: what this Apply would write, "was -> will be" with
			// secrets masked, or the refusal it would get; nothing is
			// written (Quick Setup, WIZ-01).
			Plan bool `json:"plan"`
		}
		if !maintenancePost(w, r, &in) {
			return
		}
		if in.Preview {
			writeJSON(w, 200, map[string]any{"revision": state.Revision, "sections": buildCfgPage(cfgEffective(c, in.Form))})
			return
		}
		req, err := planCfgApply(c, in.Revision, in.Form)
		var ce cfgError
		if errors.As(err, &ce) {
			http.Error(w, ce.Error(), 422)
			return
		} else if err != nil {
			http.Error(w, "Apply failed", 500)
			return
		}
		if in.Plan {
			writeJSON(w, 200, cfgPlanReply(c, req))
			return
		}
		if req.Changes == nil && req.System == nil {
			writeJSON(w, 200, cfgApplyReply(c, req, nil))
			return
		}
		body, _ := json.Marshal(req)
		out, err := run(r.Context(), "apply", body)
		switch {
		case errors.Is(err, errConfigStale):
			http.Error(w, "The configuration changed since this page was loaded; reload it", 409)
		case err != nil:
			var e struct{ Error string }
			_ = json.Unmarshal(out, &e)
			if e.Error == "" {
				e.Error = "Apply failed"
			}
			http.Error(w, e.Error, 422)
		default:
			if req.System["password"] != nil {
				adminPasswordChanged.Store(true)
			}
			writeJSON(w, 200, cfgApplyReply(c, req, out))
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Метод не поддерживается", 405)
	}
}

// cfgPending lists the forms whose untouched Apply still writes something
// (a board without a controller marker: Apply creates it, issue #28), so
// the page offers their Apply although nothing was edited (issue #33).
func cfgPending(c *cfgContext, page []cfgSection) []string {
	ch, err := planCfgApply(c, c.St.Revision, cfgForm(cfgConfigValues(page)))
	if err != nil || (ch.Changes == nil && ch.System == nil) {
		return nil
	}
	return []string{"config"}
}

// cfgApplyReply is the answer to an Apply (issue #33): the helper's reply
// (files changed, units restarted and enabled) plus what the page shows in
// its summary: every key changed, "was -> now" with password-like values
// masked (the profile preview's diff), and the names of the system settings
// changed (never their values).
func cfgApplyReply(c *cfgContext, req configChange, helperOut []byte) map[string]any {
	reply := map[string]any{}
	_ = json.Unmarshal(helperOut, &reply)
	reply["ok"] = true
	for _, k := range []string{"changed", "restarted"} {
		if reply[k] == nil {
			reply[k] = []string{}
		}
	}
	reply["changes"] = profileKeyChanges(c, req)
	system := []string{}
	for op := range req.System {
		system = append(system, op)
	}
	sort.Strings(system)
	reply["system"] = system
	return reply
}

// cfgPlanReply is the answer to a plan request: the changes an Apply of the
// same form would make, as its summary card lists them (secret values masked,
// system settings by name only), whether it restarts the radio and the units
// it would enable at boot. Nothing is written.
func cfgPlanReply(c *cfgContext, req configChange) map[string]any {
	system := []string{}
	for op := range req.System {
		system = append(system, op)
	}
	sort.Strings(system)
	enable := req.Enable
	if enable == nil {
		enable = []string{}
	}
	return map[string]any{"revision": c.St.Revision, "changes": profileKeyChanges(c, req), "system": system,
		"restart": len(req.Restart) > 0, "enable": enable}
}

// Helpers shared by the section files.

func tip(title, body string) *cfgTooltip { return &cfgTooltip{Title: title, Body: body} }

func th(label string, t *cfgTooltip) cfgCell { return cfgCell{Header: true, Label: label, Tooltip: t} }

func td(controls ...cfgControl) cfgCell { return cfgCell{Align: "left", Controls: controls} }

func text(name, value string, attrs map[string]string) cfgControl {
	return cfgControl{Kind: "text", Name: name, Value: value, Attrs: attrs}
}

func toggle(name string, on bool) cfgControl {
	v := "OFF"
	if on {
		v = "ON"
	}
	return cfgControl{Kind: "toggle", Name: name, Value: v}
}

func selectBox(name, value string, options []linkOption) cfgControl {
	return cfgControl{Kind: "select", Name: name, Value: value, Options: options}
}

func static(s string) cfgControl { return cfgControl{Kind: "static", Text: s} }

// cfgRevealing marks a control whose value decides which sections or rows the
// page shows: changing it asks the server for the page as the form now is
// (the preview), before anything is saved.
func cfgRevealing(ctl cfgControl) cfgControl {
	if ctl.Attrs == nil {
		ctl.Attrs = map[string]string{}
	}
	ctl.Attrs["reveal"] = "1"
	return ctl
}

// on reports whether a posted toggle is ON.
func (f cfgForm) on(name string) bool { return strings.EqualFold(f[name], "ON") }

func boolString(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
