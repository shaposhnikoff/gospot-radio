package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A board with DMR through DMRGateway and YSF enabled.
const monitorHost = "[General]\nCallsign=UT3UDX\n[DMR]\nEnable=1\n[DMR Network]\nEnable=1\nAddress=127.0.0.1\n" +
	"[System Fusion]\nEnable=1\n[System Fusion Network]\nEnable=1\n[P25]\nEnable=0\n[P25 Network]\nEnable=0\n"

type monitorRig struct {
	m        *monitor
	now      time.Time
	procs    map[string]bool
	login    map[string]int
	host     string
	stamp    string
	restarts []string
	fail     bool
	logs     []string
	// The controller entry (issue #30): mmdvmhost.service enabled, its last error.
	unitOff bool
	lastErr string
	errRuns int
}

func newMonitorRig(t *testing.T, cfg monitorSettings) *monitorRig {
	t.Helper()
	r := &monitorRig{now: time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC), host: monitorHost, stamp: "a",
		procs: map[string]bool{"MMDVMHost": true, "DMRGateway": true, "YSFGateway": true}, login: map[string]int{}}
	if cfg.interval == 0 {
		cfg = monitorSettings{enable: true, interval: 10 * time.Second, grace: 60 * time.Second, window: time.Hour,
			failAfter: 3, restartLimit: 3, action: "restart"}
	}
	r.m = &monitor{cfg: cfg, modes: map[string]*monitorMode{},
		now: func() time.Time { return r.now },
		inputs: func() dashInputs {
			return dashInputs{host: parseINI(strings.NewReader(r.host)), procs: r.procs, login: r.login, controller: "mmdvmhost"}
		},
		stamp: func() string { return r.stamp },
		restart: func(_ context.Context, p string) error {
			r.restarts = append(r.restarts, p)
			if r.fail {
				return errors.New("exit status 1")
			}
			return nil
		},
		logf:    func(f string, a ...any) { r.logs = append(r.logs, fmt.Sprintf(f, a...)) },
		enabled: func(_ context.Context, unit string) bool { return unit == modemUnit && !r.unitOff },
		lastError: func(context.Context, time.Time) string {
			r.errRuns++
			return r.lastErr
		},
	}
	r.m.quietUntil, r.m.lastStamp = r.now.Add(cfg.grace), r.stamp
	return r
}

// tick advances one interval and runs a check.
func (r *monitorRig) tick() monitorState {
	r.now = r.now.Add(r.m.cfg.interval)
	return r.m.step(context.Background())
}

func (r *monitorRig) mode(st monitorState, label string) monitorMode {
	for _, m := range st.Modes {
		if m.Mode == label {
			return m
		}
	}
	return monitorMode{}
}

func TestMonitorRestartsAGatewayAfterThreeRedChecks(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{})
	r.procs["YSFGateway"] = false
	// The first minute after the start only shows the colour.
	for i := 0; i < 5; i++ {
		st := r.tick()
		if y := r.mode(st, "YSF"); y.State != "fail" || y.Down || st.Paused == "" || y.Since != nil {
			t.Fatalf("grace check %d: %+v paused=%q", i, y, st.Paused)
		}
	}
	r.tick()
	r.tick()
	if len(r.restarts) != 0 || r.mode(r.m.state, "YSF").Down {
		t.Fatalf("down before MONITOR_FAIL_AFTER checks: %v", r.restarts)
	}
	st := r.tick()
	y := r.mode(st, "YSF")
	if !slices.Equal(r.restarts, []string{"YSFGateway"}) || !y.Down || y.Restarts != 1 || y.LastAction != "restarted YSFGateway" ||
		y.Process != "YSFGateway" || y.Since == nil {
		t.Fatalf("after the third red check: %v %+v", r.restarts, y)
	}
	// DMR stayed green and was never touched.
	if d := r.mode(st, "DMR"); d.State != "on" || d.Down {
		t.Fatalf("DMR: %+v", d)
	}
	// Disabled P25 is off, not checked.
	if p := r.mode(st, "P25"); p.State != "off" {
		t.Fatalf("P25: %+v", p)
	}
	// The gateway comes back: up again, logged once.
	r.procs["YSFGateway"] = true
	if y := r.mode(r.tick(), "YSF"); y.State != "on" || y.Down || y.Since != nil {
		t.Fatalf("recovered: %+v", y)
	}
	logs := strings.Join(r.logs, "\n")
	for _, want := range []string{"YSF Net down since 12:01:00: YSFGateway is not running", "YSF Net: restarted YSFGateway (1 in the last 1h0m0s)", "YSF Net is up again"} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
}

func TestMonitorRestartBudgetThenOperatorNeeded(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, grace: 20 * time.Second,
		window: 10 * time.Minute, failAfter: 2, restartLimit: 2, action: "restart"})
	r.procs["YSFGateway"] = false
	for i := 0; i < 40; i++ {
		r.tick()
	}
	if !slices.Equal(r.restarts, []string{"YSFGateway", "YSFGateway"}) {
		t.Fatalf("restarts within the budget: %v", r.restarts)
	}
	y := r.mode(r.m.state, "YSF")
	if !strings.HasPrefix(y.LastAction, "restart limit reached (2 per 10m0s): operator needed") || y.Restarts != 2 {
		t.Fatalf("after the budget: %+v", y)
	}
	if n := strings.Count(strings.Join(r.logs, "\n"), "operator needed"); n != 1 {
		t.Fatalf("operator-needed logged %d times", n)
	}
	// Once the window has passed the budget is free again.
	for i := 0; i < 60; i++ {
		r.tick()
	}
	if len(r.restarts) < 3 {
		t.Fatalf("no restart after the window: %v", r.restarts)
	}
}

func TestMonitorNotifyNeverRestarts(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 3, restartLimit: 3, action: "notify"})
	r.procs["YSFGateway"] = false
	var st monitorState
	for i := 0; i < 10; i++ {
		st = r.tick()
	}
	y := r.mode(st, "YSF")
	if len(r.restarts) != 0 || !y.Down || y.LastAction != "reported (MONITOR_ACTION=notify)" || st.Action != "notify" {
		t.Fatalf("notify: %v %+v", r.restarts, y)
	}
}

func TestMonitorDMRLoginFailureRestartsTheGatewayOrHost(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 3, restartLimit: 3, action: "restart"})
	r.login[masterUnit] = -1 // DMRGateway runs, the master login failed: amber
	for i := 0; i < 3; i++ {
		r.tick()
	}
	if d := r.mode(r.m.state, "DMR"); d.State != "warn" || !slices.Equal(r.restarts, []string{"DMRGateway"}) {
		t.Fatalf("amber DMR: %+v %v", d, r.restarts)
	}
	if !strings.Contains(strings.Join(r.logs, "\n"), "DMR Net down since 12:00:10: the DMR master login failed") {
		t.Fatalf("log: %v", r.logs)
	}
	// MMDVMHost talking to the master directly: the host is restarted.
	r2 := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 1, restartLimit: 3, action: "restart"})
	r2.host = strings.Replace(monitorHost, "Address=127.0.0.1", "Address=203.0.113.5", 1)
	r2.procs["MMDVMHost"] = false
	r2.tick()
	if !slices.Contains(r2.restarts, "MMDVMHost") {
		t.Fatalf("direct DMR: %v", r2.restarts)
	}
}

// Issue #30: MMDVMHost itself is watched while a mode is on and its unit is
// enabled; the outage carries its last error line.
func TestMonitorWatchesTheController(t *testing.T) {
	cfg := monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 3, restartLimit: 3, action: "restart"}
	r := newMonitorRig(t, cfg)
	if c := r.mode(r.tick(), monitorController); c.State != "on" || c.Down {
		t.Fatalf("running: %+v", c)
	}
	r.procs["MMDVMHost"] = false
	r.lastErr = "MMDVMHost: UARTController.cpp:237: Assertion `!device.empty()' failed."
	var st monitorState
	for i := 0; i < 3; i++ {
		st = r.tick()
	}
	c := r.mode(st, monitorController)
	if c.State != "fail" || !c.Down || c.Process != "MMDVMHost" || c.LastError != r.lastErr || c.LastAction != "restarted MMDVMHost" {
		t.Fatalf("down: %+v", c)
	}
	// DMR goes through DMRGateway, which runs: only the controller restarted MMDVMHost.
	if !slices.Equal(r.restarts, []string{"MMDVMHost"}) {
		t.Fatalf("restarts: %v", r.restarts)
	}
	if !strings.Contains(strings.Join(r.logs, "\n"), "monitor: MMDVMHost down since 12:00:20: MMDVMHost is not running; last error: "+r.lastErr) {
		t.Fatalf("log: %v", r.logs)
	}
	if r.errRuns != 1 {
		t.Fatalf("last error read %d times in 30 s", r.errRuns)
	}
	for i := 0; i < 6; i++ {
		r.tick()
	}
	if r.errRuns != 2 {
		t.Fatalf("last error read %d times in 90 s, want once a minute", r.errRuns)
	}
	// Running again: up, the error is gone.
	r.procs["MMDVMHost"] = true
	if c := r.mode(r.tick(), monitorController); c.State != "on" || c.Down || c.LastError != "" {
		t.Fatalf("up again: %+v", c)
	}
	// Not an outage: the unit not enabled, a calibration, every mode off.
	for name, setup := range map[string]func(r *monitorRig){
		"unit not enabled": func(r *monitorRig) { r.unitOff = true },
		"calibration":      func(r *monitorRig) { r.procs["MMDVMCal"] = true },
		"modes off": func(r *monitorRig) {
			r.host = strings.NewReplacer("[DMR]\nEnable=1", "[DMR]\nEnable=0", "[System Fusion]\nEnable=1", "[System Fusion]\nEnable=0").Replace(monitorHost)
		},
	} {
		r := newMonitorRig(t, cfg)
		r.procs["MMDVMHost"] = false
		setup(r)
		for i := 0; i < 5; i++ {
			st = r.tick()
		}
		if c := r.mode(st, monitorController); c.State != "off" || c.Down || slices.Contains(r.restarts, "MMDVMHost") {
			t.Fatalf("%s: %+v %v", name, c, r.restarts)
		}
	}
	// MMDVMHost talking to the master directly: one restart per check.
	r = newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 1, restartLimit: 3, action: "restart"})
	r.host = strings.Replace(monitorHost, "Address=127.0.0.1", "Address=203.0.113.5", 1)
	r.procs["MMDVMHost"] = false
	st = r.tick()
	if !slices.Equal(r.restarts, []string{"MMDVMHost"}) || r.mode(st, "DMR").LastAction != "restarted MMDVMHost" {
		t.Fatalf("direct DMR: %v %+v", r.restarts, r.mode(st, "DMR"))
	}
}

func TestMonitorPausesAfterAConfigurationChange(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, grace: 30 * time.Second, window: time.Hour, failAfter: 1, restartLimit: 3, action: "restart"})
	for i := 0; i < 4; i++ {
		r.tick() // past the start grace, all green
	}
	r.stamp = "b" // Configuration applied: the gateway is restarting
	r.procs["YSFGateway"] = false
	st := r.tick()
	if st.Paused == "" || len(r.restarts) != 0 {
		t.Fatalf("not paused after a configuration change: %+v %v", st, r.restarts)
	}
	r.tick()
	r.tick()
	if len(r.restarts) != 0 {
		t.Fatalf("restart during the pause: %v", r.restarts)
	}
	r.tick()
	if !slices.Equal(r.restarts, []string{"YSFGateway"}) {
		t.Fatalf("after the pause: %v", r.restarts)
	}
}

func TestMonitorOnlyWatchesMonitorModes(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 1, restartLimit: 3, action: "restart", modes: []string{"DMR"}})
	r.procs["YSFGateway"] = false
	st := r.tick()
	if y := r.mode(st, "YSF"); y.State != "off" || len(r.restarts) != 0 {
		t.Fatalf("unwatched YSF: %+v %v", y, r.restarts)
	}
}

func TestMonitorFailedRestartIsReported(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 1, restartLimit: 3, action: "restart"})
	r.procs["YSFGateway"], r.fail = false, true
	if y := r.mode(r.tick(), "YSF"); y.LastAction != "restart of YSFGateway failed" {
		t.Fatalf("%+v", y)
	}
}

func TestMonitorStateFileForTheDashboard(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 1, restartLimit: 3, action: "restart"})
	r.procs["YSFGateway"] = false
	st := r.tick()
	path := filepath.Join(t.TempDir(), "state.json")
	if err := writeMonitorState(path, st); err != nil {
		t.Fatal(err)
	}
	got := readMonitorState(path, r.now.Add(5*time.Second))
	d := dashboardMonitor(got)
	if d == nil || d.Action != "restart" || len(d.Down) != 1 || d.Down[0].Mode != "YSF" || d.Down[0].Restarts != 1 {
		t.Fatalf("dashboard view: %+v", d)
	}
	// A state older than three intervals is ignored (the monitor stopped).
	if readMonitorState(path, r.now.Add(time.Minute)) != nil {
		t.Fatal("stale state shown")
	}
	if readMonitorState(filepath.Join(t.TempDir(), "missing.json"), r.now) != nil {
		t.Fatal("missing state shown")
	}
}

func TestMonitorSettings(t *testing.T) {
	base, err := readSettings(filepath.Join("..", "dashboard", "gospot.conf"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = applySettings(base) }()
	if err := applySettings(base); err != nil {
		t.Fatal(err)
	}
	if !monitorCfg.enable || monitorCfg.interval != 10*time.Second || monitorCfg.failAfter != 3 || monitorCfg.action != "restart" ||
		monitorCfg.modes != nil || !strings.HasSuffix(monitorCfg.helper, "/gospot-monitor") {
		t.Fatalf("shipped monitor settings: %+v", monitorCfg)
	}
	// Every watched gateway has its unit (to tell a declined start from a crash).
	for _, n := range monitorNetworks {
		if n.process != "" && !strings.HasSuffix(monitorCfg.units[n.process], ".service") {
			t.Errorf("no unit for %s: %v", n.process, monitorCfg.units)
		}
	}
	if monitorCfg.units["DAPNETGateway"] != "dapnetgateway.service" || monitorCfg.units["DMRGateway"] != "dmrgateway.service" {
		t.Errorf("units: %v", monitorCfg.units)
	}
	for key, bad := range map[string]string{"MONITOR_ACTION": "reboot", "MONITOR_MODES": "DMR,FM", "MONITOR_INTERVAL": "1",
		"MONITOR_ENABLE": "yes", "MONITOR_FAIL_AFTER": "0", "MONITOR_STATE_FILE": "state.json"} {
		s := settings{}
		for k, v := range base {
			s[k] = v
		}
		s[key] = bad
		if err := applySettings(s); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s accepted: %v", key, bad, err)
		}
	}
	s := settings{}
	for k, v := range base {
		s[k] = v
	}
	s["MONITOR_MODES"] = "DMR,YSF"
	if err := applySettings(s); err != nil || !slices.Equal(monitorCfg.modes, []string{"DMR", "YSF"}) {
		t.Fatalf("MONITOR_MODES=DMR,YSF: %v %v", err, monitorCfg.modes)
	}
}

// A gateway whose unit declines to start (gospot-radio-condition: a
// placeholder configuration) is shown red but never restarted: a restart is
// declined again. Logged once; once the unit starts it, normal watching.
func TestMonitorLeavesAGatewayItsUnitDeclines(t *testing.T) {
	r := newMonitorRig(t, monitorSettings{enable: true, interval: 10 * time.Second, window: time.Hour, failAfter: 1, restartLimit: 3, action: "restart"})
	r.host += "[POCSAG]\nEnable=1\n[POCSAG Network]\nEnable=1\n"
	why := "the configuration is a placeholder"
	asked := []string{}
	r.m.refused = func(_ context.Context, p string) string { asked = append(asked, p); return why }
	var st monitorState
	for i := 0; i < 5; i++ {
		st = r.tick()
	}
	p := r.mode(st, "POCSAG")
	if len(r.restarts) != 0 || p.State != "fail" || p.Down || p.Since != nil || p.LastAction != "not started: "+why {
		t.Fatalf("declined unit: restarts %v, %+v", r.restarts, p)
	}
	if slices.ContainsFunc(asked, func(s string) bool { return s != "DAPNETGateway" }) {
		t.Fatalf("asked about %v; only the red POCSAG cell's gateway", asked)
	}
	logs := strings.Join(r.logs, "\n")
	if n := strings.Count(logs, "POCSAG Net: DAPNETGateway not started by its unit: "+why+"; not restarted"); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, logs)
	}
	if strings.Contains(logs, "POCSAG Net down") {
		t.Fatalf("reported down:\n%s", logs)
	}
	// The unit now starts it but it dies: watched and restarted as usual.
	why = ""
	st = r.tick()
	if p := r.mode(st, "POCSAG"); !p.Down || !slices.Equal(r.restarts, []string{"DAPNETGateway"}) {
		t.Fatalf("after the unit accepts: restarts %v, %+v", r.restarts, p)
	}
}

func TestUnitRefusal(t *testing.T) {
	var calls [][]string
	show, journal := "", ""
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if name == "systemctl" {
			return []byte(show), nil
		}
		return []byte(journal), errors.New("exit status 1")
	}
	ctx := context.Background()
	if got := unitRefusal(ctx, run, ""); got != "" || len(calls) != 0 {
		t.Fatalf("no unit: %q %v", got, calls)
	}
	for _, s := range []string{"ActiveState=inactive\nResult=success\n", "ActiveState=active\nResult=exec-condition\n", ""} {
		show = s
		if got := unitRefusal(ctx, run, "dapnetgateway.service"); got != "" {
			t.Fatalf("%q: %q", s, got)
		}
	}
	show = "Result=exec-condition\nActiveState=inactive\n"
	journal = "Starting dapnetgateway.service - GoSpot dapnetgateway...\n" +
		"dapnetgateway: not started: POCSAG network is off\n" +
		"dapnetgateway: not started: the configuration is a placeholder\n" +
		"Condition check resulted in dapnetgateway.service - GoSpot dapnetgateway being skipped.\n"
	if got := unitRefusal(ctx, run, "dapnetgateway.service"); got != "the configuration is a placeholder" {
		t.Fatalf("reason: %q", got)
	}
	journal = ""
	if got := unitRefusal(ctx, run, "dapnetgateway.service"); got != "its start condition declined it (journalctl -u dapnetgateway.service)" {
		t.Fatalf("no journal line: %q", got)
	}
	last := calls[len(calls)-1]
	if !slices.Equal(last, []string{"journalctl", "--system", "-q", "--no-pager", "-u", "dapnetgateway.service", "-n", "20", "-o", "cat"}) {
		t.Fatalf("journal call %v", last)
	}
}
