package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Reading commands of the CLI: the status panel needs no login; Live Logs,
// the link managers and the generic api command on /manage/ need sudo.

// --- status ------------------------------------------------------------------------

func cliStatus(c *cli, args []string) error {
	if err := wantArgs(args, 0, 0, "status"); err != nil {
		return err
	}
	d, err := c.dashboard()
	if err != nil {
		return err
	}
	var s Status
	if err := c.panelJSON("/api/status", &s); err != nil {
		return err
	}
	if c.json {
		c.printJSON(map[string]any{"dashboard": d, "status": s})
		return nil
	}
	rows := [][2]string{
		{"Host", fmt.Sprintf("%s (%s), GoSpot %s, controller %s", orDash(d.Hostname), orDash(d.Callsign), orDash(d.Version), orDash(d.Controller))},
	}
	var on, nets []string
	for _, m := range d.Modes {
		if m.State != "off" {
			on = append(on, m.Label)
		}
	}
	for _, n := range d.Networks {
		if n.State != "off" {
			nets = append(nets, n.Label+"="+cellWord(n.State))
		}
	}
	rows = append(rows, [2]string{"Modes", joinOr(on, "none")}, [2]string{"Networks", joinOr(nets, "none")})
	if d.TRX.Label != "" {
		rows = append(rows, [2]string{"Trx", d.TRX.Label})
	}
	if d.TX != "" || d.RX != "" {
		rows = append(rows, [2]string{"Frequency", "TX " + orDash(d.TX) + ", RX " + orDash(d.RX)})
	}
	if d.Firmware != "" {
		rows = append(rows, [2]string{"Modem firmware", d.Firmware + " (TCXO " + orDash(d.TCXO) + ")"})
	}
	rows = append(rows, [2]string{"Modem", s.Modem.State + ": " + s.Modem.Detail})
	if d.DMR != nil {
		slots := []string{}
		if d.DMR.TS1 {
			slots = append(slots, "TS1")
		}
		if d.DMR.TS2 {
			slots = append(slots, "TS2")
		}
		rows = append(rows, [2]string{"DMR", fmt.Sprintf("ID %s, CC %s, %s, masters %s", orDash(d.DMR.ID), orDash(d.DMR.CC),
			joinOr(slots, "no slot"), joinOr(d.DMR.Masters, "none"))},
			[2]string{"DMR master", s.Master.State + ": " + s.Master.Detail})
	}
	if d.Profile != nil {
		p := d.Profile.Name
		if d.Profile.Modified {
			p += " (modified)"
		}
		rows = append(rows, [2]string{"Profile", p})
	}
	if d.Monitor != nil {
		var down []string
		for _, m := range d.Monitor.Down {
			down = append(down, m.Mode)
		}
		rows = append(rows, [2]string{"Monitor", d.Monitor.Action + ", down: " + joinOr(down, "none")})
	}
	if d.Update != nil && d.Update.Version != "" {
		rows = append(rows, [2]string{"Update", d.Update.Version + " available (Update page or sudo apt upgrade)"})
	}
	c.pairs(rows)
	return nil
}

func cellWord(state string) string {
	switch state {
	case "on":
		return "ok"
	case "warn":
		return "warning"
	case "fail":
		return "failed"
	}
	return state
}

// --- heard -------------------------------------------------------------------------

func heardKey(r dashRow) string {
	return r.Time.Format(time.RFC3339Nano) + "\x00" + r.Mode + "\x00" + r.Callsign + "\x00" + r.Source
}

func heardRow(r dashRow) []string {
	call := r.Callsign
	if r.Suffix != "" {
		call += "/" + r.Suffix
	}
	dur := fmtNum(r.Duration, "s")
	if r.Live {
		dur = "on air"
	}
	if r.Note != "" {
		dur = r.Note
	}
	return []string{orDash(r.Clock), r.Mode, call, orDash(r.Name), r.Target, orDash(r.TargetName), r.Source,
		dur, fmtNum(r.Loss, "%"), fmtNum(r.BER, "%"), fmtNum(r.RSSI, "dBm")}
}

var heardHeader = []string{"TIME", "MODE", "CALLSIGN", "NAME", "TARGET", "TARGET NAME", "SRC", "DUR", "LOSS", "BER", "RSSI"}

func cliHeard(c *cli, args []string) error {
	a := newArgs()
	n := a.value("-n")
	follow := a.flag("-f", "--follow")
	local := a.flag("--local")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 0, 0, "heard [-n N] [-f] [--local]"); err != nil {
		return err
	}
	limit := 20
	if *n != "" {
		if limit, err = strconv.Atoi(*n); err != nil || limit < 1 || limit > 20 {
			return usagef("-n must be 1 to 20")
		}
	}
	rows := func(d *dashboard) []dashRow {
		list := d.Heard
		if *local {
			list = d.Local
		}
		return list
	}
	d, err := c.dashboard()
	if err != nil {
		return err
	}
	if !d.HeardReady {
		c.note("note: the status panel has not read the radio logs yet")
	}
	list := rows(d)
	if len(list) > limit {
		list = list[:limit]
	}
	if !*follow {
		if c.json {
			if list == nil {
				list = []dashRow{}
			}
			c.printJSON(list)
			return nil
		}
		out := [][]string{heardHeader}
		for _, r := range list {
			out = append(out, heardRow(r))
		}
		c.table(out)
		return nil
	}
	// Follow: print the rows oldest first, then every new row and the end of
	// every call that was on the air.
	seen := map[string]bool{}
	emit := func(r dashRow) {
		if c.json {
			c.printJSONLine(r)
			return
		}
		c.printf("%s\n", strings.Join(heardRow(r), "  "))
	}
	if !c.json {
		c.printf("%s\n", strings.Join(heardHeader, "  "))
	}
	for i := len(list) - 1; i >= 0; i-- {
		emit(list[i])
		seen[heardKey(list[i])] = !list[i].Live
	}
	for c.env.pause(time.Second) {
		d, err := c.dashboard()
		if err != nil {
			c.note("gospot: %v", err)
			continue
		}
		cur := rows(d)
		for i := len(cur) - 1; i >= 0; i-- {
			r := cur[i]
			done, known := seen[heardKey(r)]
			if !known || (!done && !r.Live) {
				emit(r)
				seen[heardKey(r)] = !r.Live
			}
		}
	}
	return nil
}

// --- log ---------------------------------------------------------------------------

func cliLog(c *cli, args []string) error {
	a := newArgs()
	follow := a.flag("-f", "--follow")
	day := a.value("--day")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 0, 1, "log [SOURCE] [-f] [--day YYYY-MM-DD]"); err != nil {
		return err
	}
	m, err := c.management()
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		var list liveLogSourceReply
		if err := m.getJSON("/manage/api/livelog/sources", &list); err != nil {
			return err
		}
		if c.json {
			c.printJSON(list)
			return nil
		}
		rows := [][]string{{"SOURCE", "LABEL", "KIND", "AVAILABLE", "SERVICE"}}
		for _, s := range list.Sources {
			avail := "yes"
			if !s.Available {
				avail = "no (" + s.Reason + ")"
			}
			svc := "-"
			if s.Running != nil {
				svc = map[bool]string{true: "running", false: "stopped"}[*s.Running]
			}
			id := s.ID
			if s.ID == list.Default {
				id += " *"
			}
			rows = append(rows, []string{id, s.Label, s.Kind, avail, svc})
		}
		c.table(rows)
		return nil
	}
	if *follow && *day != "" {
		return usagef("--day and -f cannot be combined")
	}
	q := url.Values{"source": {pos[0]}}
	if *day != "" {
		q.Set("day", *day)
	}
	var r tailReply
	if err := m.getJSON("/manage/api/livelog?"+q.Encode(), &r); err != nil {
		return err
	}
	show := func(r tailReply) {
		if c.json {
			c.printJSONLine(map[string]any{"source": pos[0], "data": r.Data})
			return
		}
		io.WriteString(c.env.stdout, maskedText([]byte(r.Data)))
	}
	show(r)
	for *follow && c.env.pause(2*time.Second) {
		q := url.Values{"source": {pos[0]}}
		if r.Cursor != "" {
			q.Set("cursor", r.Cursor)
		} else {
			q.Set("offset", strconv.FormatInt(r.Offset, 10))
		}
		var next tailReply
		if err := m.getJSON("/manage/api/livelog?"+q.Encode(), &next); err != nil {
			var h *cliHTTPError
			if errors.As(err, &h) && h.Status == 410 { // journal cursor gone: start again
				r = tailReply{}
				continue
			}
			return err
		}
		if next.Data != "" {
			show(next)
		}
		if next.Cursor == "" && r.Cursor != "" {
			next.Cursor = r.Cursor
		}
		r = next
	}
	return nil
}

// --- links -------------------------------------------------------------------------

type cliLinkRow struct {
	Mode  string `json:"mode"`
	Code  string `json:"code,omitempty"`
	Link  string `json:"link"`
	State string `json:"state,omitempty"`
}

func dashboardLinks(d *dashboard) []cliLinkRow {
	state := map[string]string{}
	for _, n := range d.Networks {
		state[strings.TrimSuffix(n.Label, " Net")] = n.State
	}
	var out []cliLinkRow
	if d.DMR != nil {
		link := joinOr(d.DMR.Masters, "none")
		if !d.DMR.Network {
			link = "network off"
		}
		out = append(out, cliLinkRow{"DMR", d.DMR.CC, link, state["DMR"]})
	}
	if d.DStar != nil {
		out = append(out, cliLinkRow{"D-Star", d.DStar.RPT1, orDash(d.DStar.IRC), state["D-Star"]})
	}
	if d.DStarInfo != nil {
		for _, l := range d.DStarInfo.Links {
			link := strings.TrimSpace(l.Linked + " " + l.Mode)
			if l.Status != "" {
				link += " (" + l.Status + ")"
			}
			out = append(out, cliLinkRow{"D-Star " + strings.TrimSpace(l.Radio), "", orDash(link), ""})
		}
	}
	for _, m := range []struct {
		name string
		l    *dashLink
	}{{"YSF", d.YSF}, {"P25", d.P25}, {"NXDN", d.NXDN}, {"M17", d.M17}} {
		if m.l != nil {
			out = append(out, cliLinkRow{m.name, m.l.Code, m.l.Link, state[m.name]})
		}
	}
	if d.POCSAG != nil {
		out = append(out, cliLinkRow{"POCSAG", d.POCSAG.TX, d.POCSAG.Master, state["POCSAG"]})
	}
	return out
}

func cliLinks(c *cli, args []string) error {
	a := newArgs()
	managers := a.flag("--managers")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 0, 0, "links [--managers]"); err != nil {
		return err
	}
	d, err := c.dashboard()
	if err != nil {
		return err
	}
	links := dashboardLinks(d)
	if links == nil {
		links = []cliLinkRow{}
	}
	var mg linksReply
	if *managers {
		m, err := c.management()
		if err != nil {
			return err
		}
		if err := m.getJSON("/manage/api/links", &mg); err != nil {
			return err
		}
	}
	if c.json {
		out := map[string]any{"links": links}
		if *managers {
			out["managers"] = mg
		}
		c.printJSON(out)
		return nil
	}
	rows := [][]string{{"MODE", "CODE", "LINK", "STATE"}}
	for _, l := range links {
		rows = append(rows, []string{l.Mode, orDash(l.Code), orDash(l.Link), orDash(cellWord(l.State))})
	}
	c.table(rows)
	if !*managers {
		return nil
	}
	c.printf("\n")
	if mg.BM != nil {
		c.printf("BrandMeister %s (%s): static %s; dynamic %s\n", mg.BM.Master, mg.BM.ID,
			joinOr(mg.BM.Static, "none"), joinOr(mg.BM.Dynamic, "none"))
		if mg.BM.Error != "" {
			c.printf("  %s\n", mg.BM.Error)
		}
	}
	if mg.TGIF != nil {
		b, _ := json.Marshal(mg.TGIF)
		c.printf("TGIF %s\n", b)
	}
	for _, lm := range mg.Managers {
		c.printf("%s manager: linked %s (%d targets; gospot link %s TARGET)\n", lm.Mode, orDash(lm.Selected), len(lm.Options), lm.Mode)
	}
	if mg.BM == nil && mg.TGIF == nil && len(mg.Managers) == 0 {
		c.printf("No link manager applies (enable a network and its remote commands)\n")
	}
	return nil
}

// --- service -----------------------------------------------------------------------

func cliService(c *cli, args []string) error {
	if len(args) == 0 {
		return usagef("usage: gospot service list | start|stop|restart UNIT")
	}
	switch args[0] {
	case "list":
		if err := wantArgs(args[1:], 0, 0, "service list"); err != nil {
			return err
		}
		if err := c.load(); err != nil {
			return err
		}
		// The same query as the System Information page (/manage/api/system).
		list := systemServices(c.env.ctx, c.env.run)
		if c.json {
			c.printJSON(list)
			return nil
		}
		rows := [][]string{{"SERVICE", "STATE"}}
		for _, s := range list {
			rows = append(rows, []string{s.Name, s.State})
		}
		c.table(rows)
		return nil
	case "start", "stop", "restart":
		return errors.New("service " + args[0] + " is not available: the management API has no route to start, stop or restart a service " +
			"(the dashboard restarts services only as part of a configuration change); see docs/CLI.md")
	}
	return usagef("usage: gospot service list | start|stop|restart UNIT")
}

// --- version -----------------------------------------------------------------------

func cliVersion(c *cli, args []string) error {
	if err := wantArgs(args, 0, 0, "version"); err != nil {
		return err
	}
	out := map[string]string{"cli": dashboardVersion}
	if err := c.load(); err == nil {
		if d, err := c.dashboard(); err == nil {
			out["panel"], out["release"] = d.Version, d.Release
		}
	}
	if c.json {
		c.printJSON(out)
		return nil
	}
	rows := [][2]string{{"gospot", out["cli"]}}
	if v, ok := out["panel"]; ok {
		rows = append(rows, [2]string{"gospot-panel", v})
		if out["release"] != "" {
			rows = append(rows, [2]string{"release", out["release"]})
		}
	} else {
		rows = append(rows, [2]string{"gospot-panel", "not reachable"})
	}
	c.pairs(rows)
	return nil
}

// --- api ---------------------------------------------------------------------------

func cliAPI(c *cli, args []string) error {
	a := newArgs()
	method := a.value("-X", "--method")
	data := a.value("--data", "-d")
	pos, err := a.parse(args)
	if err != nil {
		return err
	}
	if err := wantArgs(pos, 1, 1, "api [-X GET|POST] PATH [--data FILE|-]"); err != nil {
		return err
	}
	path := pos[0]
	u, err := url.Parse(path)
	if err != nil || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || u.Scheme != "" || u.Host != "" {
		return usagef("PATH must be an absolute path such as /api/dashboard")
	}
	verb := strings.ToUpper(*method)
	if verb == "" {
		verb = "GET"
		if *data != "" {
			verb = "POST"
		}
	}
	if verb != "GET" && verb != "POST" {
		return usagef("-X must be GET or POST")
	}
	manage := strings.HasPrefix(path, "/manage")
	var body []byte
	if verb == "POST" {
		if !manage {
			return usagef("only /manage/... routes take POST")
		}
		if *data == "" {
			return usagef("POST needs --data FILE or --data - (JSON from stdin)")
		}
		if body, err = readInput(c, *data, 8192); err != nil {
			return err
		}
		if !json.Valid(body) {
			return usagef("the --data body is not JSON")
		}
	}
	var reply []byte
	if manage {
		m, err := c.management()
		if err != nil {
			return err
		}
		if verb == "POST" {
			var out json.RawMessage
			if _, err := m.post(path, "application/json", body, &out); err != nil {
				return err
			}
			reply = out
		} else if reply, err = m.get(path); err != nil {
			return err
		}
	} else if reply, err = c.panelGet(path); err != nil {
		return err
	}
	return c.printReply(reply)
}

// printReply prints a JSON reply masked; text masked; binary refused.
func (c *cli) printReply(reply []byte) error {
	var v any
	if len(bytes.TrimSpace(reply)) == 0 {
		if c.json {
			c.printJSON(map[string]bool{"ok": true})
		}
		return nil
	}
	if json.Unmarshal(reply, &v) == nil {
		c.printJSON(v)
		return nil
	}
	if bytes.IndexByte(reply, 0) >= 0 {
		return errors.New("the reply is binary; use a dedicated command (for example gospot backup)")
	}
	if c.json {
		c.printJSON(map[string]string{"text": string(reply)})
		return nil
	}
	io.WriteString(c.env.stdout, maskedText(reply))
	return nil
}

// readInput reads a file name or "-" (stdin), at most limit bytes.
func readInput(c *cli, name string, limit int64) ([]byte, error) {
	var r io.Reader
	if name == "-" {
		r = c.env.stdin
	} else {
		f, err := os.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", name, limit)
	}
	return b, nil
}

// --- hoseline ----------------------------------------------------------------------

func cliHoseline(c *cli, args []string) error {
	if err := wantArgs(args, 1, 1, "hoseline TG"); err != nil {
		return err
	}
	tg, err := strconv.Atoi(args[0])
	if err != nil || !hoselineTGPattern.MatchString(args[0]) || tg < hoselineMinTG || tg > hoselineMaxTG {
		return usagef("TG must be a talkgroup %d to %d", hoselineMinTG, hoselineMaxTG)
	}
	if c.env.stdoutTTY {
		return usagef("hoseline writes 8 kHz mu-law audio to stdout: pipe it to a player, e.g. gospot hoseline %d | aplay -t raw -f MU_LAW -r 8000", tg)
	}
	if err := c.load(); err != nil {
		return err
	}
	origin := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(cfgOperatorPort))
	ctx, cancel := context.WithTimeout(c.env.ctx, 10*time.Second)
	conn, err := wsDial(ctx, "ws"+strings.TrimPrefix(origin, "http")+"/api/hoseline?tg="+args[0], origin, "", nil, 64<<10)
	cancel()
	if err != nil {
		var h *wsHandshakeError
		if errors.As(err, &h) {
			switch h.Status {
			case 400:
				return fmt.Errorf("talkgroup %d is not offered (see gospot api /api/hoseline/groups)", tg)
			case 503:
				return errors.New("all Hoseline listener slots are in use (HOSELINE_MAX_LISTENERS)")
			}
			return fmt.Errorf("the operator page refused the Hoseline relay: HTTP %d", h.Status)
		}
		return fmt.Errorf("the operator page (gospot-stage) does not answer on port %d", cfgOperatorPort)
	}
	stop := context.AfterFunc(c.env.ctx, func() { conn.close(1000, "") })
	defer stop()
	defer conn.close(1000, "")
	for {
		op, payload, err := conn.readMessage()
		if err != nil {
			if c.env.ctx.Err() != nil {
				return nil
			}
			return errors.New("the Hoseline relay closed")
		}
		switch op {
		case 2:
			if _, err := c.env.stdout.Write(payload); err != nil {
				return nil // the player went away
			}
		case 1:
			var ev hoselineEvent
			if json.Unmarshal(payload, &ev) != nil {
				continue
			}
			if c.json {
				b, _ := json.Marshal(ev)
				fmt.Fprintln(c.env.stderr, string(b))
			} else {
				switch ev.Type {
				case "listening":
					c.note("listening to TG %d", tg)
				case "start":
					c.note("call from %v", ev.Source)
				case "end":
					c.note("call ended")
				}
			}
			if ev.Type == "error" {
				return errors.New("Hoseline: " + ev.Message)
			}
		}
	}
}

// --- doctor ------------------------------------------------------------------------

type cliCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail, skip
	Detail string `json:"detail"`
}

func cliDoctor(c *cli, args []string) error {
	if err := wantArgs(args, 0, 0, "doctor"); err != nil {
		return err
	}
	if err := c.load(); err != nil {
		return err
	}
	checks := doctorChecks(c)
	if c.json {
		c.printJSON(map[string]any{"checks": checks})
	} else {
		rows := [][]string{{"CHECK", "STATUS", "DETAIL"}}
		for _, ch := range checks {
			rows = append(rows, []string{ch.Name, strings.ToUpper(ch.Status), ch.Detail})
		}
		c.table(rows)
	}
	for _, ch := range checks {
		if ch.Status == "fail" {
			if !c.json {
				c.note("gospot: doctor found problems")
			}
			return errReported
		}
	}
	return nil
}

// hostFilesHint: the command that runs the host-file update now (the unit of
// gospot-radio; it skips a run within HOSTFILES_MIN_INTERVAL of the last check).
const hostFilesHint = "sudo systemctl start gospot-hostfiles.service"

// unitEnabled: whether systemd starts the unit at boot (systemctl is-enabled;
// it exits nonzero for a disabled unit, so only its answer counts).
func unitEnabled(c *cli, unit string) bool { return systemdUnitEnabled(c.env.ctx, c.env.run, unit) }

// markerModem is [Modem] Hardware of a controller marker; exists is false
// when the marker does not exist. A marker that cannot be read (gospot doctor
// without sudo on a 0600 marker) counts as naming a modem.
func markerModem(path string) (hardware string, exists bool) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false
	case err != nil:
		return "unknown", true
	}
	return parseINI(bytes.NewReader(b)).get("Modem", "Hardware"), true
}

func doctorChecks(c *cli) []cliCheck {
	var out []cliCheck
	add := func(name, status, format string, a ...any) {
		out = append(out, cliCheck{name, status, fmt.Sprintf(format, a...)})
	}
	ctx := c.env.ctx
	now := c.env.now()

	// The status panel, the modem and the DMR master.
	var st Status
	d, derr := c.dashboard()
	serr := c.panelJSON("/api/status", &st)
	if derr != nil || serr != nil {
		add("status panel", "fail", "%v", errors.Join(derr, serr))
	} else {
		add("status panel", "ok", "gospot-panel %s answers on port %d", d.Version, cfgPanelPort)
		// notEnabled: MMDVMHost is not running and nothing says it should
		// (a new board): the radio checks are skipped, not failed.
		notEnabled := ""
		switch {
		case d.Controller == "none":
			add("modem", "warn", "no controller configured (Configuration > Control Software)")
		case d.Controller == "dstarrepeater":
			add("modem", "skip", "the controller is D-StarRepeater; this check reads MMDVMHost")
		case st.Modem.State == "up":
			add("modem", "ok", "%s", st.Modem.Detail)
		case st.Modem.State == "unknown":
			add("modem", "warn", "%s", st.Modem.Detail)
		case strings.HasPrefix(st.Modem.Source, "process:"):
			// MMDVMHost is not running: a fault only when it should run.
			// The seeded marker has no Radio/Modem Type (issue #28): the
			// radio is configured once one is chosen (issue #30).
			enabled := unitEnabled(c, modemUnit)
			hardware, marker := markerModem(markerMMDVMHost)
			modesOn := false
			for _, m := range d.Modes {
				modesOn = modesOn || m.State != "off"
			}
			last := ""
			if enabled || modesOn {
				if e := modemLastError(ctx, c.env.run, now); e != "" {
					last = "; last error: " + e
				}
			}
			switch {
			case marker && hardware == "" && modesOn:
				add("modem", "fail", "%s: modes are on but no Radio/Modem Type is chosen "+
					"(Configuration > General Configuration: choose the modem and Apply)%s", st.Modem.Detail, last)
			case enabled:
				add("modem", "fail", "%s (%s is enabled%s; see sudo gospot log mmdvmhost)", st.Modem.Detail, modemUnit, last)
			case marker && hardware != "":
				add("modem", "fail", "%s (%s is configured but not enabled: sudo systemctl enable --now %s)",
					st.Modem.Detail, filepath.Base(markerMMDVMHost), modemUnit)
			default:
				notEnabled = "radio not enabled yet (Configuration > Apply)"
				add("modem", "skip", "%s", notEnabled)
			}
		default:
			add("modem", "fail", "%s", st.Modem.Detail)
		}
		if notEnabled != "" {
			add("DMR master", "skip", "%s", notEnabled)
		} else if d.DMR == nil || !d.DMR.Network || st.Master.State == "off" {
			add("DMR master", "skip", "DMR network is off")
		} else if st.Master.State == "up" {
			add("DMR master", "ok", "logged in: %s", joinOr(d.DMR.Masters, "-"))
		} else {
			add("DMR master", map[bool]string{true: "warn", false: "fail"}[st.Master.State == "unknown"], "%s", st.Master.Detail)
		}
		var bad []string
		for _, n := range d.Networks {
			if n.State == "fail" || n.State == "warn" {
				bad = append(bad, n.Label+"="+cellWord(n.State))
			}
		}
		if len(bad) > 0 {
			add("networks", "warn", "%s", strings.Join(bad, ", "))
		} else {
			add("networks", "ok", "every enabled network is up")
		}
	}

	// Services.
	var failed []string
	for _, s := range systemServices(ctx, c.env.run) {
		if s.State == "failed" {
			failed = append(failed, s.Name)
		}
	}
	if len(failed) > 0 {
		add("services", "fail", "failed: %s", strings.Join(failed, ", "))
	} else {
		add("services", "ok", "no failed service")
	}

	// Network and DNS.
	if addrs := systemAddresses(); len(addrs) == 0 {
		add("network", "fail", "no network address (cable, Wi-Fi?)")
	} else {
		add("network", "ok", "addresses %s", strings.Join(addrs, ", "))
	}
	if host := hostOf(c.settings["HOSTFILES_BASE_URL"]); host != "" {
		lctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		ips, err := c.env.lookupHost(lctx, host)
		cancel()
		if err != nil || len(ips) == 0 {
			add("DNS", "fail", "cannot resolve %s", host)
		} else {
			add("DNS", "ok", "%s resolves", host)
		}
	}

	// Host files: gospot-hostfiles.service runs HostFilesUpdate.sh (its timers
	// fetch missing files a minute after boot, the rest once a day).
	for _, name := range []string{"DMR_Hosts.txt", "DMRIds.dat"} {
		p := filepath.Join(gospotHostsDir, name)
		fi, err := os.Stat(p)
		switch {
		case err != nil:
			add("host files", "fail", "%s missing (%s)", name, hostFilesHint)
		case now.Sub(fi.ModTime()) > 7*24*time.Hour:
			add("host files", "warn", "%s is %d days old (%s)", name, int(now.Sub(fi.ModTime()).Hours()/24), hostFilesHint)
		default:
			add("host files", "ok", "%s updated %s", name, fi.ModTime().UTC().Format("2006-01-02 15:04 UTC"))
		}
	}

	// Disk.
	if u := systemRootDisk(c.env.statfs); u == nil || u.Total == 0 {
		add("disk", "warn", "cannot read the root file system")
	} else {
		pct := float64(u.Used) * 100 / float64(u.Total)
		status := "ok"
		if pct >= 95 {
			status = "fail"
		} else if pct >= 85 {
			status = "warn"
		}
		add("disk", status, "root %.0f%% used, %d MiB free", pct, u.Available>>20)
	}

	// Clock.
	tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	sync, err := c.env.run(tctx, "timedatectl", "show", "--property=NTPSynchronized", "--value")
	cancel()
	switch v := strings.TrimSpace(string(sync)); {
	case now.Year() < 2024:
		add("clock", "fail", "the clock says %s", now.UTC().Format(time.RFC3339))
	case err == nil && v == "yes":
		add("clock", "ok", "synchronised, %s", now.UTC().Format("2006-01-02 15:04:05 UTC"))
	case err == nil && v == "no":
		add("clock", "warn", "not synchronised (NTP), %s", now.UTC().Format("2006-01-02 15:04:05 UTC"))
	default:
		add("clock", "skip", "timedatectl unavailable, %s", now.UTC().Format("2006-01-02 15:04:05 UTC"))
	}

	// Errors in the logs of the last 24 hours.
	jctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	jout, jerr := c.env.run(jctx, "journalctl", "--since=-24h", "--priority=err", "--quiet", "--no-pager", "--output=short-iso")
	cancel()
	switch {
	case jerr != nil && len(jout) == 0:
		add("journal", "skip", "journalctl unavailable")
	case c.env.euid != 0 && len(bytes.TrimSpace(jout)) == 0:
		add("journal", "skip", "run with sudo to read the system journal")
	default:
		lines := nonEmptyLines(string(jout))
		if len(lines) == 0 {
			add("journal", "ok", "no errors in the last 24 hours")
		} else {
			add("journal", "warn", "%d error lines in the last 24 hours, last: %s", len(lines), maskedText([]byte(lines[len(lines)-1])))
		}
	}
	if radioLogSource == "files" {
		n, last := radioLogErrors(now)
		if n == 0 {
			add("radio logs", "ok", "no E:/F: lines in the last 24 hours")
		} else {
			add("radio logs", "warn", "%d E:/F: lines in the last 24 hours, last: %s", n, maskedText([]byte(last)))
		}
	}
	// File logging of the radio programs in use (issue #26).
	problems, checked, unreadable := radioLogLevelProblems(ctx, c.env.run)
	switch {
	case len(problems) > 0:
		var parts []string
		for _, p := range problems {
			parts = append(parts, p.Label+": "+p.Issue)
		}
		add("radio logging", "warn", "%s; set [Log] FileLevel=1 and FilePath=%s (Expert > Quick Edit) and restart it",
			strings.Join(parts, ", "), gospotLogDir)
	case checked == 0 && unreadable > 0:
		add("radio logging", "skip", "run with sudo to read the radio configurations")
	case checked == 0:
		add("radio logging", "skip", "no radio program in use")
	default:
		add("radio logging", "ok", "%d radio programs in use log to %s", checked, gospotLogDir)
	}
	if d != nil && d.Monitor != nil && len(d.Monitor.Down) > 0 {
		var down []string
		for _, m := range d.Monitor.Down {
			down = append(down, m.Mode)
		}
		add("monitor", "warn", "reported down: %s", strings.Join(down, ", "))
	}
	return out
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// radioLogErrors counts MMDVMHost and DMRGateway error lines ("E:", "F:") of
// the last 24 hours in today's and yesterday's daily files.
func radioLogErrors(now time.Time) (int, string) {
	n, last := 0, ""
	since := now.Add(-24 * time.Hour).UTC().Format("2006-01-02 15:04:05")
	for _, prefix := range []string{"MMDVM", "DMRGateway"} {
		for _, day := range []time.Time{now.Add(-24 * time.Hour), now} {
			p := filepath.Join(gospotLogDir, prefix+"-"+day.UTC().Format("2006-01-02")+".log")
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			for _, line := range strings.Split(string(b), "\n") {
				if (strings.HasPrefix(line, "E: ") || strings.HasPrefix(line, "F: ")) && len(line) > 22 && line[3:22] >= since {
					n++
					last = line
				}
			}
		}
	}
	return n, last
}
