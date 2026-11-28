package main

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// setup: Quick Setup (WIZ-01) in a terminal, the steps of the admin page's
// #setup. Like the page it edits the Configuration page's own controls and
// posts the whole form through /manage/api/configure (preview, plan, Apply);
// the board's rules decide everything. Secrets are read without echo.

// cliSetupModes mirrors setupModes in dashboard/src/setup.ts: the mode
// switches and the essential controls of their step (TestCLISetupModesMatchPage).
var cliSetupModes = []struct {
	id, label, toggle, section string
	controls                   []string
}{
	{"dmr", "DMR", "MMDVMModeDMR", "dmr", []string{"dmrMasterHost", "dmrMasterHost1", "bmHSSecurity", "dmrGatewayNet1En", "tgifHSSecurity", "dmrColorCode"}},
	{"ysf", "YSF", "MMDVMModeFUSION", "ysf", []string{"ysfStartupHost"}},
	{"dstar", "D-Star", "MMDVMModeDSTAR", "dstar", []string{"confDefRef"}},
	{"p25", "P25", "MMDVMModeP25", "p25", []string{"p25StartupHost"}},
	{"nxdn", "NXDN", "MMDVMModeNXDN", "nxdn", []string{"nxdnStartupHost"}},
	{"m17", "M17", "MMDVMModeM17", "m17", []string{"m17StartupHost"}},
	{"pocsag", "POCSAG", "MMDVMModePOCSAG", "pocsag", []string{"pocsagServer", "pocsagCallsign", "pocsagAuthKey"}},
}

type cliSetupSession struct {
	c        *cli
	m        *cliManagement
	revision string
	sections []cfgSection
	form     map[string]string
}

var errSetupCancelled = errors.New("cancelled")

// ask prints a question with the current value and reads one line; Enter keeps it.
func (s *cliSetupSession) ask(question, current string) (string, error) {
	if current != "" {
		fmt.Fprintf(s.c.env.stderr, "%s [%s]: ", question, current)
	} else {
		fmt.Fprintf(s.c.env.stderr, "%s: ", question)
	}
	line, err := readLine(s.c.env.stdin, 1024)
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		fmt.Fprintln(s.c.env.stderr)
		return "", errSetupCancelled
	}
	if line = strings.TrimSpace(line); line == "" {
		return current, nil
	}
	return line, nil
}

func (s *cliSetupSession) control(name string) (cliControl, bool) {
	return findControl(pageControls(s.sections), name)
}

// preview asks the board for the page as the form now is (the page's preview).
func (s *cliSetupSession) preview() error {
	var pv struct {
		Sections []cfgSection `json:"sections"`
	}
	if _, err := s.m.postJSON("/manage/api/configure", map[string]any{"revision": s.revision,
		"form": postedForm(s.sections, s.form, "config"), "preview": true}, &pv); err != nil {
		return err
	}
	s.sections = pv.Sections
	for _, ctl := range pageControls(s.sections) {
		if _, ok := s.form[ctl.Name]; !ok {
			s.form[ctl.Name] = ctl.Value
		}
	}
	return nil
}

func optionLabel(ctl cliControl, v string) string {
	for _, o := range ctl.Options {
		if o.Value == v && strings.TrimSpace(o.Label) != "" {
			return strings.TrimSpace(o.Label)
		}
	}
	return v
}

// set asks for one control by its kind: a choice (value or label, "?" lists
// them), a switch, text, or a password without echo (Enter keeps it).
func (s *cliSetupSession) set(name, question string) error {
	ctl, ok := s.control(name)
	if !ok {
		return nil
	}
	if question == "" {
		question = name
	}
	switch ctl.Kind {
	case "password":
		fmt.Fprintf(s.c.env.stderr, "%s (hidden; Enter keeps it): ", question)
		v, err := s.c.env.readHidden()
		fmt.Fprintln(s.c.env.stderr)
		if err != nil {
			return ownf("cannot read the %s: %v", question, err)
		}
		if v != "" {
			s.form[name] = v
		}
	case "toggle":
		for {
			v, err := s.ask(question+" (on/off)", strings.ToLower(s.form[name]))
			if err != nil {
				return err
			}
			if t, ok := cliToggle(v); ok {
				s.form[name] = t
				break
			}
			s.c.note("  answer on or off")
		}
	case "select", "radio":
		for {
			v, err := s.ask(question+" (? lists the choices)", optionLabel(ctl, s.form[name]))
			if err != nil {
				return err
			}
			if v == "?" {
				rows := [][]string{{"VALUE", "CHOICE"}}
				for _, o := range ctl.Options {
					rows = append(rows, []string{orDash(o.Value), strings.TrimSpace(o.Label)})
				}
				for _, r := range rows {
					fmt.Fprintf(s.c.env.stderr, "  %-40s %s\n", r[0], r[1])
				}
				continue
			}
			i := slices.IndexFunc(ctl.Options, func(o linkOption) bool { return o.Value == v })
			if i < 0 {
				i = slices.IndexFunc(ctl.Options, func(o linkOption) bool { return strings.EqualFold(strings.TrimSpace(o.Label), v) })
			}
			if i < 0 {
				s.c.note("  not one of the choices (? lists them)")
				continue
			}
			s.form[name] = ctl.Options[i].Value
			break
		}
	default:
		v, err := s.ask(question, s.form[name])
		if err != nil {
			return err
		}
		s.form[name] = v
	}
	if ctl.Reveal {
		return s.preview()
	}
	return nil
}

var setupCallRe = regexp.MustCompile(`^[A-Za-z0-9]{1,7}$`)

func cliSetup(c *cli, args []string) error {
	a := newArgs()
	yes := a.flag("--yes")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 0, 0, "setup [--yes]"); err != nil {
		return err
	}
	if !c.env.stdinTTY {
		return usagef("gospot setup asks its questions in a terminal; in scripts use gospot config set")
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var status setupStatus
	if err := m.getJSON("/manage/api/setup", &status); err != nil {
		return err
	}
	var page cfgPage
	if err := m.getJSON("/manage/api/configure", &page); err != nil {
		return err
	}
	s := &cliSetupSession{c: c, m: m, revision: page.Revision, sections: page.Sections, form: map[string]string{}}
	for _, ctl := range pageControls(page.Sections) {
		s.form[ctl.Name] = ctl.Value
	}
	say := func(format string, a ...any) { fmt.Fprintf(c.env.stderr, format+"\n", a...) }
	if status.Configured {
		say("GoSpot Quick Setup. The board is set up already; Enter keeps every current value.")
	} else {
		say("GoSpot Quick Setup. Enter keeps the value in brackets; Ctrl-D cancels without writing.")
	}

	// 1. Station.
	say("\n1. Station")
	call := s.form["confCallsign"]
	if slices.Contains(status.FactoryCallsigns, strings.ToUpper(call)) {
		call = ""
	}
	for done := false; !done; {
		v, err := s.ask("Node callsign", call)
		if err != nil {
			return err
		}
		switch {
		case !setupCallRe.MatchString(v):
			c.note("  use up to 7 letters and digits, without suffix")
		case slices.Contains(status.FactoryCallsigns, strings.ToUpper(v)):
			c.note("  %s is the factory callsign: enter your own", strings.ToUpper(v))
		default:
			s.form["confCallsign"], done = v, true
		}
	}
	dmrID := s.form["dmrId"]
	for {
		v, err := s.ask("CCS7/DMR ID (DMR, YSF, P25)", dmrID)
		if err != nil {
			return err
		}
		if v != "" && (!setupIDRe.MatchString(v) || len(v) > 9) {
			c.note("  use up to 9 digits")
			continue
		}
		dmrID = v
		if v != "" {
			var id struct {
				Name  string `json:"name"`
				Found bool   `json:"found"`
			}
			if s.m.getJSON("/manage/api/setup/radioid?id="+v, &id) == nil && id.Found {
				say("  RadioID: %s", id.Name)
			}
		}
		break
	}
	if err := s.set("systemTimezone", "System time zone"); err != nil {
		return err
	}

	// 2. Modem.
	if _, ok := s.control("confHardware"); ok {
		say("\n2. Modem")
		for {
			if err := s.set("confHardware", "Radio/Modem Type"); err != nil {
				return err
			}
			if s.form["confHardware"] != "" {
				break
			}
			c.note("  choose your modem: MMDVMHost cannot start with a mode on until it is set")
		}
	}

	// 3. Frequency.
	say("\n3. Frequency")
	if err := s.set("trxMode", "Simplex or duplex"); err != nil {
		return err
	}
	for _, n := range [][2]string{{"confFREQ", "Radio frequency (MHz)"}, {"confFREQrx", "RX frequency (MHz)"}, {"confFREQtx", "TX frequency (MHz)"}} {
		if err := s.set(n[0], n[1]); err != nil {
			return err
		}
	}

	// 4. Modes and their essentials.
	say("\n4. Modes")
	var shown, on []string
	for _, md := range cliSetupModes {
		if _, ok := s.control(md.toggle); ok {
			shown = append(shown, md.id)
			if s.form[md.toggle] == "ON" {
				on = append(on, md.id)
			}
		}
	}
	if len(shown) > 0 {
		for {
			v, err := s.ask("Modes, comma separated ("+strings.Join(shown, ", ")+"; - for none)", strings.Join(on, ","))
			if err != nil {
				return err
			}
			want := []string{}
			if v != "-" {
				for _, x := range strings.Split(strings.ToLower(v), ",") {
					if x = strings.TrimSpace(x); x != "" {
						want = append(want, x)
					}
				}
			}
			bad := ""
			for _, x := range want {
				if !slices.Contains(shown, x) {
					bad = x
				}
			}
			if bad != "" {
				c.note("  %s is not one of %s", bad, strings.Join(shown, ", "))
				continue
			}
			for _, md := range cliSetupModes {
				if slices.Contains(shown, md.id) {
					s.form[md.toggle] = map[bool]string{true: "ON", false: "OFF"}[slices.Contains(want, md.id)]
				}
			}
			on = want
			break
		}
		if err := s.preview(); err != nil {
			return err
		}
	}
	if _, ok := s.control("dmrId"); ok && dmrID != "" {
		s.form["dmrId"] = dmrID
	}
	for _, md := range cliSetupModes {
		if !slices.Contains(on, md.id) {
			continue
		}
		if !slices.ContainsFunc(s.sections, func(sec cfgSection) bool { return sec.ID == md.section }) {
			say("\n%s: no configuration file for it on this board; set it later in Configuration.", md.label)
			continue
		}
		say("\n%s", md.label)
		for _, name := range md.controls {
			if err := s.set(name, name); err != nil {
				return err
			}
		}
	}

	// 5. The admin password (required while it is the factory one).
	password := ""
	say("\n5. Security")
	change := status.FactoryPassword
	if change {
		say("This board still uses the factory password raspberry: set your own (the admin page and the gospot SSH account).")
	} else {
		v, err := s.ask("Change the admin password? (yes/no)", "no")
		if err != nil {
			return err
		}
		change = strings.HasPrefix(strings.ToLower(v), "y")
	}
	if change {
		if password, err = c.readSecret("new admin password", true, false); err != nil {
			return err
		}
		if _, err := m.postJSON("/manage/api/configure", map[string]any{"revision": s.revision,
			"form": map[string]string{"adminPassword": password, "adminPasswordConfirm": password}, "plan": true}, nil); err != nil {
			return err
		}
	}

	// 6. Summary and Apply.
	say("\n6. Summary")
	form := postedForm(s.sections, s.form, "config")
	var plan struct {
		Changes []profileKeyChange `json:"changes"`
		System  []string           `json:"system"`
		Restart bool               `json:"restart"`
		Enable  []string           `json:"enable"`
	}
	if _, err := m.postJSON("/manage/api/configure", map[string]any{"revision": s.revision, "form": form, "plan": true}, &plan); err != nil {
		return err
	}
	for _, ch := range plan.Changes {
		from, to := "(not set)", "(removed)"
		if ch.From != nil {
			from = *ch.From
		}
		if ch.To != nil {
			to = *ch.To
		}
		place := ch.File + " " + ch.Key
		if ch.Section != "" {
			place = ch.File + " [" + ch.Section + "] " + ch.Key
		}
		c.printf("%s: %s → %s\n", place, from, to)
	}
	if len(plan.System) > 0 {
		c.printf("Settings: %s\n", strings.Join(plan.System, ", "))
	}
	if password != "" {
		c.printf("Admin password: changed last\n")
	}
	if len(plan.Changes) == 0 && len(plan.System) == 0 && password == "" {
		c.printf("No change: the configuration already has these values\n")
		return nil
	}
	if plan.Restart {
		c.printf("The radio services restart.\n")
	}
	if err := c.confirm(*yes, "Apply?", "yes"); err != nil {
		return err
	}
	if len(plan.Changes) > 0 || len(plan.System) > 0 {
		var reply struct {
			Changed   []string `json:"changed"`
			Restarted []string `json:"restarted"`
			Enabled   []string `json:"enabled"`
		}
		if _, err := m.postJSON("/manage/api/configure", map[string]any{"revision": s.revision, "form": form}, &reply); err != nil {
			return err
		}
		c.pairs([][2]string{{"Changed", joinOr(reply.Changed, "-")}, {"Restarted", joinOr(reply.Restarted, "-")},
			{"Enabled at boot", joinOr(reply.Enabled, "-")}})
		name, err := s.ask("Save the modes and frequency as a profile? Name (Enter skips)", "")
		if err != nil {
			return err
		}
		if name != "" {
			if _, err := m.postJSON("/manage/api/profiles", map[string]any{"action": "save", "name": name, "description": ""}, nil); err != nil {
				c.note("gospot: the profile was not saved: %s", cliErrorText(err))
			} else {
				c.printf("Profile %q saved\n", name)
			}
		}
	}
	if password != "" {
		// After the Apply the files have a new revision.
		if err := m.getJSON("/manage/api/setup", &status); err != nil {
			return err
		}
		if _, err := m.postJSON("/manage/api/configure", map[string]any{"revision": status.Revision,
			"form": map[string]string{"adminPassword": password, "adminPasswordConfirm": password}}, nil); err != nil {
			return err
		}
		c.printf("Admin password changed; the management service restarts with it in a few seconds.\n")
	}
	return nil
}
