package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// DMR through DMRGateway with a failed master login (amber), YSF whose
// gateway is not running (red), P25 up (green).
const metricsHostINI = `[General]
Callsign=UT3UDX
Id=2550430
[DMR]
Enable=1
[DMR Network]
Enable=1
Address=127.0.0.1
[System Fusion]
Enable=1
[System Fusion Network]
Enable=1
[P25]
Enable=1
[P25 Network]
Enable=1
`

func metricsFixtureDashboard(now time.Time) dashboard {
	ber, rssi, loss, d1, d2 := 0.4, -83.0, 2.0, 5.0, 12.0
	in := dashInputs{host: parseINI(strings.NewReader(metricsHostINI)),
		procs: map[string]bool{"MMDVMHost": true, "DMRGateway": true, "P25Gateway": true},
		login: map[string]int{masterUnit: -1}, controller: "mmdvmhost", hostname: `node"one`, now: now, heardOK: true,
		rows: []HeardRow{
			{At: now.Add(-time.Minute), Source: "RF", From: "M0ABC", To: "TG 91", Slot: "2", Mode: "DMR Slot 2", Duration: &d1, BER: &ber, RSSI: &rssi},
			{At: now.Add(-2 * time.Minute), Source: "Net", From: "G4KLX", To: "ALL", Mode: "YSF", Duration: &d2, BER: &ber, Loss: &loss},
			{At: now.Add(-3 * time.Minute), Source: "Net", From: "DAPNET", To: "DAPNET User", Mode: "POCSAG", Note: "POCSAG Data"},
		}}
	d := buildDashboard(in)
	d.Update = &dashUpdate{Version: "0.12.9-1", Packages: []dashUpdatePackage{
		{Name: "gospot", Installed: "0.12.8-1", Available: "0.12.9-1", Newer: true},
		{Name: "gospot-radio", Installed: "0.12.8-1", Available: "0.12.8-1"}}}
	return d
}

type metricsRig struct {
	c         *metricsCollector
	now       time.Time
	monitor   string // state file
	systemctl [][]string
}

func newMetricsRig(t *testing.T) *metricsRig {
	t.Helper()
	r := &metricsRig{now: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC), monitor: filepath.Join(t.TempDir(), "state.json")}
	temp, load := 48.3, [3]float64{0.25, 0.5, 1}
	up := int64(3600)
	r.c = newMetricsCollector(metricsSettings{enable: true, units: []string{"mmdvmhost.service", "dmrgateway.service", "ysfgateway.service", "absent.service"}},
		func() dashboard { return metricsFixtureDashboard(r.now) })
	r.c.now = func() time.Time { return r.now }
	r.c.start = r.now.Add(-time.Hour)
	r.c.monitor = func(now time.Time) *monitorState { return readMonitorState(r.monitor, now) }
	r.c.host = func() systemSnapshot {
		return systemSnapshot{Temp: &temp, Load: &load, Uptime: &up, Memory: &systemUsage{1000, 400, 600}, RootDisk: &systemUsage{8 << 30, 2 << 30, 6 << 30}}
	}
	r.c.run = func(_ context.Context, name string, args ...string) ([]byte, error) {
		r.systemctl = append(r.systemctl, append([]string{name}, args...))
		return []byte("Id=mmdvmhost.service\nLoadState=loaded\nActiveState=active\nNRestarts=2\n\n" +
			"Id=dmrgateway.service\nLoadState=loaded\nActiveState=failed\nNRestarts=7\n\n" +
			"Id=ysfgateway.service\nLoadState=loaded\nActiveState=inactive\nNRestarts=0\n\n" +
			"Id=absent.service\nLoadState=not-found\nActiveState=inactive\nNRestarts=0\n"), fmt.Errorf("exit status 1")
	}
	return r
}

func (r *metricsRig) scrape(t *testing.T) map[string]float64 {
	t.Helper()
	w := httptest.NewRecorder()
	statusMux(&dashSnapshot{gather: metricsFixtureDashboard}, newStatusSource(), r.c).ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" {
		t.Fatalf("/metrics: %d %v", w.Code, w.Header())
	}
	return parseExposition(t, w.Body.String())
}

var (
	sampleLine = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(?:\{(.*)\})? (\S+)$`)
	labelPair  = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z0-9_]*)="((?:[^"\\]|\\.)*)"(?:,|$)`)
)

// parseExposition checks the text format strictly enough to catch what
// Prometheus would reject and returns every series as name{labels} -> value.
func parseExposition(t *testing.T, text string) map[string]float64 {
	t.Helper()
	if !strings.HasSuffix(text, "\n") {
		t.Fatal("exposition does not end with a newline")
	}
	types, helps := map[string]string{}, map[string]bool{}
	series := map[string]float64{}
	var order []string
	current := ""
	s := bufio.NewScanner(strings.NewReader(text))
	for n := 1; s.Scan(); n++ {
		line := s.Text()
		if strings.HasPrefix(line, "# HELP ") || strings.HasPrefix(line, "# TYPE ") {
			f := strings.SplitN(line, " ", 4)
			if len(f) != 4 {
				t.Fatalf("line %d: %q", n, line)
			}
			if f[1] == "HELP" {
				if helps[f[2]] {
					t.Fatalf("line %d: second HELP for %s", n, f[2])
				}
				helps[f[2]] = true
				continue
			}
			if _, dup := types[f[2]]; dup || !slices.Contains([]string{"counter", "gauge", "histogram"}, f[3]) {
				t.Fatalf("line %d: bad or repeated TYPE %q", n, line)
			}
			types[f[2]], current = f[3], f[2]
			if f[3] == "counter" && !strings.HasSuffix(f[2], "_total") {
				t.Fatalf("counter %s without _total", f[2])
			}
			continue
		}
		m := sampleLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("line %d: not a sample: %q", n, line)
		}
		name, family := m[1], m[1]
		if types[current] == "histogram" {
			for _, suffix := range []string{"_bucket", "_sum", "_count"} {
				if trimmed, ok := strings.CutSuffix(name, suffix); ok && trimmed == current {
					family = current
				}
			}
		}
		if family != current {
			t.Fatalf("line %d: %s outside its family (%s)", n, name, current)
		}
		var labels []string
		for rest := m[2]; rest != ""; {
			p := labelPair.FindStringSubmatch(rest)
			if p == nil {
				t.Fatalf("line %d: bad labels %q", n, m[2])
			}
			labels = append(labels, p[1]+"="+strconv.Quote(strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n").Replace(p[2])))
			rest = rest[len(p[0]):]
		}
		v, err := strconv.ParseFloat(m[3], 64)
		if err != nil {
			t.Fatalf("line %d: bad value %q", n, m[3])
		}
		sort := slices.Clone(labels)
		slices.Sort(sort)
		key := name + "{" + strings.Join(sort, ",") + "}"
		if _, dup := series[key]; dup {
			t.Fatalf("line %d: duplicate series %s", n, key)
		}
		series[key] = v
		order = append(order, key)
	}
	// Histograms: cumulative buckets ending with +Inf equal to _count.
	for family, kind := range types {
		if kind != "histogram" {
			continue
		}
		prev := map[string]float64{}
		for _, key := range order {
			rest, ok := strings.CutPrefix(key, family+"_bucket{")
			if !ok {
				continue
			}
			var group []string
			for _, l := range strings.Split(strings.TrimSuffix(rest, "}"), ",") {
				if !strings.HasPrefix(l, "le=") {
					group = append(group, l)
				}
			}
			g := strings.Join(group, ",")
			if series[key] < prev[g] {
				t.Fatalf("%s: buckets not cumulative", key)
			}
			prev[g] = series[key]
			if strings.Contains(key, `le="+Inf"`) && series[family+"_count{"+g+"}"] != series[key] {
				t.Fatalf("%s: +Inf bucket differs from _count", key)
			}
		}
	}
	return series
}

func TestMetricsDisabledServesNothing(t *testing.T) {
	if metricsCfg.enable {
		t.Fatal("shipped gospot.conf must keep METRICS_ENABLE=0")
	}
	saved := recentHeard.finished
	t.Cleanup(func() { recentHeard.finished = saved })
	recentHeard.finished = nil
	gathered := 0
	c := startMetrics(metricsCfg, func() dashboard { gathered++; return dashboard{} })
	if c != nil || recentHeard.finished != nil {
		t.Fatal("a collector exists with METRICS_ENABLE=0")
	}
	mux := statusMux(&dashSnapshot{gather: func(time.Time) dashboard { gathered++; return dashboard{} }}, newStatusSource(), c)
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/metrics", nil))
		if w.Code != 404 {
			t.Fatalf("%s /metrics with metrics off: %d", method, w.Code)
		}
	}
	if gathered != 0 {
		t.Fatal("/metrics with metrics off collected data")
	}
}

func TestMetricsFormatAndValuesAgreeWithTheDashboard(t *testing.T) {
	r := newMetricsRig(t)
	since := r.now.Add(-time.Minute)
	if err := writeMonitorState(r.monitor, monitorState{Enabled: true, Action: "restart", Interval: 10, CheckedAt: r.now,
		Modes: []monitorMode{{Mode: "DMR", State: "warn"}, {Mode: "YSF", State: "fail", Down: true, Since: &since, Restarts: 2}, {Mode: "P25", State: "on"}}}); err != nil {
		t.Fatal(err)
	}
	got := r.scrape(t)

	// /api/dashboard from the same snapshot.
	w := httptest.NewRecorder()
	dash := &dashSnapshot{gather: func(time.Time) dashboard { return metricsFixtureDashboard(r.now) }}
	statusMux(dash, newStatusSource(), r.c).ServeHTTP(w, httptest.NewRequest("GET", "/api/dashboard", nil))
	var d struct {
		Modes, Networks []dashCell
		Heard           []dashRow
		Version         string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	states := map[string]float64{"off": 0, "on": 1, "warn": 2, "fail": 3}
	if len(d.Networks) != 12 {
		t.Fatalf("networks: %+v", d.Networks)
	}
	for _, n := range d.Networks {
		key := `gospot_network_state{mode="` + strings.TrimSuffix(n.Label, " Net") + `"}`
		if v, ok := got[key]; !ok || v != states[n.State] {
			t.Errorf("%s = %v (present %v), dashboard says %s", key, v, ok, n.State)
		}
	}
	for _, m := range d.Modes {
		key := `gospot_mode_enabled{mode="` + m.Label + `"}`
		if strings.HasSuffix(m.Label, "XMode") {
			if _, ok := got[key]; ok {
				t.Errorf("%s exported", key)
			}
			continue
		}
		if want := map[bool]float64{true: 1, false: 0}[m.State != "off"]; got[key] != want {
			t.Errorf("%s = %v, dashboard cell %s", key, got[key], m.State)
		}
	}
	for key, want := range map[string]float64{
		`gospot_network_state{mode="DMR"}`: 2, `gospot_network_state{mode="YSF"}`: 3, `gospot_network_state{mode="P25"}`: 1,
		`gospot_network_state{mode="D-Star"}`: 0, `gospot_mode_enabled{mode="YSF"}`: 1, `gospot_mode_enabled{mode="NXDN"}`: 0,
		`gospot_info{controller="mmdvmhost",hostname="node\"one",version="` + d.Version + `"}`: 1,
		`gospot_heard_ready{}`: 1, `gospot_cpu_temperature_celsius{}`: 48.3, `gospot_load1{}`: 0.25, `gospot_load15{}`: 1,
		`gospot_memory_available_bytes{}`: 600, `gospot_root_disk_total_bytes{}`: 8 << 30, `gospot_uptime_seconds{}`: 3600,
		`gospot_monitor_active{}`: 1, `gospot_monitor_down{mode="YSF"}`: 1, `gospot_monitor_down{mode="DMR"}`: 0,
		`gospot_monitor_restarts{mode="YSF"}`: 2, `gospot_monitor_restarts{mode="P25"}`: 0,
		`gospot_call_last_ber_percent{mode="DMR",source="RF"}`: 0.4, `gospot_call_last_rssi_dbm{mode="DMR"}`: -83,
		`gospot_call_last_loss_percent{mode="YSF"}`: 2, `gospot_call_last_ber_percent{mode="YSF",source="Net"}`: 0.4,
		`gospot_call_last_timestamp_seconds{mode="DMR",source="RF"}`: float64(r.now.Add(-time.Minute).Unix()),
		`gospot_unit_active{unit="mmdvmhost.service"}`:               1, `gospot_unit_active{unit="dmrgateway.service"}`: 0,
		`gospot_unit_restarts_total{unit="dmrgateway.service"}`: 7, `gospot_unit_restarts_total{unit="mmdvmhost.service"}`: 2,
		`gospot_calls_total{mode="DMR",source="RF"}`: 0, `gospot_call_duration_seconds_count{mode="M17",source="Net"}`: 0,
		`gospot_update_available{available="0.12.9-1",installed="0.12.8-1",package="gospot"}`:       1,
		`gospot_update_available{available="0.12.8-1",installed="0.12.8-1",package="gospot-radio"}`: 0,
	} {
		if v, ok := got[key]; !ok || v != want {
			t.Errorf("%s = %v (present %v), want %v", key, v, ok, want)
		}
	}
	// The values agree with the rows /api/dashboard serves.
	if d.Heard[0].BER == nil || got[`gospot_call_last_ber_percent{mode="DMR",source="RF"}`] != *d.Heard[0].BER {
		t.Error("last BER differs from /api/dashboard")
	}
	for key := range got {
		for _, absent := range []string{"absent.service", "POCSAG\",source", `gospot_call_last_rssi_dbm{mode="YSF"}`, `gospot_call_last_loss_percent{mode="DMR"}`} {
			if strings.Contains(key, absent) {
				t.Errorf("unexpected series %s", key)
			}
		}
	}
	if len(r.systemctl) != 1 || !slices.Contains(r.systemctl[0], "--property=Id,LoadState,ActiveState,NRestarts") ||
		!slices.Equal(r.systemctl[0][len(r.systemctl[0])-4:], r.c.units) {
		t.Fatalf("one systemctl show for all units: %v", r.systemctl)
	}

	// A stale or missing monitor state reports the monitor inactive.
	r.now = r.now.Add(time.Hour)
	got = r.scrape(t)
	if got[`gospot_monitor_active{}`] != 0 {
		t.Fatal("stale monitor state reported active")
	}
	if _, ok := got[`gospot_monitor_down{mode="YSF"}`]; ok {
		t.Fatal("stale monitor modes exported")
	}
}

// With promtool on PATH the document must also pass promtool check metrics.
func TestMetricsPromtool(t *testing.T) {
	promtool, err := exec.LookPath("promtool")
	if err != nil {
		t.Skip("promtool not installed; the format is checked by parseExposition")
	}
	r := newMetricsRig(t)
	cmd := exec.Command(promtool, "check", "metrics")
	cmd.Stdin = strings.NewReader(string(r.c.document()))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("promtool: %v\n%s", err, out)
	}
}

func TestMetricsCountEachFinishedCallOnce(t *testing.T) {
	r := newMetricsRig(t)
	h := &heardHistory{finished: r.c.observeCall}
	record := func(at time.Time, msg string) {
		h.stream(heardRecordJSON{Message: msg, Stamp: itoa(at.UnixMicro()), Cursor: itoa(at.UnixNano()), Invocation: "a"}, r.now)
	}
	call := func(start time.Time, seconds float64) {
		record(start, "DMR Slot 2, received RF voice header from M0ABC to TG 91")
		record(start.Add(time.Duration(seconds*float64(time.Second))),
			fmt.Sprintf("DMR Slot 2, received RF end of voice transmission from M0ABC to TG 91, %.1f seconds, BER: 0.4%%, RSSI: -83/-83/-83 dBm", seconds))
	}
	// Ended before the collector started: the log tail at start-up.
	call(r.c.start.Add(-10*time.Minute), 3)
	call(r.now.Add(-2*time.Minute), 3)
	call(r.now.Add(-time.Minute), 45)
	// YSF over the network.
	record(r.now.Add(-30*time.Second), "YSF, received network data from G4KLX      to ALL       at GB7XX")
	record(r.now.Add(-20*time.Second), "YSF, received network end of transmission from G4KLX      to ALL, 10.0 seconds, 1% packet loss, BER: 0.0%")
	// A call that has not ended is not counted.
	record(r.now.Add(-5*time.Second), "DMR Slot 1, received network voice header from 2345001 to TG 9")
	want := map[string]float64{
		`gospot_calls_total{mode="DMR",source="RF"}`: 2, `gospot_calls_total{mode="YSF",source="Net"}`: 1,
		`gospot_calls_total{mode="DMR",source="Net"}`:                           0,
		`gospot_call_duration_seconds_bucket{le="5",mode="DMR",source="RF"}`:    1,
		`gospot_call_duration_seconds_bucket{le="60",mode="DMR",source="RF"}`:   2,
		`gospot_call_duration_seconds_bucket{le="+Inf",mode="DMR",source="RF"}`: 2,
		`gospot_call_duration_seconds_sum{mode="DMR",source="RF"}`:              48,
		`gospot_call_duration_seconds_count{mode="YSF",source="Net"}`:           1,
	}
	check := func(stage string) {
		got := r.scrape(t)
		for key, v := range want {
			if got[key] != v {
				t.Errorf("%s: %s = %v, want %v", stage, key, got[key], v)
			}
		}
	}
	check("first scrape")
	r.now = r.now.Add(2 * time.Second) // past the document cache
	check("second scrape")
	// The same records again (a log file read twice) count nothing.
	call(r.now.Add(-time.Minute-2*time.Second), 45)
	r.now = r.now.Add(2 * time.Second)
	check("records repeated")
	if r.c.builds != 3 {
		t.Fatalf("builds = %d", r.c.builds)
	}
}

func TestMetricsCollectionIsCached(t *testing.T) {
	r := newMetricsRig(t)
	gathers := 0
	dash := &dashSnapshot{gather: func(now time.Time) dashboard { gathers++; return metricsFixtureDashboard(now) }}
	r.c.dash = dash.get
	first := string(r.c.document())
	for i := 0; i < 50; i++ {
		if string(r.c.document()) != first {
			t.Fatal("document changed within the cache time")
		}
	}
	if r.c.builds != 1 || r.c.probes != 1 || gathers != 1 || len(r.systemctl) != 1 {
		t.Fatalf("51 scrapes: builds=%d probes=%d gathers=%d systemctl=%d", r.c.builds, r.c.probes, gathers, len(r.systemctl))
	}
	r.now = r.now.Add(1500 * time.Millisecond)
	r.c.document()
	if r.c.builds != 2 || r.c.probes != 1 || len(r.systemctl) != 1 {
		t.Fatalf("after 1.5 s: builds=%d probes=%d", r.c.builds, r.c.probes)
	}
	r.now = r.now.Add(metricsHostTTL)
	r.c.document()
	if r.c.probes != 2 || len(r.systemctl) != 2 {
		t.Fatalf("after the host cache: probes=%d systemctl=%d", r.c.probes, len(r.systemctl))
	}
}

func TestMetricsOwnListenerServesOnlyMetrics(t *testing.T) {
	r := newMetricsRig(t)
	h := metricsHandler(r.c)
	for path, code := range map[string]int{"/metrics": 200, "/api/dashboard": 404, "/api/status": 404, "/": 404} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != code {
			t.Errorf("%s: %d, want %d", path, w.Code, code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/metrics", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /metrics: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("HEAD", "/metrics", nil))
	if w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("HEAD /metrics: %d %d bytes", w.Code, w.Body.Len())
	}
}

// The operator listener neither serves nor proxies /metrics, even when the
// status panel would answer it.
func TestOperatorDoesNotServeMetrics(t *testing.T) {
	r := newMetricsRig(t)
	upstream := httptest.NewServer(statusMux(&dashSnapshot{gather: metricsFixtureDashboard}, newStatusSource(), r.c))
	defer upstream.Close()
	assets := t.TempDir()
	os.WriteFile(filepath.Join(assets, "index.html"), []byte("ui"), 0o644)
	h := operatorHandler(assets, upstream.URL, 8788)
	for _, path := range []string{"/metrics", "/metrics/", "/api/metrics"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 || strings.Contains(w.Body.String(), "gospot_") {
			t.Errorf("operator %s: %d %q", path, w.Code, w.Body.String())
		}
	}
	if r.c.builds != 0 {
		t.Fatal("the operator listener reached the collector")
	}
}

func TestMetricsSettings(t *testing.T) {
	t.Cleanup(func() {
		if err := loadSettings(shippedSettings); err != nil {
			t.Fatal(err)
		}
	})
	base, err := readSettings(shippedSettings)
	if err != nil {
		t.Fatal(err)
	}
	with := func(kv ...string) settings {
		s := settings{}
		for k, v := range base {
			s[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			s[kv[i]] = kv[i+1]
		}
		return s
	}
	for _, bad := range [][]string{
		{"METRICS_ENABLE", "yes"}, {"METRICS_LISTEN", ""}, {"METRICS_LISTEN", "9101"}, {"METRICS_LISTEN", ":8787"},
		{"METRICS_LISTEN", "127.0.0.1:8789"}, {"METRICS_LISTEN", "board.local:9101"}, {"METRICS_LISTEN", ":70000"},
		{"METRICS_ENABLE", "1", "WATCHDOG_COMMON_PROCESSES", "ircddbgatewayd"},
		{"METRICS_ENABLE", "1", "WATCHDOG_COMMON_PROCESSES", "x:../../evil"},
	} {
		if err := applySettings(with(bad...)); err == nil || !strings.Contains(err.Error(), "METRICS_") && !strings.Contains(err.Error(), "WATCHDOG_") {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
	for _, good := range []string{"panel", ":9101", "127.0.0.1:9101", "[::1]:9101"} {
		if err := applySettings(with("METRICS_ENABLE", "1", "METRICS_LISTEN", good)); err != nil {
			t.Errorf("METRICS_LISTEN=%s: %v", good, err)
		}
	}
	if !metricsCfg.enable || metricsCfg.listen != "[::1]:9101" || !slices.Contains(metricsCfg.units, "ysfgateway.service") ||
		!slices.Contains(metricsCfg.units, "dstarrepeater.service") || !slices.Contains(metricsCfg.units, "timeserver.service") {
		t.Fatalf("enabled settings: %+v", metricsCfg)
	}
	seen := map[string]bool{}
	for _, u := range metricsCfg.units {
		if seen[u] {
			t.Fatalf("%s listed twice", u)
		}
		seen[u] = true
	}
}
