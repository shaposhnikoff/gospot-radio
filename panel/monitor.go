package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Network status monitor (MON-01). The HTTPS management service checks the
// Network Status cell of every enabled mode with the dashboard's own rules
// (dashInputs.cell): red when the mode's gateway is not running, amber when
// DMR runs but the master login failed. After MONITOR_FAIL_AFTER bad checks
// in a row the mode is down; with MONITOR_ACTION=restart its gateway is
// restarted through the gospot-monitor helper, within a restart budget.
//
// The controller is watched as well (issue #30): "MMDVMHost" is down when an
// MMDVMHost mode is on, mmdvmhost.service is enabled and MMDVMHost does not
// run (it died at start, or systemd gave up restarting it); the state then
// carries its last error line (modemLastError). A calibration (MMDVMCal owns
// the modem) and a unit the operator has not enabled are not outages.

type monitorSettings struct {
	enable                  bool
	interval, grace, window time.Duration
	failAfter, restartLimit int
	action                  string   // "restart" or "notify"
	modes                   []string // nil: every mode
	stateFile, helper       string
	// units: the systemd unit of each watched process (WATCHDOG_*_PROCESSES).
	units map[string]string
}

var monitorCfg monitorSettings

// monitorNetworks: the Network Status cells the monitor watches, with the
// label it reports and the gateway process behind each (DMR: see gateway()).
var monitorNetworks = []struct{ label, cell, process string }{
	{monitorController, "", "MMDVMHost"},
	{"D-Star", "D-Star Network", "ircddbgatewayd"},
	{"DMR", "DMR Network", ""},
	{"M17", "M17 Network", "M17Gateway"},
	{"NXDN", "NXDN Network", "NXDNGateway"},
	{"P25", "P25 Network", "P25Gateway"},
	{"YSF", "System Fusion Network", "YSFGateway"},
	{"POCSAG", "POCSAG Network", "DAPNETGateway"},
}

// monitorController is the label of the controller entry (no Network Status cell).
const monitorController = "MMDVMHost"

// monitorName is how the log names a watched entry: "YSF Net", "MMDVMHost".
func monitorName(label string) string {
	if label == monitorController {
		return label
	}
	return label + " Net"
}

func monitorModeNames() []string {
	out := make([]string, len(monitorNetworks))
	for i, n := range monitorNetworks {
		out[i] = n.label
	}
	return out
}

// monitorMode is one mode in the state file and the API.
type monitorMode struct {
	Mode       string     `json:"mode"`
	State      string     `json:"state"` // on, warn, fail, off (the cell colour)
	Down       bool       `json:"down"`
	Since      *time.Time `json:"since,omitempty"` // first bad check of this outage
	Process    string     `json:"process,omitempty"`
	Restarts   int        `json:"restarts"` // within MONITOR_RESTART_WINDOW
	LastAction string     `json:"lastAction,omitempty"`
	LastAt     *time.Time `json:"lastAt,omitempty"`
	// LastError: the controller's last error line while it is down.
	LastError string `json:"lastError,omitempty"`

	bad          int
	errorAt      time.Time
	restartTimes []time.Time
	quietUntil   time.Time
}

type monitorState struct {
	Enabled   bool          `json:"enabled"`
	Action    string        `json:"action"`
	Interval  int           `json:"interval"`
	CheckedAt time.Time     `json:"checkedAt"`
	Paused    string        `json:"paused,omitempty"` // why checks are not counted right now
	Modes     []monitorMode `json:"modes"`
}

type monitor struct {
	cfg     monitorSettings
	now     func() time.Time
	inputs  func() dashInputs
	stamp   func() string // changes when a radio configuration file changes
	restart func(ctx context.Context, process string) error
	logf    func(format string, args ...any)
	// enabled reports whether systemd starts a unit at boot; lastError is
	// the controller's last error line.
	enabled   func(ctx context.Context, unit string) bool
	lastError func(ctx context.Context, now time.Time) string
	// refused: why the unit of a process declined to start (its
	// ExecCondition, gospot-radio-condition), "" when it did not.
	refused func(ctx context.Context, process string) string

	mu         sync.Mutex
	modes      map[string]*monitorMode
	quietUntil time.Time
	lastStamp  string
	state      monitorState
}

func newMonitor(cfg monitorSettings) *monitor {
	m := &monitor{cfg: cfg, now: time.Now, inputs: monitorInputs, stamp: radioConfigStamp,
		restart: runMonitorHelper, logf: log.Printf, modes: map[string]*monitorMode{},
		enabled:   func(ctx context.Context, unit string) bool { return systemdUnitEnabled(ctx, runDiagnostic, unit) },
		lastError: func(ctx context.Context, now time.Time) string { return modemLastError(ctx, runDiagnostic, now) },
		refused: func(ctx context.Context, process string) string {
			return unitRefusal(ctx, runDiagnostic, cfg.units[process])
		}}
	m.quietUntil = m.now().Add(cfg.grace)
	m.lastStamp = m.stamp()
	return m
}

func (m *monitor) watched(label string) bool {
	return m.cfg.modes == nil || slices.Contains(m.cfg.modes, label)
}

// gateway is the process the monitor restarts for a cell.
func gateway(in dashInputs, label, process string) string {
	if label != "DMR" {
		return process
	}
	if in.dmrViaGateway() {
		return "DMRGateway"
	}
	return "MMDVMHost"
}

func stamp(t time.Time) *time.Time { return &t }

// step runs one check and returns the state written for the dashboard.
func (m *monitor) step(ctx context.Context) monitorState {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if s := m.stamp(); s != m.lastStamp {
		m.lastStamp = s
		m.quietUntil = now.Add(m.cfg.grace)
		m.logf("monitor: radio configuration changed; checks resume at %s", m.quietUntil.Format("15:04:05"))
	}
	in := m.inputs()
	paused := ""
	if now.Before(m.quietUntil) {
		paused = "settling until " + m.quietUntil.UTC().Format(time.RFC3339)
	}
	st := monitorState{Enabled: true, Action: m.cfg.action, Interval: int(m.cfg.interval / time.Second), CheckedAt: now.UTC(), Paused: paused}
	restarted := map[string]bool{} // one restart per process and check (MMDVMHost: controller and direct DMR)
	for _, n := range monitorNetworks {
		mm := m.modes[n.label]
		if mm == nil {
			mm = &monitorMode{Mode: n.label}
			m.modes[n.label] = mm
		}
		state := "off"
		if in.controller == "mmdvmhost" && m.watched(n.label) {
			if n.cell == "" {
				state = m.controllerState(ctx, in)
			} else {
				state = in.cell(n.cell).State
			}
		}
		mm.State, mm.Process = state, ""
		window := now.Add(-m.cfg.window)
		mm.restartTimes = slices.DeleteFunc(mm.restartTimes, func(t time.Time) bool { return t.Before(window) })
		mm.Restarts = len(mm.restartTimes)
		switch state {
		case "off", "on":
			if mm.Down {
				m.logf("monitor: %s is up again (down since %s)", monitorName(n.label), mm.Since.Format("15:04:05"))
			}
			mm.bad, mm.Down, mm.Since = 0, false, nil
			if state == "off" {
				mm.LastAction, mm.LastAt = "", nil
			}
			mm.LastError, mm.errorAt = "", time.Time{}
		default: // fail or warn
			mm.Process = gateway(in, n.label, n.process)
			if n.cell == "" && now.Sub(mm.errorAt) >= time.Minute {
				mm.LastError, mm.errorAt = m.lastError(ctx, now), now
			}
			// A gateway its unit declines to start (a placeholder
			// configuration, its mode off) is not down: a restart would be
			// declined again. Shown and logged once; no restarts.
			if n.cell != "" && state == "fail" && m.refused != nil {
				if why := m.refused(ctx, mm.Process); why != "" {
					mm.bad, mm.Down, mm.Since = 0, false, nil
					if action := "not started: " + why; mm.LastAction != action {
						mm.LastAction, mm.LastAt = action, stamp(now.UTC())
						m.logf("monitor: %s: %s not started by its unit: %s; not restarted", monitorName(n.label), mm.Process, why)
					}
					break
				}
			}
			if paused != "" || now.Before(mm.quietUntil) {
				break
			}
			mm.bad++
			if mm.Since == nil {
				mm.Since = stamp(now.UTC())
			}
			if mm.bad < m.cfg.failAfter {
				break
			}
			if !mm.Down {
				mm.Down = true
				reason := mm.Process + " is not running"
				if state == "warn" {
					reason = "the DMR master login failed"
				}
				if mm.LastError != "" {
					reason += "; last error: " + mm.LastError
				}
				m.logf("monitor: %s down since %s: %s", monitorName(n.label), mm.Since.Format("15:04:05"), reason)
			}
			m.act(ctx, n.label, mm, now, restarted)
		}
		st.Modes = append(st.Modes, *mm)
	}
	m.state = st
	return st
}

// act restarts the gateway of a mode that is down, within the budget.
func (m *monitor) act(ctx context.Context, label string, mm *monitorMode, now time.Time, restarted map[string]bool) {
	if m.cfg.action != "restart" {
		if mm.LastAction == "" {
			mm.LastAction, mm.LastAt = "reported (MONITOR_ACTION=notify)", stamp(now.UTC())
		}
		return
	}
	if len(mm.restartTimes) >= m.cfg.restartLimit {
		if !strings.HasPrefix(mm.LastAction, "restart limit") {
			mm.LastAction, mm.LastAt = fmt.Sprintf("restart limit reached (%d per %s): operator needed",
				m.cfg.restartLimit, m.cfg.window), stamp(now.UTC())
			m.logf("monitor: %s still down after %d restarts; operator needed", monitorName(label), len(mm.restartTimes))
		}
		return
	}
	if restarted[mm.Process] {
		// Another mode of this check restarted the same process just now.
		mm.bad, mm.quietUntil = 0, now.Add(m.cfg.grace)
		mm.LastAction, mm.LastAt = "restarted "+mm.Process, stamp(now.UTC())
		return
	}
	restarted[mm.Process] = true
	mm.restartTimes = append(mm.restartTimes, now)
	mm.Restarts = len(mm.restartTimes)
	mm.bad, mm.quietUntil = 0, now.Add(m.cfg.grace)
	if err := m.restart(ctx, mm.Process); err != nil {
		mm.LastAction = "restart of " + mm.Process + " failed"
		m.logf("monitor: %s: restart of %s failed: %v", monitorName(label), mm.Process, err)
	} else {
		mm.LastAction = "restarted " + mm.Process
		m.logf("monitor: %s: restarted %s (%d in the last %s)", monitorName(label), mm.Process, mm.Restarts, m.cfg.window)
	}
	mm.LastAt = stamp(now.UTC())
}

// controllerState is the controller entry's state: "fail" when an MMDVMHost
// mode is on, MMDVMHost does not run, no calibration holds the modem and its
// unit is enabled; "on" when it runs; else "off".
func (m *monitor) controllerState(ctx context.Context, in dashInputs) string {
	on := false
	for _, mode := range cfgMMDVMModes {
		on = on || in.enabled(mode)
	}
	switch {
	case !on || in.running("MMDVMCal"):
		return "off"
	case in.running("MMDVMHost"):
		return "on"
	case !m.enabled(ctx, modemUnit):
		return "off"
	}
	return "fail"
}

// unitRefusal: the unit's last start was declined by its ExecCondition
// (Result=exec-condition, inactive); the reason is the condition's own
// "<unit>: not started: <why>" journal line, else a generic note.
func unitRefusal(ctx context.Context, run diagRun, unit string) string {
	if unit == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, _ := run(ctx, "systemctl", "show", "-p", "ActiveState", "-p", "Result", unit)
	props := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			props[k] = v
		}
	}
	if props["Result"] != "exec-condition" || props["ActiveState"] != "inactive" {
		return ""
	}
	why := "its start condition declined it (journalctl -u " + unit + ")"
	log, _ := run(ctx, "journalctl", "--system", "-q", "--no-pager", "-u", unit, "-n", "20", "-o", "cat")
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if _, reason, ok := strings.Cut(lines[i], ": not started: "); ok && reason != "" {
			return strings.TrimSpace(reason)
		}
	}
	return why
}

// systemdUnitEnabled: systemctl is-enabled says enabled (it exits nonzero for
// a disabled unit, so only its answer counts).
func systemdUnitEnabled(ctx context.Context, run diagRun, unit string) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, _ := run(ctx, "systemctl", "is-enabled", unit)
	switch strings.TrimSpace(string(out)) {
	case "enabled", "enabled-runtime":
		return true
	}
	return false
}

func (m *monitor) snapshot() monitorState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// run checks every interval and writes the state file the dashboard reads.
func (m *monitor) run(ctx context.Context) {
	tick := time.NewTicker(m.cfg.interval)
	defer tick.Stop()
	// The unit's RuntimeDirectory normally exists; elsewhere create it once.
	_ = os.MkdirAll(filepath.Dir(m.cfg.stateFile), 0o755)
	lastErr := ""
	for {
		// A failing write is logged when it starts and when it changes, not
		// every interval.
		if err := writeMonitorState(m.cfg.stateFile, m.step(ctx)); err != nil && err.Error() != lastErr {
			lastErr = err.Error()
			m.logf("monitor: cannot write the state: %v", err)
		} else if err == nil {
			lastErr = ""
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func writeMonitorState(path string, st monitorState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(0o644) // the status panel runs as another user
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// readMonitorState is the dashboard's view: nil when the monitor is off or
// its state is stale (more than three intervals old).
func readMonitorState(path string, now time.Time) *monitorState {
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 64<<10 {
		return nil
	}
	var st monitorState
	if json.Unmarshal(data, &st) != nil || !st.Enabled {
		return nil
	}
	if st.Interval < 1 || now.Sub(st.CheckedAt) > 3*time.Duration(st.Interval)*time.Second+5*time.Second {
		return nil
	}
	return &st
}

func monitorInputs() dashInputs {
	_, _, login := journal.snapshot()
	return dashInputs{host: mmdvmINI.load(), gw: dmrGWINI.load(), dapnet: dapnetINI.load(),
		procs: runningProcesses(), login: login, controller: controllerMode()}
}

// radioConfigStamp changes when a radio configuration file is written.
func radioConfigStamp() string {
	var b strings.Builder
	for _, f := range []*iniFile{mmdvmINI, dmrGWINI, ysfGWINI, p25GWINI, nxdnGWINI, m17GWINI, dapnetINI, ircddbINI} {
		if st, err := os.Stat(f.location()); err == nil {
			fmt.Fprintf(&b, "%s:%d:%d;", f.location(), st.ModTime().UnixNano(), st.Size())
		}
	}
	return b.String()
}

func runMonitorHelper(ctx context.Context, process string) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sudo", "-n", monitorCfg.helper, "restart", process)
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

// serveMonitor answers GET /manage/api/monitor with the latest state.
func serveMonitor(w http.ResponseWriter, r *http.Request, m *monitor) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Метод не поддерживается", 405)
		return
	}
	if m == nil {
		writeJSON(w, 200, monitorState{Enabled: false, Modes: []monitorMode{}})
		return
	}
	writeJSON(w, 200, m.snapshot())
}

// The monitor of this process (the HTTPS management service), if enabled.
var activeMonitor *monitor

func startMonitor(ctx context.Context) {
	if !monitorCfg.enable {
		return
	}
	activeMonitor = newMonitor(monitorCfg)
	go followRadioLogs(ctx) // the DMR master login state, as the status panel follows it
	go activeMonitor.run(ctx)
}
