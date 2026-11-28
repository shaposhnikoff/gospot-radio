package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
)

// config, expert, css and keys: the Configuration page and the Expert editors.
// Every write posts what the page posts: the whole form (or every key) as read,
// with the requested values changed, and the revision of that read.

// --- config ------------------------------------------------------------------------

type cliControl struct {
	Section string       `json:"section"`
	Form    string       `json:"form"`
	Kind    string       `json:"kind"`
	Name    string       `json:"name"`
	Value   string       `json:"value"`
	Options []linkOption `json:"options,omitempty"`
	Reveal  bool         `json:"-"`
}

// pageControls lists the form controls of the page in page order, each name once.
func pageControls(sections []cfgSection) []cliControl {
	var out []cliControl
	seen := map[string]bool{}
	for _, s := range sections {
		form := s.Form
		if form == "" {
			form = "config"
		}
		for _, row := range s.Rows {
			for _, cell := range row.Cells {
				for _, ctl := range cell.Controls {
					if ctl.Name == "" || slices.Contains([]string{"static", "button", "link"}, ctl.Kind) || seen[ctl.Name] {
						continue
					}
					seen[ctl.Name] = true
					out = append(out, cliControl{s.ID, form, ctl.Kind, ctl.Name, ctl.Value, ctl.Options, ctl.Attrs["reveal"] == "1"})
				}
			}
		}
	}
	return out
}

func findControl(list []cliControl, name string) (cliControl, bool) {
	for _, ctl := range list {
		if ctl.Name == name {
			return ctl, true
		}
	}
	return cliControl{}, false
}

func cliConfig(c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("usage: gospot config show [--section ID] [NAME...] | config set NAME=VALUE... [--secret NAME]...")
	}
	switch args[0] {
	case "show":
		return cliConfigShow(c, args[1:])
	case "set":
		return cliConfigSet(c, args[1:])
	}
	return usagef("usage: gospot config show|set ...")
}

func cliConfigShow(c *cli, args []string) error {
	a := newArgs()
	section := a.value("--section")
	names, err := a.parse(args)
	if err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var page cfgPage
	if err := m.getJSON("/manage/api/configure", &page); err != nil {
		return err
	}
	var list []cliControl
	for _, ctl := range pageControls(page.Sections) {
		if (*section == "" || ctl.Section == *section) && (len(names) == 0 || slices.Contains(names, ctl.Name)) {
			if ctl.Kind == "password" {
				ctl.Value = maskValue(ctl.Value)
			}
			list = append(list, ctl)
		}
	}
	for _, n := range names {
		if _, ok := findControl(list, n); !ok {
			return fmt.Errorf("no control %q on the Configuration page (gospot config show lists them)", n)
		}
	}
	if c.json {
		if list == nil {
			list = []cliControl{}
		}
		c.printJSON(map[string]any{"revision": page.Revision, "controls": list})
		return nil
	}
	rows := [][]string{{"SECTION", "NAME", "VALUE"}}
	for _, ctl := range list {
		v := ctl.Value
		for _, o := range ctl.Options {
			if o.Value == ctl.Value && o.Label != "" && o.Label != o.Value {
				v += " (" + o.Label + ")"
			}
		}
		rows = append(rows, []string{ctl.Section, ctl.Name, orDash(v)})
	}
	c.table(rows)
	return nil
}

// cliToggle accepts the usual spellings of a toggle value.
func cliToggle(v string) (string, bool) {
	switch strings.ToLower(v) {
	case "on", "1", "yes", "true":
		return "ON", true
	case "off", "0", "no", "false":
		return "OFF", true
	}
	return "", false
}

func cliConfigSet(c *cli, args []string) error {
	a := newArgs()
	secrets := a.list("--secret")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if len(pos) == 0 && len(*secrets) == 0 {
		return usagef("usage: gospot config set NAME=VALUE... [--secret NAME]...")
	}
	type change struct{ name, value string }
	var changes []change
	for _, p := range pos {
		k, v, err := cliKeyValue(p)
		if err != nil {
			return err
		}
		changes = append(changes, change{k, v})
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var page cfgPage
	if err := m.getJSON("/manage/api/configure", &page); err != nil {
		return err
	}
	controls := pageControls(page.Sections)
	for _, ch := range changes {
		if ctl, ok := findControl(controls, ch.name); ok && ctl.Kind == "password" {
			return usagef("%s is a password: pass it with --secret %s (read from stdin), never as an argument", ch.name, ch.name)
		}
	}
	form := map[string]string{}
	for _, ctl := range controls {
		form[ctl.Name] = ctl.Value
	}
	sections := page.Sections
	// Values for controls a mode switch reveals: ask the board for the page as
	// the switches now are (the page's preview), at most a few rounds.
	pending, previews := changes, 0
	for {
		var rest []change
		reveal := false
		for _, ch := range pending {
			ctl, ok := findControl(controls, ch.name)
			if !ok {
				rest = append(rest, ch)
				continue
			}
			v := ch.value
			switch ctl.Kind {
			case "toggle":
				t, ok := cliToggle(v)
				if !ok {
					return usagef("%s is a switch: ON or OFF", ch.name)
				}
				v = t
				reveal = reveal || ctl.Reveal
			case "select", "radio":
				v = optionValue(ctl.Options, v)
				// A DMR Master reveals its Hotspot Security row (issue #32).
				reveal = reveal || ctl.Reveal
			}
			form[ch.name] = v
		}
		if len(rest) == 0 && !reveal {
			break
		}
		if len(rest) > 0 && (previews == 3 || previews > 0 && len(rest) == len(pending) && !reveal) {
			return fmt.Errorf("no control %q on the Configuration page (gospot config show lists them)", rest[0].name)
		}
		var pv struct {
			Sections []cfgSection `json:"sections"`
		}
		if _, err := m.postJSON("/manage/api/configure", map[string]any{"revision": page.Revision,
			"form": postedForm(sections, form, "config"), "preview": true}, &pv); err != nil {
			return err
		}
		previews++
		sections = pv.Sections
		controls = pageControls(sections)
		for _, ctl := range controls {
			if _, ok := form[ctl.Name]; !ok {
				form[ctl.Name] = ctl.Value
			}
		}
		if pending = rest; len(rest) == 0 {
			break
		}
	}
	for _, ch := range changes {
		if ctl, ok := findControl(controls, ch.name); ok && ctl.Kind == "password" {
			return usagef("%s is a password: pass it with --secret %s (read from stdin), never as an argument", ch.name, ch.name)
		}
	}
	// Secrets are read once the page shows their controls: a password row the
	// other changes reveal (Hotspot Security of a chosen BrandMeister master)
	// is set in the same Apply.
	for _, name := range *secrets {
		if !slices.ContainsFunc(controls, func(x cliControl) bool { return x.Name == name && x.Kind == "password" }) {
			return ownf("--secret %s: no password control of that name on the Configuration page", name)
		}
		v, err := c.readSecret(name, c.env.stdinTTY, false)
		if err != nil {
			return err
		}
		changes = append(changes, change{name, v})
		form[name] = v
		// A password with a confirmation field (Remote Access Password, Auto AP PSK).
		if _, ok := findControl(controls, name+"Confirm"); ok {
			changes = append(changes, change{name + "Confirm", v})
			form[name+"Confirm"] = v
		}
	}
	formName := ""
	for _, ch := range changes {
		ctl, _ := findControl(controls, ch.name)
		if formName != "" && ctl.Form != formName {
			return usagef("%s belongs to another form than the other changes; set it on its own", ch.name)
		}
		formName = ctl.Form
	}
	var reply struct {
		OK        bool     `json:"ok"`
		Changed   []string `json:"changed"`
		Restarted []string `json:"restarted"`
	}
	if _, err := m.postJSON("/manage/api/configure", map[string]any{"revision": page.Revision,
		"form": postedForm(sections, form, formName)}, &reply); err != nil {
		return err
	}
	if c.json {
		c.printJSON(reply)
		return nil
	}
	// A system-only change (such as the controller marker, issue #28) writes
	// no configuration file but restarts the radio units.
	if len(reply.Changed) == 0 && len(reply.Restarted) == 0 {
		c.printf("No change: the configuration already has these values\n")
		return nil
	}
	c.pairs([][2]string{{"Changed", joinOr(reply.Changed, "-")}, {"Restarted", joinOr(reply.Restarted, "-")}})
	return nil
}

// optionValue maps an option label to its value (values pass unchanged).
func optionValue(options []linkOption, v string) string {
	for _, o := range options {
		if o.Value == v {
			return v
		}
	}
	for _, o := range options {
		if strings.EqualFold(o.Label, v) {
			return o.Value
		}
	}
	return v
}

// postedForm: the values of the controls the page shows in one form, as
// Configure.svelte posts them.
func postedForm(sections []cfgSection, form map[string]string, formName string) map[string]string {
	out := map[string]string{}
	for _, s := range sections {
		f := s.Form
		if f == "" {
			f = "config"
		}
		if f != formName {
			continue
		}
		for _, row := range s.Rows {
			for _, cell := range row.Cells {
				for _, ctl := range cell.Controls {
					if v, ok := form[ctl.Name]; ok && ctl.Name != "" {
						out[ctl.Name] = v
					}
				}
			}
		}
	}
	return out
}

// --- expert ------------------------------------------------------------------------

func cliExpert(c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("usage: gospot expert get|set|edit ...")
	}
	switch args[0] {
	case "get":
		return cliExpertGet(c, args[1:])
	case "set":
		return cliExpertSet(c, args[1:])
	case "edit":
		return cliExpertEdit(c, args[1:])
	}
	return usagef("usage: gospot expert get|set|edit ...")
}

func quickFileName(name string) error {
	if _, ok := quickEditFiles[name]; !ok {
		names := make([]string, 0, len(quickEditFiles))
		for n := range quickEditFiles {
			names = append(names, n)
		}
		sort.Strings(names)
		return usagef("FILE must be one of %s", strings.Join(names, ", "))
	}
	return nil
}

func fullFileName(name string) error {
	if !fullEditFiles[name] {
		names := make([]string, 0, len(fullEditFiles))
		for n := range fullEditFiles {
			names = append(names, n)
		}
		sort.Strings(names)
		return usagef("Full Edit FILE must be one of %s", strings.Join(names, ", "))
	}
	return nil
}

func maskedPair(key, value string) string {
	if cliSecretName.MatchString(key) {
		return maskValue(value)
	}
	return value
}

func cliExpertGet(c *cli, args []string) error {
	a := newArgs()
	full := a.flag("--full")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if *full {
		if err := wantArgs(pos, 1, 1, "expert get --full FILE"); err != nil {
			return err
		}
		if err := fullFileName(pos[0]); err != nil {
			return err
		}
		m, err := c.management()
		if err != nil {
			return err
		}
		var r struct {
			Exists   bool   `json:"exists"`
			Revision string `json:"revision"`
			Text     string `json:"text"`
		}
		if err := m.getJSON("/manage/api/expert/full/"+pos[0], &r); err != nil {
			return err
		}
		r.Text = maskedText([]byte(r.Text))
		if c.json {
			c.printJSON(r)
		} else if !r.Exists {
			c.note("%s does not exist yet", pos[0])
		} else {
			c.printf("%s", r.Text)
		}
		return nil
	}
	if err := wantArgs(pos, 1, 3, "expert get [--full] FILE [SECTION [KEY]]"); err != nil {
		return err
	}
	if err := quickFileName(pos[0]); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var r quickReply
	if err := m.getJSON("/manage/api/expert/"+pos[0], &r); err != nil {
		return err
	}
	var rows [][]string
	var out []quickSection
	for _, s := range r.Sections {
		if len(pos) > 1 && s.Name != pos[1] {
			continue
		}
		sec := quickSection{Name: s.Name}
		for _, kv := range s.Keys {
			if len(pos) > 2 && kv[0] != pos[2] {
				continue
			}
			sec.Keys = append(sec.Keys, [2]string{kv[0], maskedPair(kv[0], kv[1])})
			rows = append(rows, []string{s.Name, kv[0], kv[1]})
		}
		out = append(out, sec)
	}
	if len(pos) > 1 && len(rows) == 0 {
		return fmt.Errorf("no such section or key in %s", pos[0])
	}
	if c.json {
		if out == nil {
			out = []quickSection{}
		}
		c.printJSON(map[string]any{"file": r.File, "revision": r.Revision, "sections": out})
		return nil
	}
	if len(pos) == 3 && len(rows) == 1 {
		c.printf("%s\n", maskedPair(rows[0][1], rows[0][2]))
		return nil
	}
	table := [][]string{{"SECTION", "KEY", "VALUE"}}
	for _, row := range rows {
		table = append(table, []string{row[0], row[1], maskedPair(row[1], row[2])})
	}
	c.table(table)
	return nil
}

func cliExpertSet(c *cli, args []string) error {
	a := newArgs()
	secrets := a.list("--secret")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if len(pos) < 2 || (len(pos) < 3 && len(*secrets) == 0) {
		return usagef("usage: gospot expert set FILE SECTION KEY=VALUE... [--secret KEY]")
	}
	file, section := pos[0], pos[1]
	if err := quickFileName(file); err != nil {
		return err
	}
	values := map[string]string{}
	for _, p := range pos[2:] {
		k, v, err := cliKeyValue(p)
		if err != nil {
			return err
		}
		if cliSecretName.MatchString(k) {
			return usagef("%s looks like a secret: pass it with --secret %s (read from stdin)", k, k)
		}
		values[k] = v
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var r quickReply
	if err := m.getJSON("/manage/api/expert/"+file, &r); err != nil {
		return err
	}
	all := map[string]map[string]string{}
	found := false
	for _, s := range r.Sections {
		if all[s.Name] == nil {
			all[s.Name] = map[string]string{}
		}
		for _, kv := range s.Keys {
			all[s.Name][kv[0]] = kv[1]
		}
		found = found || s.Name == section
	}
	if !found {
		return fmt.Errorf("%s has no section [%s] (gospot expert get %s lists them)", file, section, file)
	}
	for _, k := range *secrets {
		v, err := c.readSecret(section+" "+k, c.env.stdinTTY, true)
		if err != nil {
			return err
		}
		values[k] = v
	}
	for k, v := range values {
		if _, ok := all[section][k]; !ok {
			return fmt.Errorf("[%s] of %s has no key %s; Quick Edit changes existing keys only", section, file, k)
		}
		all[section][k] = v
	}
	var reply map[string]any
	if _, err := m.postJSON("/manage/api/expert/"+file, map[string]any{"revision": r.Revision, "values": all}, &reply); err != nil {
		return err
	}
	if c.json {
		c.printJSON(reply)
	} else {
		c.printf("Applied to %s [%s]; %s restarted if anything changed\n", file, section, quickEditFiles[file].unit)
	}
	return nil
}

func cliExpertEdit(c *cli, args []string) error {
	a := newArgs()
	from := a.value("--from")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 1, 1, "expert edit FILE [--from PATH|-]"); err != nil {
		return err
	}
	if err := fullFileName(pos[0]); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var r struct {
		Exists   bool   `json:"exists"`
		Revision string `json:"revision"`
		Text     string `json:"text"`
	}
	if err := m.getJSON("/manage/api/expert/full/"+pos[0], &r); err != nil {
		return err
	}
	var text []byte
	if *from != "" {
		if text, err = readInput(c, *from, 1<<20); err != nil {
			return err
		}
	} else {
		if !c.env.stdinTTY {
			return usagef("expert edit opens $EDITOR on a terminal; without one use --from PATH or --from -")
		}
		tmp, err := os.CreateTemp("", "gospot-edit-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if err := tmp.Chmod(0o600); err != nil {
			tmp.Close()
			return err
		}
		if _, err := tmp.WriteString(r.Text); err != nil {
			tmp.Close()
			return err
		}
		tmp.Close()
		if err := c.env.editor(c.env.ctx, tmp.Name()); err != nil {
			return err
		}
		if text, err = os.ReadFile(tmp.Name()); err != nil {
			return err
		}
	}
	if bytes.Equal(text, []byte(r.Text)) {
		if c.json {
			c.printJSON(map[string]any{"ok": true, "changed": false})
		} else {
			c.printf("No change\n")
		}
		return nil
	}
	var reply struct {
		OK      *bool    `json:"ok"`
		Blocked []string `json:"blocked,omitempty"`
	}
	if _, err := m.postJSON("/manage/api/expert/full/"+pos[0], map[string]any{"revision": r.Revision, "text": string(text)}, &reply); err != nil {
		return err
	}
	if reply.OK != nil && !*reply.OK {
		if c.json {
			c.printJSON(reply)
		}
		return fmt.Errorf("refused lines: %s", maskedText([]byte(strings.Join(reply.Blocked, " | "))))
	}
	if c.json {
		c.printJSON(reply)
	} else {
		c.printf("Saved %s\n", pos[0])
	}
	return nil
}

// --- css ---------------------------------------------------------------------------

func cliCSS(c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("usage: gospot css show | css set SECTION KEY=VALUE... | css reset [--yes]")
	}
	a := newArgs()
	yes := a.flag("--yes", "-y")
	pos, err := a.parse(args[1:])
	if err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var r struct {
		Revision string         `json:"revision"`
		Exists   bool           `json:"exists"`
		Sections []quickSection `json:"sections"`
	}
	if err := m.getJSON("/manage/api/expert/css", &r); err != nil {
		return err
	}
	switch args[0] {
	case "show":
		if err := wantArgs(pos, 0, 0, "css show"); err != nil {
			return err
		}
		if c.json {
			c.printJSON(r)
			return nil
		}
		rows := [][]string{{"SECTION", "KEY", "VALUE"}}
		for _, s := range r.Sections {
			for _, kv := range s.Keys {
				rows = append(rows, []string{s.Name, kv[0], orDash(kv[1])})
			}
		}
		c.table(rows)
		if !r.Exists {
			c.note("(defaults: no CSS override saved)")
		}
		return nil
	case "set":
		if len(pos) < 2 {
			return usagef("usage: gospot css set SECTION KEY=VALUE...")
		}
		values := map[string]map[string]string{}
		found := false
		for _, s := range r.Sections {
			values[s.Name] = map[string]string{}
			for _, kv := range s.Keys {
				values[s.Name][kv[0]] = kv[1]
			}
			found = found || s.Name == pos[0]
		}
		if !found {
			return fmt.Errorf("the CSS Tool has no section %q (gospot css show lists them)", pos[0])
		}
		for _, p := range pos[1:] {
			k, v, err := cliKeyValue(p)
			if err != nil {
				return err
			}
			if _, ok := values[pos[0]][k]; !ok {
				return fmt.Errorf("section %s has no key %s", pos[0], k)
			}
			values[pos[0]][k] = v
		}
		if _, err := m.postJSON("/manage/api/expert/css", map[string]any{"revision": r.Revision, "action": "save", "values": values}, nil); err != nil {
			return err
		}
	case "reset":
		if err := wantArgs(pos, 0, 0, "css reset [--yes]"); err != nil {
			return err
		}
		if err := c.confirm(*yes, "Reset the CSS Tool settings to the defaults?", "RESET"); err != nil {
			return err
		}
		if _, err := m.postJSON("/manage/api/expert/css", map[string]any{"revision": r.Revision, "action": "reset", "confirm": "RESET"}, nil); err != nil {
			return err
		}
	default:
		return usagef("usage: gospot css show | css set SECTION KEY=VALUE... | css reset [--yes]")
	}
	if c.json {
		c.printJSON(map[string]bool{"ok": true})
	} else {
		c.printf("CSS settings saved\n")
	}
	return nil
}

// --- keys --------------------------------------------------------------------------

func cliKeys(c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("usage: gospot keys show | keys set TARGET SECTION KEY")
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var r struct {
		Targets []struct {
			ID       string         `json:"id"`
			Title    string         `json:"title"`
			Sections []json2Section `json:"sections"`
		} `json:"targets"`
	}
	if err := m.getJSON("/manage/api/expert/keys", &r); err != nil {
		return err
	}
	switch args[0] {
	case "show":
		if err := wantArgs(args[1:], 0, 0, "keys show"); err != nil {
			return err
		}
		type row struct {
			Target  string `json:"target"`
			Section string `json:"section"`
			Key     string `json:"key"`
			Set     bool   `json:"set"`
		}
		list := []row{}
		for _, t := range r.Targets {
			for _, s := range t.Sections {
				for _, kv := range s.Keys {
					list = append(list, row{t.ID, s.Name, kv[0], kv[1] != "" && !strings.EqualFold(kv[1], "none")})
				}
			}
		}
		if c.json {
			c.printJSON(list)
			return nil
		}
		rows := [][]string{{"TARGET", "SECTION", "KEY", "VALUE"}}
		for _, l := range list {
			rows = append(rows, []string{l.Target, l.Section, l.Key, map[bool]string{true: "(set)", false: "(empty)"}[l.Set]})
		}
		c.table(rows)
		return nil
	case "set":
		if err := wantArgs(args[1:], 3, 3, "keys set TARGET SECTION KEY"); err != nil {
			return err
		}
		target, section, key := args[1], args[2], args[3]
		values := map[string]map[string]string{}
		found := false
		for _, t := range r.Targets {
			if t.ID != target {
				continue
			}
			for _, s := range t.Sections {
				values[s.Name] = map[string]string{}
				for _, kv := range s.Keys {
					values[s.Name][kv[0]] = kv[1]
				}
			}
			_, found = values[section][key]
		}
		if !found {
			return fmt.Errorf("no key %s [%s] %s (gospot keys show lists them)", target, section, key)
		}
		v, err := c.readSecret(target+" "+key, c.env.stdinTTY, true)
		if err != nil {
			return err
		}
		values[section][key] = v
		if _, err := m.postJSON("/manage/api/expert/keys", map[string]any{"target": target, "values": values}, nil); err != nil {
			return err
		}
		if c.json {
			c.printJSON(map[string]bool{"ok": true})
		} else {
			c.printf("%s %s saved\n", target, key)
		}
		return nil
	}
	return usagef("usage: gospot keys show | keys set TARGET SECTION KEY")
}

// json2Section decodes the ["section", [["key", "value"], ...]] pairs of the API Keys reply.
type json2Section struct {
	Name string
	Keys [][2]string
}

func (s *json2Section) UnmarshalJSON(b []byte) error {
	var pair [2]json.RawMessage
	if err := json.Unmarshal(b, &pair); err != nil {
		return err
	}
	if err := json.Unmarshal(pair[0], &s.Name); err != nil {
		return err
	}
	return json.Unmarshal(pair[1], &s.Keys)
}
