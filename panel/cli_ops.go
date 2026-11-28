package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Radio and maintenance commands: link managers, BrandMeister, TGIF,
// calibration, jitter test, backup and restore, update, power, Wi-Fi, factory
// reset and profiles. All through the HTTPS management API.

func (c *cli) output(reply map[string]any) {
	if c.json {
		c.printJSON(reply)
		return
	}
	if out, ok := reply["output"].(string); ok {
		c.printf("%s\n", maskedText([]byte(strings.TrimSpace(out))))
	}
}

// --- link / unlink -----------------------------------------------------------------

func cliLink(c *cli, args []string) error   { return cliLinkAction(c, args, true) }
func cliUnlink(c *cli, args []string) error { return cliLinkAction(c, args, false) }

func cliLinkAction(c *cli, args []string, link bool) error {
	a := newArgs()
	room := a.value("--room")
	custom := a.flag("--custom")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	verb := map[bool]string{true: "link", false: "unlink"}[link]
	if len(pos) == 0 {
		return usagef("usage: gospot %s MODE ...", verb)
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	if strings.EqualFold(pos[0], "dstar") || strings.EqualFold(pos[0], "d-star") {
		var d struct {
			Available bool     `json:"available"`
			Modules   []string `json:"modules"`
		}
		if err := m.getJSON("/manage/api/links/dstar", &d); err != nil {
			return err
		}
		if !d.Available {
			return errors.New("the D-Star Link Manager is not available (ircDDBGateway with remote control is needed)")
		}
		body := map[string]any{"action": "UNLINK", "module": "", "refName": "", "letter": "", "custom": false}
		if link {
			if err := wantArgs(pos[1:], 3, 3, "link dstar MODULE REFLECTOR LETTER [--custom]"); err != nil {
				return err
			}
			body = map[string]any{"action": "LINK", "module": pos[1], "refName": pos[2], "letter": strings.ToUpper(pos[3]), "custom": *custom}
		} else {
			if err := wantArgs(pos[1:], 1, 1, "unlink dstar MODULE"); err != nil {
				return err
			}
			body["module"] = pos[1]
		}
		var reply map[string]any
		if _, err := m.postJSON("/manage/api/links/dstar", body, &reply); err != nil {
			return err
		}
		c.output(reply)
		return nil
	}
	var lr linksReply
	if err := m.getJSON("/manage/api/links", &lr); err != nil {
		return err
	}
	var lm *linkManager
	for i := range lr.Managers {
		if strings.EqualFold(lr.Managers[i].Mode, pos[0]) {
			lm = &lr.Managers[i]
		}
	}
	if lm == nil {
		var modes []string
		for _, x := range lr.Managers {
			modes = append(modes, x.Mode)
		}
		return fmt.Errorf("no %s link manager (available: %s; the network and its remote commands must be enabled)", pos[0], joinOr(modes, "none"))
	}
	target := "none"
	if link {
		if err := wantArgs(pos[1:], 1, 1, "link MODE TARGET [--room R]"); err != nil {
			return err
		}
		target = optionValue(lm.Options, pos[1])
	} else {
		if err := wantArgs(pos[1:], 0, 0, "unlink MODE"); err != nil {
			return err
		}
		if !containsOption(lm.Options, "none") {
			target = lm.Selected
		}
	}
	if !containsOption(lm.Options, target) {
		return fmt.Errorf("%s is not a %s target (gospot api /manage/api/links lists them)", target, lm.Mode)
	}
	var reply map[string]any
	if _, err := m.postJSON("/manage/api/links", map[string]string{"mode": lm.Mode, "action": verb, "target": target,
		"room": strings.ToUpper(*room)}, &reply); err != nil {
		return err
	}
	c.output(reply)
	return nil
}

func containsOption(options []linkOption, v string) bool {
	for _, o := range options {
		if o.Value == v {
			return true
		}
	}
	return false
}

// --- bm ----------------------------------------------------------------------------

func cliBM(c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("usage: gospot bm static [list|add|delete] ... | bm drop dynamic|qso | bm key")
	}
	a := newArgs()
	slot := a.value("--slot", "-s")
	pos, err := a.parse(args[1:])
	if err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	switch args[0] {
	case "key":
		if err := wantArgs(pos, 0, 0, "bm key"); err != nil {
			return err
		}
		key, err := c.readSecret("BrandMeister API key", false, false)
		if err != nil {
			return err
		}
		if _, err := m.postJSON("/manage/api/bm/key", map[string]string{"key": key}, nil); err != nil {
			return err
		}
		if c.json {
			c.printJSON(map[string]bool{"ok": true})
		} else {
			c.printf("BrandMeister API key saved\n")
		}
		return nil
	case "drop":
		if err := wantArgs(pos, 1, 1, "bm drop dynamic|qso [--slot N]"); err != nil {
			return err
		}
		action := map[string]string{"dynamic": "drop-dynamic", "qso": "drop-qso"}[pos[0]]
		if action == "" {
			return usagef("usage: gospot bm drop dynamic|qso [--slot N]")
		}
		var reply map[string]any
		if _, err := m.postJSON("/manage/api/links/bm", map[string]string{"action": action, "tg": "", "slot": *slot}, &reply); err != nil {
			return err
		}
		c.output(reply)
		return nil
	case "static":
	default:
		return usagef("usage: gospot bm static [list|add|delete] ... | bm drop dynamic|qso | bm key")
	}
	if len(pos) == 0 || pos[0] == "list" {
		var p struct {
			ID      int64                             `json:"id"`
			Static  []struct{ Slot, Talkgroup int64 } `json:"static"`
			Dynamic []struct{ Slot, Talkgroup int64 } `json:"dynamic"`
		}
		if err := m.getJSON("/manage/api/bm/profile", &p); err != nil {
			return err
		}
		if c.json {
			c.printJSON(p)
			return nil
		}
		rows := [][]string{{"KIND", "SLOT", "TALKGROUP"}}
		for _, s := range p.Static {
			rows = append(rows, []string{"static", strconv.FormatInt(s.Slot, 10), strconv.FormatInt(s.Talkgroup, 10)})
		}
		for _, s := range p.Dynamic {
			rows = append(rows, []string{"dynamic", strconv.FormatInt(s.Slot, 10), strconv.FormatInt(s.Talkgroup, 10)})
		}
		c.printf("Peer %d\n", p.ID)
		c.table(rows)
		return nil
	}
	if err := wantArgs(pos, 2, 2, "bm static add|delete TG [--slot N]"); err != nil {
		return err
	}
	action := pos[0]
	if action == "remove" {
		action = "delete"
	}
	if action != "add" && action != "delete" {
		return usagef("usage: gospot bm static add|delete TG [--slot N]")
	}
	tg, err := strconv.Atoi(pos[1])
	if err != nil || tg < 1 {
		return usagef("TG must be a talkgroup number")
	}
	var peer struct {
		Peer *struct {
			ID      int64 `json:"id"`
			Simplex bool  `json:"simplex"`
			BM      bool  `json:"bm"`
		} `json:"peer"`
		Error string `json:"error"`
	}
	if err := m.getJSON("/manage/api/bm/peer", &peer); err != nil {
		return err
	}
	if peer.Peer == nil {
		return errors.New("BrandMeister: " + orDash(peer.Error))
	}
	s := 0
	if peer.Peer.Simplex {
		if *slot != "" && *slot != "0" {
			return usagef("a simplex hotspot has only slot 0")
		}
	} else if s, err = strconv.Atoi(*slot); err != nil || (s != 1 && s != 2) {
		return usagef("a duplex hotspot needs --slot 1 or --slot 2")
	}
	if _, err := m.postJSON("/manage/api/bm/subscription", map[string]any{"peer": peer.Peer.ID, "slot": s, "group": tg, "action": action}, nil); err != nil {
		return err
	}
	if c.json {
		c.printJSON(map[string]any{"ok": true, "peer": peer.Peer.ID, "slot": s, "group": tg, "action": action})
	} else if action == "add" {
		c.printf("Talkgroup %d added on slot %d\n", tg, s)
	} else {
		c.printf("Talkgroup %d removed from slot %d\n", tg, s)
	}
	return nil
}

// --- tgif --------------------------------------------------------------------------

func cliTGIF(c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("usage: gospot tgif static|dynamic|legacy ...")
	}
	a := newArgs()
	slot := a.value("--slot", "-s")
	pos, err := a.parse(args[1:])
	if err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	if args[0] == "static" && (len(pos) == 0 || pos[0] == "list") {
		var r map[string]any
		if err := m.getJSON("/manage/api/links/tgif", &r); err != nil {
			return err
		}
		if c.json {
			c.printJSON(r)
			return nil
		}
		list := func(k string) string {
			var out []string
			if l, ok := r[k].([]any); ok {
				for _, x := range l {
					out = append(out, fmt.Sprint(x))
				}
			}
			return joinOr(out, "none")
		}
		c.pairs([][2]string{{"TGIF ID", fmt.Sprint(r["id"])}, {"Static", list("static") + " (" + fmt.Sprint(r["staticState"]) + ")"},
			{"Dynamic", list("dynamic") + " (" + fmt.Sprint(r["dynamicState"]) + ")"}})
		return nil
	}
	body := map[string]string{"slot": *slot}
	switch {
	case args[0] == "static" && len(pos) == 2 && (pos[0] == "add" || pos[0] == "delete" || pos[0] == "remove"):
		body["kind"], body["tg"] = "static", pos[1]
		body["action"] = map[bool]string{true: "ADD", false: "DEL"}[pos[0] == "add"]
	case args[0] == "dynamic" && len(pos) == 2 && pos[0] == "set":
		body["kind"], body["action"], body["tg"] = "dynamic", "ADD", pos[1]
	case args[0] == "dynamic" && len(pos) == 1 && pos[0] == "unlink":
		body["kind"], body["action"], body["tg"] = "dynamic", "DEL", ""
	case args[0] == "legacy" && len(pos) >= 1 && len(pos) <= 2 && (pos[0] == "link" || pos[0] == "unlink"):
		body["kind"], body["action"] = "legacy", strings.ToUpper(pos[0])
		if len(pos) == 2 {
			body["tg"] = pos[1]
		}
	default:
		return usagef("usage: gospot tgif static add|delete TG --slot N | dynamic set TG --slot N | dynamic unlink --slot N | legacy link|unlink [TG] [--slot N]")
	}
	if body["kind"] != "legacy" && *slot == "" {
		return usagef("--slot 1 or --slot 2 is required")
	}
	var reply map[string]any
	if _, err := m.postJSON("/manage/api/links/tgif", map[string]string{"kind": body["kind"], "action": body["action"],
		"tg": body["tg"], "slot": body["slot"]}, &reply); err != nil {
		return err
	}
	c.output(reply)
	return nil
}

// --- calibrate ---------------------------------------------------------------------

var calLine = regexp.MustCompile(`^([qkbJjnfFze])(?:\s+([0-9]+))?$`)

func cliCalibrate(c *cli, args []string) error {
	sub := "run"
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var st struct {
		Offset      int64  `json:"offset"`
		Data        string `json:"data"`
		Running     bool   `json:"running"`
		Revision    string `json:"revision"`
		RXFrequency string `json:"rxFrequency"`
		RXOffset    string `json:"rxOffset"`
	}
	if err := m.getJSON("/manage/api/calibration", &st); err != nil {
		return err
	}
	switch sub {
	case "status":
		if err := wantArgs(args, 0, 0, "calibrate status"); err != nil {
			return err
		}
		if c.json {
			c.printJSON(map[string]any{"running": st.Running, "rxFrequency": st.RXFrequency, "rxOffset": st.RXOffset})
		} else {
			c.pairs([][2]string{{"Running", strconv.FormatBool(st.Running)}, {"RX frequency", orDash(st.RXFrequency)}, {"RX offset", orDash(st.RXOffset)}})
		}
		return nil
	case "offset":
		if err := wantArgs(args, 1, 1, "calibrate offset HZ"); err != nil {
			return err
		}
		var reply map[string]any
		if _, err := m.postJSON("/manage/api/calibration", map[string]string{"action": "saveoffset", "param": args[0], "revision": st.Revision}, &reply); err != nil {
			return err
		}
		if c.json {
			c.printJSON(reply)
		} else {
			c.printf("RX offset saved: %v\n", reply["rxOffset"])
		}
		return nil
	case "run":
		if err := wantArgs(args, 0, 0, "calibrate [run]"); err != nil {
			return err
		}
	default:
		return usagef("usage: gospot calibrate [run] | calibrate status | calibrate offset HZ")
	}
	if _, err := m.postJSON("/manage/api/calibration", map[string]string{"action": "start"}, nil); err != nil {
		return err
	}
	c.note("MMDVMCal started (MMDVMHost is stopped until the session ends). Type a key and Enter:")
	c.note("  q quit, k/b TX/RX modes, J/j n f F as on the Calibration page, z 25|50|100 step, e <Hz> frequency")
	offset := st.Offset
	lines := make(chan string)
	go func() {
		s := bufio.NewScanner(c.env.stdin)
		for s.Scan() {
			lines <- strings.TrimSpace(s.Text())
		}
		close(lines)
	}()
	send := func(cmd, param string) error {
		_, err := m.postJSON("/manage/api/calibration", map[string]string{"action": "cmd", "cmd": cmd, "param": param}, nil)
		return err
	}
	quit := false
	stopAt := time.Time{}
	for {
		var tail struct {
			Offset  int64  `json:"offset"`
			Data    string `json:"data"`
			Running bool   `json:"running"`
		}
		if err := m.getJSON("/manage/api/calibration?offset="+strconv.FormatInt(offset, 10), &tail); err != nil {
			return err
		}
		offset = tail.Offset
		if tail.Data != "" {
			if c.json {
				c.printJSONLine(map[string]string{"data": tail.Data})
			} else {
				io.WriteString(c.env.stdout, tail.Data)
			}
		}
		if !tail.Running && (quit || !stopAt.IsZero()) {
			c.note("calibration ended; MMDVMHost restarted")
			return nil
		}
		if !stopAt.IsZero() && c.env.now().After(stopAt) {
			return errors.New("the calibration did not stop; check the Calibration page")
		}
		select {
		case line, ok := <-lines:
			switch {
			case !ok, line == "q":
				if !quit {
					quit, stopAt = true, c.env.now().Add(30*time.Second)
					if err := send("q", ""); err != nil {
						return err
					}
				}
				if !ok {
					lines = nil
				}
			case line == "":
			default:
				v := calLine.FindStringSubmatch(line)
				if v == nil {
					c.note("unknown key %q", line)
					continue
				}
				if err := send(v[1], v[2]); err != nil {
					c.note("gospot: %v", err)
				}
			}
		case <-c.env.ctx.Done():
			if !quit {
				quit, stopAt = true, time.Now().Add(30*time.Second)
				_ = send("q", "")
			}
			return errors.New("interrupted; MMDVMCal was told to quit")
		case <-time.After(time.Second):
		}
	}
}

// --- jitter ------------------------------------------------------------------------

func cliJitter(c *cli, args []string) error {
	if err := wantArgs(args, 0, 1, "jitter [brandmeister|dmrplus|hblink]"); err != nil {
		return err
	}
	group := ""
	if len(args) == 1 {
		group = args[0]
	}
	if _, ok := jitterGroups[group]; !ok {
		return usagef("the group must be brandmeister, dmrplus or hblink")
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var tail struct {
		Offset  int64  `json:"offset"`
		Data    string `json:"data"`
		Running bool   `json:"running"`
	}
	if err := m.getJSON("/manage/api/expert/jitter", &tail); err != nil {
		return err
	}
	var started map[string]string
	if _, err := m.postJSON("/manage/api/expert/jitter", map[string]string{"group": group}, &started); err != nil {
		return err
	}
	c.note("jitter test against %s started", started["target"])
	// The test clears its log first: read from the start.
	offset := int64(0)
	var all strings.Builder
	for c.env.pause(time.Second) {
		var t struct {
			Offset  int64  `json:"offset"`
			Data    string `json:"data"`
			Running bool   `json:"running"`
		}
		if err := m.getJSON("/manage/api/expert/jitter?offset="+strconv.FormatInt(offset, 10), &t); err != nil {
			return err
		}
		if t.Offset < offset {
			offset = 0
			continue
		}
		offset = t.Offset
		all.WriteString(t.Data)
		if !c.json {
			io.WriteString(c.env.stdout, t.Data)
		}
		if !t.Running {
			break
		}
	}
	if c.json {
		c.printJSON(map[string]string{"target": started["target"], "data": all.String()})
	}
	return nil
}

// --- backup / restore ----------------------------------------------------------------

func cliBackup(c *cli, args []string) error {
	a := newArgs()
	out := a.value("-o", "--output")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 0, 0, "backup [-o FILE]"); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	resp, data, err := m.do("GET", "/manage/api/backup/classic", "", nil, false)
	if err != nil {
		return err
	}
	if *out == "-" {
		if c.env.stdoutTTY {
			return usagef("the backup is a ZIP: redirect stdout or use -o FILE")
		}
		_, err := c.env.stdout.Write(data)
		return err
	}
	name := *out
	if name == "" {
		if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
			name = filepath.Base(params["filename"])
		}
		if name == "" || name == "." || name == "/" {
			name = "GoSpot_Config.zip"
		}
	}
	// The archive holds passwords and keys: private to its owner.
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if c.json {
		c.printJSON(map[string]any{"file": name, "bytes": len(data)})
	} else {
		c.printf("Saved %s (%d bytes, mode 0600)\n", name, len(data))
	}
	return nil
}

func cliRestore(c *cli, args []string) error {
	a := newArgs()
	yes := a.flag("--yes", "-y")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 1, 1, "restore FILE [--yes]"); err != nil {
		return err
	}
	blob, err := os.ReadFile(pos[0])
	if err != nil {
		return err
	}
	if len(blob) > restoreLimit {
		return fmt.Errorf("%s is larger than the 256 KiB the restore accepts", pos[0])
	}
	if err := c.confirm(*yes, "Restore "+pos[0]+"? It replaces the configuration and restarts the radio services.", "yes"); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var reply struct {
		OK     bool     `json:"ok"`
		Output []string `json:"output"`
	}
	if _, err := m.post("/manage/api/backup/classic", "application/zip", blob, &reply); err != nil {
		return err
	}
	if c.json {
		c.printJSON(reply)
	} else {
		for _, l := range reply.Output {
			c.printf("%s\n", maskedText([]byte(l)))
		}
	}
	if !reply.OK {
		return errors.New("the restore was refused")
	}
	return nil
}

// --- update ------------------------------------------------------------------------

func cliUpdate(c *cli, args []string) error {
	a := newArgs()
	yes := a.flag("--yes", "-y")
	noFollow := a.flag("--no-follow")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 0, 0, "update [--yes] [--no-follow]"); err != nil {
		return err
	}
	if err := c.confirm(*yes, "Update the host files and the system packages now?", "yes"); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var before tailReply
	if err := m.getJSON("/manage/api/update", &before); err != nil {
		return err
	}
	if _, err := m.postJSON("/manage/api/update", map[string]bool{"confirm": true}, nil); err != nil {
		return err
	}
	if *noFollow {
		if c.json {
			c.printJSON(map[string]bool{"started": true})
		} else {
			c.printf("Update started; gospot log update follows it\n")
		}
		return nil
	}
	c.note("update started")
	offset, seenRunning, idle := int64(0), false, 0
	for c.env.pause(2 * time.Second) {
		var t tailReply
		if err := m.getJSON("/manage/api/update?offset="+strconv.FormatInt(offset, 10), &t); err != nil {
			return err
		}
		if t.Offset < offset {
			offset = 0
			continue
		}
		offset = t.Offset
		if c.json {
			if t.Data != "" {
				c.printJSONLine(map[string]string{"data": t.Data})
			}
		} else {
			io.WriteString(c.env.stdout, maskedText([]byte(t.Data)))
		}
		running := t.Running != nil && *t.Running
		seenRunning = seenRunning || running
		if !running {
			idle++
		}
		if !running && (seenRunning || idle > 5) {
			break
		}
	}
	return nil
}

// --- power -------------------------------------------------------------------------

func cliPower(c *cli, args []string) error {
	a := newArgs()
	yes := a.flag("--yes", "-y")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 1, 1, "power reboot|shutdown [--yes]"); err != nil {
		return err
	}
	if pos[0] != "reboot" && pos[0] != "shutdown" {
		return usagef("usage: gospot power reboot|shutdown [--yes]")
	}
	if err := c.confirm(*yes, strings.ToUpper(pos[0][:1])+pos[0][1:]+" the board now?", "yes"); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	if _, err := m.postJSON("/manage/api/power", map[string]string{"action": pos[0]}, nil); err != nil {
		return err
	}
	if c.json {
		c.printJSON(map[string]string{"action": pos[0]})
	} else {
		c.printf("%s requested\n", pos[0])
	}
	return nil
}

// --- factory-reset -------------------------------------------------------------------

func cliFactoryReset(c *cli, args []string) error {
	a := newArgs()
	yes := a.flag("--yes", "-y")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 0, 0, "factory-reset [--yes]"); err != nil {
		return err
	}
	if err := c.confirm(*yes, "WARNING: every radio configuration goes back to the factory defaults (Wi-Fi is kept).", "RESET"); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var reply struct {
		OK     bool     `json:"ok"`
		Output []string `json:"output"`
	}
	if _, err := m.postJSON("/manage/api/configure/factory-reset", map[string]string{"confirm": "RESET"}, &reply); err != nil {
		return err
	}
	if c.json {
		c.printJSON(reply)
	} else {
		for _, l := range reply.Output {
			c.printf("%s\n", maskedText([]byte(l)))
		}
	}
	return nil
}

// --- wifi --------------------------------------------------------------------------

func cliWifi(c *cli, args []string) error {
	sub := "show"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	a := newArgs()
	yes := a.flag("--yes", "-y")
	open := a.flag("--open")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var st wifiState
	if err := m.getJSON("/manage/api/wifi", &st); err != nil {
		return err
	}
	switch sub {
	case "show":
		if err := wantArgs(pos, 0, 0, "wifi show"); err != nil {
			return err
		}
		if c.json {
			c.printJSON(map[string]any{"backend": st.Backend, "interface": st.Interface, "country": st.Country,
				"networks": st.Networks, "status": st.Status})
			return nil
		}
		b, _ := json.Marshal(st.Status)
		var status map[string]any
		_ = json.Unmarshal(b, &status)
		c.pairs([][2]string{{"Backend", st.Backend}, {"Interface", st.Interface}, {"Country", orDash(st.Country)},
			{"Connected", fmt.Sprintf("%v %v %v", orDash(fmt.Sprint(status["ssid"])), orDash(fmt.Sprint(status["ip"])), orDash(fmt.Sprint(status["signal"])))}})
		rows := [][]string{{"ID", "SSID", "SECURED"}}
		for _, n := range st.Networks {
			rows = append(rows, []string{n.ID, n.SSID, strconv.FormatBool(n.Secured)})
		}
		c.printf("\n")
		c.table(rows)
		return nil
	case "scan":
		var r map[string]any
		if _, err := m.postJSON("/manage/api/wifi", map[string]string{"action": "scan"}, &r); err != nil {
			return err
		}
		if c.json {
			c.printJSON(r)
			return nil
		}
		rows := [][]string{{"SSID", "SIGNAL", "FREQ", "SECURITY", "BSSID"}}
		if l, ok := r["networks"].([]any); ok {
			for _, x := range l {
				n, _ := x.(map[string]any)
				rows = append(rows, []string{fmt.Sprint(n["ssid"]), fmt.Sprint(n["signal"]), fmt.Sprint(n["freq"]), fmt.Sprint(n["security"]), fmt.Sprint(n["bssid"])})
			}
		}
		c.table(rows)
		return nil
	case "up", "down", "reset":
		if err := wantArgs(pos, 0, 0, "wifi "+sub); err != nil {
			return err
		}
		if sub != "up" {
			if err := c.confirm(*yes, "Wi-Fi "+sub+" can drop the board's Wi-Fi connection (and this session).", "yes"); err != nil {
				return err
			}
		}
		var r map[string]any
		if _, err := m.postJSON("/manage/api/wifi", map[string]string{"action": sub}, &r); err != nil {
			return err
		}
		if c.json {
			c.printJSON(r)
		} else {
			c.printf("%v\n", r["message"])
		}
		return nil
	}
	nets := []wifiSaveNetwork{}
	for _, n := range st.Networks {
		nets = append(nets, wifiSaveNetwork{ID: n.ID, SSID: n.SSID})
	}
	country := st.Country
	switch sub {
	case "add":
		if err := wantArgs(pos, 1, 1, "wifi add SSID [--open]"); err != nil {
			return err
		}
		psk := ""
		if !*open {
			if psk, err = c.readSecret("PSK for "+pos[0], c.env.stdinTTY, false); err != nil {
				return err
			}
		}
		nets = append(nets, wifiSaveNetwork{SSID: pos[0], PSK: psk})
	case "remove":
		if err := wantArgs(pos, 1, 1, "wifi remove SSID"); err != nil {
			return err
		}
		kept := nets[:0]
		removed := 0
		for _, n := range nets {
			if n.SSID == pos[0] || n.ID == pos[0] {
				removed++
				continue
			}
			kept = append(kept, n)
		}
		if removed == 0 {
			return fmt.Errorf("no configured network %q (gospot wifi show lists them)", pos[0])
		}
		nets = kept
	case "country":
		if err := wantArgs(pos, 1, 1, "wifi country CC"); err != nil {
			return err
		}
		country = strings.ToUpper(pos[0])
	default:
		return usagef("usage: gospot wifi show|scan|add|remove|country|up|down|reset")
	}
	var r map[string]any
	if _, err := m.postJSON("/manage/api/wifi", map[string]any{"action": "save", "revision": st.Revision, "country": country, "networks": nets}, &r); err != nil {
		return err
	}
	if c.json {
		c.printJSON(r)
	} else {
		c.printf("%v\n", r["message"])
		if note, ok := r["note"].(string); ok && note != "" {
			c.printf("%s\n", note)
		}
	}
	return nil
}

// --- profiles ----------------------------------------------------------------------

type cliProfileList struct {
	Limit    int              `json:"limit"`
	Controls []string         `json:"controls"`
	Active   *json.RawMessage `json:"active"`
	Profiles []profileSummary `json:"profiles"`
}

func findProfile(list []profileSummary, ref string) (profileSummary, error) {
	for _, p := range list {
		if p.ID == ref {
			return p, nil
		}
	}
	var hit []profileSummary
	for _, p := range list {
		if strings.EqualFold(p.Name, ref) {
			hit = append(hit, p)
		}
	}
	if len(hit) == 1 {
		return hit[0], nil
	}
	return profileSummary{}, fmt.Errorf("no profile %q (gospot profiles list)", ref)
}

func cliProfiles(c *cli, args []string) error {
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	a := newArgs()
	yes := a.flag("--yes", "-y")
	desc := a.value("--description")
	out := a.value("-o", "--output")
	name := a.value("--name")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	var list cliProfileList
	if err := m.getJSON("/manage/api/profiles", &list); err != nil {
		return err
	}
	post := func(body map[string]any, reply any) error {
		_, err := m.postJSON("/manage/api/profiles", body, reply)
		return err
	}
	switch sub {
	case "list":
		if err := wantArgs(pos, 0, 0, "profiles list"); err != nil {
			return err
		}
		if c.json {
			c.printJSON(list)
			return nil
		}
		active := ""
		if list.Active != nil {
			var a struct {
				ID       string `json:"id"`
				Modified bool   `json:"modified"`
			}
			_ = json.Unmarshal(*list.Active, &a)
			active = a.ID
			if a.Modified {
				active += "+"
			}
		}
		rows := [][]string{{"", "NAME", "PIN", "MODES", "FREQUENCY", "CONTROLS", "UPDATED", "ID"}}
		for _, p := range list.Profiles {
			mark := ""
			if strings.TrimSuffix(active, "+") == p.ID {
				mark = "*"
				if strings.HasSuffix(active, "+") {
					mark = "*+"
				}
			}
			pin := ""
			if p.Pinned {
				pin = "pin"
			}
			rows = append(rows, []string{mark, p.Name, pin, joinOr(p.Modes, "-"), orDash(p.Frequency), strconv.Itoa(p.Controls), p.Updated.UTC().Format("2006-01-02 15:04"), p.ID})
		}
		c.table(rows)
		return nil
	case "save":
		if err := wantArgs(pos, 1, 1, "profiles save NAME [--description D]"); err != nil {
			return err
		}
		var reply map[string]any
		if err := post(map[string]any{"action": "save", "name": pos[0], "description": *desc}, &reply); err != nil {
			return err
		}
		if c.json {
			c.printJSON(reply)
		} else {
			c.printf("Profile %q saved\n", pos[0])
		}
		return nil
	case "import":
		if err := wantArgs(pos, 1, 1, "profiles import FILE [--name N]"); err != nil {
			return err
		}
		b, err := readInput(c, pos[0], 8000)
		if err != nil {
			return err
		}
		var p map[string]any
		if err := json.Unmarshal(b, &p); err != nil {
			return fmt.Errorf("%s is not a GoSpot profile export", pos[0])
		}
		if *name != "" {
			p["name"] = *name
		}
		var reply map[string]any
		if err := post(map[string]any{"action": "import", "profile": p}, &reply); err != nil {
			return err
		}
		if c.json {
			c.printJSON(reply)
		} else {
			c.printf("Profile imported\n")
		}
		return nil
	}
	if len(pos) != 1 {
		return usagef("usage: gospot profiles %s NAME", sub)
	}
	p, err := findProfile(list.Profiles, pos[0])
	if err != nil {
		return err
	}
	switch sub {
	case "export":
		data, err := m.get("/manage/api/profiles/export?" + url.Values{"id": {p.ID}}.Encode())
		if err != nil {
			return err
		}
		if *out == "" || *out == "-" {
			_, err := c.env.stdout.Write(data)
			return err
		}
		if err := os.WriteFile(*out, data, 0o600); err != nil {
			return err
		}
		c.note("saved %s", *out)
		return nil
	case "delete":
		if err := c.confirm(*yes, "Delete the profile "+p.Name+"? (the radio settings are not changed)", "yes"); err != nil {
			return err
		}
		if err := post(map[string]any{"action": "delete", "id": p.ID}, nil); err != nil {
			return err
		}
		if c.json {
			c.printJSON(map[string]bool{"ok": true})
		} else {
			c.printf("Profile %q deleted\n", p.Name)
		}
		return nil
	case "pin", "unpin":
		var reply map[string]any
		if err := post(map[string]any{"action": "pin", "id": p.ID, "pinned": sub == "pin"}, &reply); err != nil {
			return err
		}
		if c.json {
			c.printJSON(reply)
		} else {
			c.printf("Profile %q %sned\n", p.Name, sub)
		}
		return nil
	case "update":
		return cliProfileUpdate(c, p, *yes, post)
	case "preview", "apply":
	default:
		return usagef("usage: gospot profiles list|save|preview|apply|update|pin|unpin|export|import|delete")
	}
	var pv struct {
		Revision string   `json:"revision"`
		Restart  bool     `json:"restart"`
		System   []string `json:"system"`
		Skipped  []string `json:"skipped"`
		Controls []struct {
			Control, From, To string
		} `json:"controls"`
		Changes []profileKeyChange `json:"changes"`
	}
	if err := post(map[string]any{"action": "preview", "id": p.ID}, &pv); err != nil {
		return err
	}
	if c.json && sub == "preview" {
		c.printJSON(pv)
		return nil
	}
	if !c.json {
		if len(pv.Controls) == 0 && len(pv.Changes) == 0 {
			c.printf("The configuration already matches %q\n", p.Name)
		} else {
			rows := [][]string{{"CONTROL", "FROM", "TO"}}
			for _, x := range pv.Controls {
				rows = append(rows, []string{x.Control, x.From, x.To})
			}
			c.table(rows)
			if len(pv.Skipped) > 0 {
				c.printf("Skipped (not shown on the page): %s\n", strings.Join(pv.Skipped, ", "))
			}
			if pv.Restart {
				c.printf("The radio services restart.\n")
			}
		}
	}
	if sub == "preview" {
		return nil
	}
	if len(pv.Controls) > 0 || len(pv.Changes) > 0 {
		if err := c.confirm(*yes, "Apply the profile "+p.Name+"?", "yes"); err != nil {
			return err
		}
	}
	var reply map[string]any
	if err := post(map[string]any{"action": "apply", "id": p.ID, "revision": pv.Revision}, &reply); err != nil {
		return err
	}
	if c.json {
		c.printJSON(reply)
		return nil
	}
	list2 := func(k string) []string {
		var out []string
		if l, ok := reply[k].([]any); ok {
			for _, x := range l {
				out = append(out, fmt.Sprint(x))
			}
		}
		return out
	}
	c.pairs([][2]string{{"Applied", p.Name}, {"Changed", joinOr(list2("changed"), "-")}, {"Restarted", joinOr(list2("restarted"), "-")}})
	return nil
}

// cliProfileUpdate stores the current Configuration values in a profile:
// the difference first (capture), then update with its revision.
func cliProfileUpdate(c *cli, p profileSummary, yes bool, post func(map[string]any, any) error) error {
	var cap struct {
		Revision string `json:"revision"`
		Controls []struct {
			Control, From, To string
		} `json:"controls"`
	}
	if err := post(map[string]any{"action": "capture", "id": p.ID}, &cap); err != nil {
		return err
	}
	if !c.json {
		if len(cap.Controls) == 0 {
			c.printf("The profile %q already holds the current settings\n", p.Name)
		} else {
			rows := [][]string{{"CONTROL", "IN PROFILE", "CURRENT"}}
			for _, x := range cap.Controls {
				rows = append(rows, []string{x.Control, x.From, x.To})
			}
			c.table(rows)
		}
	}
	if len(cap.Controls) > 0 {
		if err := c.confirm(yes, "Store the current settings in the profile "+p.Name+"?", "yes"); err != nil {
			return err
		}
	}
	var reply map[string]any
	if err := post(map[string]any{"action": "update", "id": p.ID, "revision": cap.Revision}, &reply); err != nil {
		return err
	}
	if c.json {
		c.printJSON(reply)
	} else {
		c.printf("Profile %q updated\n", p.Name)
	}
	return nil
}
