package main

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Prometheus metrics (MET-01): GET /metrics in the text exposition format,
// served by the status panel process only when METRICS_ENABLE=1, on its own
// listener or on METRICS_LISTEN. Read-only: the values come from the shared
// /api/dashboard snapshot, the network status monitor's state file, /proc
// and /sys, one `systemctl show` for the radio units, and the calls the radio
// log follower sees end. With METRICS_ENABLE=0 no collector exists, the log
// follower counts nothing and /metrics is 404.

type metricsSettings struct {
	enable bool
	listen string   // "panel": the status panel's own listener; else [IP]:port
	units  []string // radio units, from the WATCHDOG_*_PROCESSES lists
}

var metricsCfg metricsSettings

const (
	metricsTTL     = time.Second     // a rendered document is reused this long
	metricsHostTTL = 5 * time.Second // host probe and systemctl show
)

// Modes and sources the call counters start at zero for, so that rate() and
// increase() work before the first call of a mode.
var (
	callModes       = []string{"D-Star", "DMR", "YSF", "P25", "NXDN", "M17"}
	callSources     = []string{"RF", "Net"}
	durationBuckets = []float64{1, 2, 5, 10, 20, 30, 60, 120, 180, 300}
	// Network Status and Modes cell colours as numbers.
	cellValue = map[string]float64{"off": 0, "on": 1, "warn": 2, "fail": 3}
)

type callSeries struct{ mode, source string }

type callStats struct {
	count   uint64   // finished calls
	timed   uint64   // of them, with a duration (the histogram count)
	sum     float64  // seconds
	buckets []uint64 // cumulative, per durationBuckets
}

type unitState struct {
	unit     string
	active   bool
	restarts *uint64 // NRestarts; nil when systemd does not report it
}

type metricsCollector struct {
	start   time.Time
	now     func() time.Time
	dash    func() dashboard
	monitor func(time.Time) *monitorState
	host    func() systemSnapshot
	run     diagRun
	units   []string

	// callsMu is taken by the log follower with the heard history locked;
	// never hold it while reading the history or the dashboard.
	callsMu sync.Mutex
	calls   map[callSeries]*callStats

	mu       sync.Mutex
	doc      []byte
	built    time.Time
	hostAt   time.Time
	hostSnap systemSnapshot
	unitSnap []unitState
	builds   int // documents rendered (tests)
	probes   int // host and unit probes (tests)
}

func newMetricsCollector(cfg metricsSettings, dash func() dashboard) *metricsCollector {
	c := &metricsCollector{now: time.Now, dash: dash, run: runDiagnostic, units: cfg.units,
		monitor: func(now time.Time) *monitorState {
			if !monitorCfg.enable {
				return nil
			}
			return readMonitorState(monitorCfg.stateFile, now)
		},
		host: func() systemSnapshot { return readHost(os.DirFS("/"), syscall.Statfs) },
	}
	c.start = c.now()
	c.calls = map[callSeries]*callStats{}
	for _, m := range callModes {
		for _, s := range callSources {
			c.calls[callSeries{m, s}] = &callStats{buckets: make([]uint64, len(durationBuckets))}
		}
	}
	return c
}

// startMetrics creates the collector and connects it to the log follower;
// nil (nothing is collected) unless METRICS_ENABLE=1.
func startMetrics(cfg metricsSettings, dash func() dashboard) *metricsCollector {
	if !cfg.enable {
		return nil
	}
	c := newMetricsCollector(cfg, dash)
	recentHeard.mu.Lock()
	recentHeard.finished = c.observeCall
	recentHeard.mu.Unlock()
	return c
}

// observeCall counts a call once, when its end record arrives. Calls that
// ended before the collector started (the log tail the follower begins with)
// are not counted, so a panel restart does not count them again.
func (c *metricsCollector) observeCall(row HeardRow, end time.Time) {
	if end.Before(c.start) {
		return
	}
	key := callSeries{trxMode(row), row.Source}
	c.callsMu.Lock()
	defer c.callsMu.Unlock()
	st := c.calls[key]
	if st == nil {
		st = &callStats{buckets: make([]uint64, len(durationBuckets))}
		c.calls[key] = st
	}
	st.count++
	if row.Duration == nil {
		return
	}
	d := *row.Duration
	st.timed++
	st.sum += d
	for i, le := range durationBuckets {
		if d <= le {
			st.buckets[i]++
		}
	}
}

// readUnits asks systemd about every radio unit in one call. Units that are
// not installed are left out.
func readUnits(ctx context.Context, run diagRun, units []string) []unitState {
	if len(units) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	args := append([]string{"show", "--no-pager", "--property=Id,LoadState,ActiveState,NRestarts"}, units...)
	// systemctl exits nonzero when some units do not exist; keep the others.
	out, _ := run(ctx, "systemctl", args...)
	if ctx.Err() != nil {
		return nil
	}
	found := map[string]unitState{}
	for _, block := range strings.Split(string(out), "\n\n") {
		props := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				props[k] = v
			}
		}
		id := props["Id"]
		if props["LoadState"] != "loaded" || !slices.Contains(units, id) {
			continue
		}
		u := unitState{unit: id, active: props["ActiveState"] == "active"}
		if n, err := strconv.ParseUint(props["NRestarts"], 10, 64); err == nil {
			u.restarts = &n
		}
		found[id] = u
	}
	var list []unitState
	for _, unit := range units {
		if u, ok := found[unit]; ok {
			list = append(list, u)
		}
	}
	return list
}

// serve answers GET (and HEAD) /metrics.
func (c *metricsCollector) serve(w http.ResponseWriter, r *http.Request) {
	body := c.document()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// metricsHandler serves only /metrics (METRICS_LISTEN other than panel).
func metricsHandler(c *metricsCollector) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", c.serve)
	return mux
}

// document renders the metrics, reusing the last document for metricsTTL so
// frequent scrapes cost nothing extra.
func (c *metricsCollector) document() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.doc != nil && now.Sub(c.built) >= 0 && now.Sub(c.built) < metricsTTL {
		return c.doc
	}
	if c.hostAt.IsZero() || now.Sub(c.hostAt) >= metricsHostTTL || now.Before(c.hostAt) {
		c.hostSnap, c.unitSnap, c.hostAt = c.host(), readUnits(context.Background(), c.run, c.units), now
		c.probes++
	}
	d := c.dash()
	mon := c.monitor(now)
	var e exposition
	c.render(&e, d, mon)
	c.doc, c.built = e.b.Bytes(), now
	c.builds++
	return c.doc
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// cellMode is the mode label of a Network Status cell ("YSF Net" -> "YSF").
func cellMode(label string) string { return strings.TrimSuffix(label, " Net") }

// rowMode is the mode label of a heard row ("DMR Slot 2" -> "DMR").
func rowMode(mode string) string {
	if strings.HasPrefix(mode, "DMR") {
		return "DMR"
	}
	return mode
}

func (c *metricsCollector) render(e *exposition, d dashboard, mon *monitorState) {
	e.family("gospot_info", "gauge", "GoSpot version, host name and controller (always 1).")
	e.sample("gospot_info", 1, "version", d.Version, "hostname", d.Hostname, "controller", d.Controller)
	if d.Update != nil {
		e.family("gospot_update_available", "gauge", "1 when the GoSpot apt repository has a newer version of the package than the installed one.")
		for _, p := range d.Update.Packages {
			e.sample("gospot_update_available", boolValue(p.Newer), "package", p.Name, "installed", p.Installed, "available", p.Available)
		}
	}
	e.family("gospot_heard_ready", "gauge", "1 when the radio logs (RADIO_LOG_SOURCE) are readable.")
	e.sample("gospot_heard_ready", boolValue(d.HeardReady))

	h := c.hostSnap
	if h.Temp != nil {
		e.family("gospot_cpu_temperature_celsius", "gauge", "CPU temperature (thermal_zone0).")
		e.sample("gospot_cpu_temperature_celsius", *h.Temp)
	}
	if h.Load != nil {
		for i, name := range []string{"gospot_load1", "gospot_load5", "gospot_load15"} {
			e.family(name, "gauge", []string{"1", "5", "15"}[i]+"-minute load average.")
			e.sample(name, h.Load[i])
		}
	}
	if h.Memory != nil {
		e.family("gospot_memory_total_bytes", "gauge", "Total memory.")
		e.sample("gospot_memory_total_bytes", float64(h.Memory.Total))
		e.family("gospot_memory_available_bytes", "gauge", "Available memory (MemAvailable).")
		e.sample("gospot_memory_available_bytes", float64(h.Memory.Available))
	}
	if h.RootDisk != nil {
		e.family("gospot_root_disk_total_bytes", "gauge", "Size of the root file system.")
		e.sample("gospot_root_disk_total_bytes", float64(h.RootDisk.Total))
		e.family("gospot_root_disk_available_bytes", "gauge", "Space on the root file system available to unprivileged users.")
		e.sample("gospot_root_disk_available_bytes", float64(h.RootDisk.Available))
	}
	if h.Uptime != nil {
		e.family("gospot_uptime_seconds", "gauge", "Time since the system booted.")
		e.sample("gospot_uptime_seconds", float64(*h.Uptime))
	}

	// The Modes and Network Status cells of /api/dashboard (MMDVMHost only).
	e.family("gospot_mode_enabled", "gauge", "1 when the mode is enabled in MMDVMHost (its Modes cell is not grey).")
	for _, m := range d.Modes {
		if !strings.HasSuffix(m.Label, "XMode") {
			e.sample("gospot_mode_enabled", boolValue(m.State != "off"), "mode", m.Label)
		}
	}
	e.family("gospot_network_state", "gauge", "Network Status cell: 0 off (grey), 1 ok (green), 2 amber (DMR master login failed), 3 red (gateway not running).")
	for _, n := range d.Networks {
		e.sample("gospot_network_state", cellValue[n.State], "mode", cellMode(n.Label))
	}

	e.family("gospot_monitor_active", "gauge", "1 when the network status monitor's state file is fresh (MONITOR_ENABLE=1 and the monitor runs).")
	e.sample("gospot_monitor_active", boolValue(mon != nil))
	if mon != nil {
		e.family("gospot_monitor_down", "gauge", "1 when the network status monitor reports the mode down.")
		for _, m := range mon.Modes {
			e.sample("gospot_monitor_down", boolValue(m.Down), "mode", m.Mode)
		}
		e.family("gospot_monitor_restarts", "gauge", "Gateway restarts by the network status monitor within the last MONITOR_RESTART_WINDOW (not a counter: it falls as restarts age out).")
		for _, m := range mon.Modes {
			e.sample("gospot_monitor_restarts", float64(m.Restarts), "mode", m.Mode)
		}
	}

	// Last measurements, from the same rows as Last Heard.
	lastBy := map[callSeries]dashRow{}
	var lastKeys []callSeries
	for _, r := range d.Heard {
		if r.Duration == nil || r.Mode == "POCSAG" {
			continue
		}
		k := callSeries{rowMode(r.Mode), r.Source}
		if _, seen := lastBy[k]; !seen {
			lastBy[k] = r
			lastKeys = append(lastKeys, k)
		}
	}
	slices.SortFunc(lastKeys, func(a, b callSeries) int { return strings.Compare(a.mode+"\x00"+a.source, b.mode+"\x00"+b.source) })
	e.family("gospot_call_last_timestamp_seconds", "gauge", "Start of the last finished call per mode and source (Unix time).")
	for _, k := range lastKeys {
		e.sample("gospot_call_last_timestamp_seconds", float64(lastBy[k].Time.Unix()), "mode", k.mode, "source", k.source)
	}
	e.family("gospot_call_last_ber_percent", "gauge", "BER of the last finished call per mode and source.")
	for _, k := range lastKeys {
		if r := lastBy[k]; r.BER != nil {
			e.sample("gospot_call_last_ber_percent", *r.BER, "mode", k.mode, "source", k.source)
		}
	}
	e.family("gospot_call_last_loss_percent", "gauge", "Packet loss of the last finished network call per mode.")
	for _, k := range lastKeys {
		if r := lastBy[k]; r.Loss != nil && k.source == "Net" {
			e.sample("gospot_call_last_loss_percent", *r.Loss, "mode", k.mode)
		}
	}
	e.family("gospot_call_last_rssi_dbm", "gauge", "RSSI of the last finished RF call per mode.")
	for _, k := range lastKeys {
		if r := lastBy[k]; r.RSSI != nil && k.source == "RF" {
			e.sample("gospot_call_last_rssi_dbm", *r.RSSI, "mode", k.mode)
		}
	}

	// Call counters since the panel started.
	c.callsMu.Lock()
	keys := make([]callSeries, 0, len(c.calls))
	stats := map[callSeries]callStats{}
	for k, st := range c.calls {
		keys = append(keys, k)
		stats[k] = callStats{count: st.count, timed: st.timed, sum: st.sum, buckets: slices.Clone(st.buckets)}
	}
	c.callsMu.Unlock()
	slices.SortFunc(keys, func(a, b callSeries) int { return strings.Compare(a.mode+"\x00"+a.source, b.mode+"\x00"+b.source) })
	e.family("gospot_calls_total", "counter", "Finished calls per mode and source (RF or Net) since the status panel started.")
	for _, k := range keys {
		e.sample("gospot_calls_total", float64(stats[k].count), "mode", k.mode, "source", k.source)
	}
	e.family("gospot_call_duration_seconds", "histogram", "Duration of finished calls that report one, per mode and source.")
	for _, k := range keys {
		st := stats[k]
		for i, le := range durationBuckets {
			e.sample("gospot_call_duration_seconds_bucket", float64(st.buckets[i]), "mode", k.mode, "source", k.source, "le", formatValue(le))
		}
		e.sample("gospot_call_duration_seconds_bucket", float64(st.timed), "mode", k.mode, "source", k.source, "le", "+Inf")
		e.sample("gospot_call_duration_seconds_sum", st.sum, "mode", k.mode, "source", k.source)
		e.sample("gospot_call_duration_seconds_count", float64(st.timed), "mode", k.mode, "source", k.source)
	}

	e.family("gospot_unit_active", "gauge", "1 when the radio unit is active (installed units of WATCHDOG_*_PROCESSES).")
	for _, u := range c.unitSnap {
		e.sample("gospot_unit_active", boolValue(u.active), "unit", u.unit)
	}
	e.family("gospot_unit_restarts_total", "counter", "Automatic restarts of the radio unit by systemd (NRestarts; resets when the unit is started by hand).")
	for _, u := range c.unitSnap {
		if u.restarts != nil {
			e.sample("gospot_unit_restarts_total", float64(*u.restarts), "unit", u.unit)
		}
	}
}

// exposition writes the Prometheus text format (version 0.0.4).
type exposition struct{ b bytes.Buffer }

func (e *exposition) family(name, kind, help string) {
	e.b.WriteString("# HELP " + name + " " + strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(help) + "\n")
	e.b.WriteString("# TYPE " + name + " " + kind + "\n")
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// sample writes one line; labels are name, value pairs.
func (e *exposition) sample(name string, value float64, labels ...string) {
	e.b.WriteString(name)
	if len(labels) > 0 {
		e.b.WriteByte('{')
		for i := 0; i+1 < len(labels); i += 2 {
			if i > 0 {
				e.b.WriteByte(',')
			}
			e.b.WriteString(labels[i] + `="` + labelEscaper.Replace(labels[i+1]) + `"`)
		}
		e.b.WriteByte('}')
	}
	e.b.WriteString(" " + formatValue(value) + "\n")
}

func formatValue(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
