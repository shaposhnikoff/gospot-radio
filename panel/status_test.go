package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func resetJournal(t *testing.T) {
	t.Helper()
	reset := func() {
		journal.mu.Lock()
		journal.firmware, journal.tcxo, journal.modem = "", "", logEvidence{}
		journal.login, journal.loginAt = map[string]int{}, map[string]time.Time{}
		journal.mu.Unlock()
	}
	reset()
	t.Cleanup(reset)
}

// /api/status reads the same log follower as /api/dashboard, so with
// RADIO_LOG_SOURCE=files the modem and master come from the log files.
func TestStatusSignalsFromTheSharedLogFollower(t *testing.T) {
	resetJournal(t)
	saved := radioLogSource
	t.Cleanup(func() { radioLogSource = saved })
	radioLogSource = "files"
	now := time.Now().UTC().Truncate(time.Millisecond)
	stamp := func(d time.Duration) string { return now.Add(d).Format("2006-01-02 15:04:05.000") }
	feed := func(unit, line string, d time.Duration) {
		applyRecord(followRecord{Message: strings.ReplaceAll(line, "@", stamp(d)), Unit: unit, Invocation: "file",
			Stamp: itoa(now.Add(d).UnixMicro())}, now)
	}
	gateway := dashInputs{host: parseINI(strings.NewReader(statusGatewayHost)), procs: map[string]bool{"MMDVMHost": true, "DMRGateway": true}}
	evidence := func() (Signal, Signal) {
		modem, login, at := journal.evidence(masterUnit)
		return modemSignal(true, modem, now), masterSignal(gateway, login, at, now)
	}

	m, master := evidence()
	if m.State != "unknown" || master.State != "unknown" || m.Source != "log: "+filepath.Join(gospotLogDir, "MMDVM-*.log") ||
		master.Source != "log: "+filepath.Join(gospotLogDir, "DMRGateway-*.log") {
		t.Fatalf("before any record: %+v %+v", m, master)
	}
	feed(modemUnit, "I: @ MMDVM protocol version: 1, description: MMDVM_HS_Hat-v1.4.17 20190529 14.7456MHz ADF7021", -time.Hour)
	feed(masterUnit, "M: @ DMR Network 1, Logged into the master successfully", -50*time.Minute)
	m, master = evidence()
	if m.State != "up" || !m.At.Equal(now.Add(-time.Hour)) || master.State != "up" || !master.At.Equal(now.Add(-50*time.Minute)) {
		t.Fatalf("after banner and login: %+v %+v", m, master)
	}
	feed(modemUnit, "E: @ No reply from the modem for some time, resetting it", -time.Minute)
	feed(masterUnit, "E: @ DMR Network 1, Login to the master has failed, retrying login", -30*time.Second)
	m, master = evidence()
	if m.State != "down" || master.State != "down" || !master.At.Equal(now.Add(-30*time.Second)) {
		t.Fatalf("after errors: %+v %+v", m, master)
	}
	// A record text inside a lookup is not an event.
	feed(modemUnit, "M: @ DMR Slot 2, received RF voice header from MMDVM protocol version: 1, description: x", 0)
	if m, _ = evidence(); m.State != "down" {
		t.Fatalf("embedded text changed the modem: %+v", m)
	}
	// A stopped daemon is down whatever its log says.
	modem, login, at := journal.evidence(masterUnit)
	if s := modemSignal(false, modem, now); s.State != "down" || s.Source != "process: MMDVMHost" {
		t.Fatalf("stopped MMDVMHost: %+v", s)
	}
	gateway.procs["DMRGateway"] = false
	if s := masterSignal(gateway, login, at, now); s.State != "down" || s.Detail != "DMRGateway не запущен." || s.Source != "process: DMRGateway" {
		t.Fatalf("stopped DMRGateway: %+v", s)
	}
	radioLogSource = "journal"
	if s := modemSignal(true, modem, now); s.Source != "journal: "+modemUnit {
		t.Fatalf("journal source: %+v", s)
	}
}

// MMDVMHost with the gateway path (Type=Gateway, or the DMR network address
// is the local DMRGateway) and with a direct master connection (Type=Direct).
const statusGatewayHost = "[DMR]\nEnable=1\n[DMR Network]\nEnable=1\nType=Gateway\nRemoteAddress=127.0.0.1\n"
const statusDirectHost = "[DMR]\nEnable=1\n[DMR Network]\nEnable=1\nType=Direct\nAddress=2061.master.brandmeister.network\nPort=62031\n"

// With Type=Direct MMDVMHost logs into the master itself: the signal comes
// from MMDVMHost's log, never from DMRGateway (not needed, not running), and
// agrees with the DMR Net cell of /api/dashboard.
func TestStatusMasterDirect(t *testing.T) {
	resetJournal(t)
	saved := radioLogSource
	t.Cleanup(func() { radioLogSource = saved })
	radioLogSource = "files"
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	in := dashInputs{host: parseINI(strings.NewReader(statusDirectHost)), procs: map[string]bool{"MMDVMHost": true}}
	if daemon, unit, _ := in.masterPath(); daemon != "MMDVMHost" || unit != modemUnit {
		t.Fatalf("direct path: %s %s", daemon, unit)
	}
	signal := func() Signal {
		_, unit, _ := in.masterPath()
		_, login, at := journal.evidence(unit)
		return masterSignal(in, login, at, now)
	}
	netCell := func() string {
		_, _, login := journal.snapshot()
		in.login = login
		return in.cell("DMR Network").State
	}
	logSource := "log: " + filepath.Join(gospotLogDir, "MMDVM-*.log")
	if s := signal(); s.State != "unknown" || s.Source != logSource || !s.At.Equal(now) || netCell() != "on" {
		t.Fatalf("nothing logged yet: %+v %s", s, netCell())
	}
	// A DMRGateway login does not count for MMDVMHost's own connection.
	journal.observe(masterUnit, "M: 2026-11-28 11:00:00.000 BrandMeister, Logged into the master successfully", now.Add(-time.Hour))
	if s := signal(); s.State != "unknown" {
		t.Fatalf("gateway evidence used for a direct connection: %+v", s)
	}
	journal.observe(modemUnit, "M: 2026-11-28 11:50:00.000 DMR, Logged into the master successfully", now.Add(-10*time.Minute))
	if s := signal(); s.State != "up" || s.Detail != "MMDVMHost подтвердил вход на мастер-сервер." || s.Source != logSource ||
		!s.At.Equal(now.Add(-10*time.Minute)) || netCell() != "on" {
		t.Fatalf("logged in: %+v %s", s, netCell())
	}
	// A talker alias or lookup that merely contains the words is not an event.
	for _, line := range []string{
		`M: 2026-11-28 11:55:00.000 DMR Slot 2, Talker Alias "master failed"`,
		"M: 2026-11-28 11:55:00.000 DMR Slot 2, received network voice header from M0ABC (master, failed) to TG 91",
	} {
		journal.observe(modemUnit, line, now.Add(-5*time.Minute))
		if s := signal(); s.State != "up" {
			t.Fatalf("%q changed the login: %+v", line, s)
		}
	}
	for _, line := range []string{
		"E: 2026-11-28 11:58:00.000 DMR, Connection to the master has timed out, retrying connection",
		"E: 2026-11-28 11:58:00.000 DMR, Login to the master has failed, retrying login",
	} {
		resetJournal(t)
		journal.observe(modemUnit, line, now.Add(-2*time.Minute))
		if s := signal(); s.State != "down" || s.Detail != "MMDVMHost сообщил об отказе входа или потере связи с мастер-сервером." ||
			!s.At.Equal(now.Add(-2*time.Minute)) || netCell() != "warn" {
			t.Fatalf("%q: %+v %s", line, s, netCell())
		}
	}
	radioLogSource = "journal"
	if s := signal(); s.Source != "journal: "+modemUnit {
		t.Fatalf("journal source: %+v", s)
	}
	// MMDVMHost stopped: down because of MMDVMHost, the cell is red.
	in.procs["MMDVMHost"] = false
	if s := signal(); s.State != "down" || s.Detail != "MMDVMHost не запущен." || s.Source != "process: MMDVMHost" || netCell() != "fail" {
		t.Fatalf("stopped MMDVMHost: %+v %s", s, netCell())
	}
	// Without Type the address decides, as for the dashboard: a remote one is direct.
	in.host = parseINI(strings.NewReader("[DMR]\nEnable=1\n[DMR Network]\nEnable=1\nAddress=203.0.113.5\n"))
	if daemon, _, _ := in.masterPath(); daemon != "MMDVMHost" {
		t.Fatalf("remote address: %s", daemon)
	}
}

// The gateway path: DMRGateway's process and log decide, whatever MMDVMHost logs.
func TestStatusMasterGateway(t *testing.T) {
	resetJournal(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, host := range []string{statusGatewayHost, "[DMR]\nEnable=1\n[DMR Network]\nEnable=1\nAddress=127.0.0.1\n"} {
		in := dashInputs{host: parseINI(strings.NewReader(host)), procs: map[string]bool{"MMDVMHost": true}}
		daemon, unit, _ := in.masterPath()
		if daemon != "DMRGateway" || unit != masterUnit {
			t.Fatalf("gateway path: %s %s", daemon, unit)
		}
		_, login, at := journal.evidence(unit)
		if s := masterSignal(in, login, at, now); s.State != "down" || s.Detail != "DMRGateway не запущен." || s.Source != "process: DMRGateway" {
			t.Fatalf("gateway stopped: %+v", s)
		}
		in.procs["DMRGateway"] = true
		journal.observe(modemUnit, "M: 2026-11-28 11:00:00.000 DMR, Logged into the master successfully", now)
		_, login, at = journal.evidence(unit)
		if s := masterSignal(in, login, at, now); s.State != "unknown" {
			t.Fatalf("MMDVMHost evidence used for the gateway: %+v", s)
		}
		journal.observe(masterUnit, "M: 2026-11-28 11:00:00.000 BrandMeister, Logged into the master successfully", now)
		_, login, at = journal.evidence(unit)
		if s := masterSignal(in, login, at, now); s.State != "up" || s.Detail != "DMRGateway подтвердил вход на мастер-сервер." {
			t.Fatalf("gateway login: %+v", s)
		}
		resetJournal(t)
	}
}

// DMR or its network disabled: the master is off, not down.
func TestStatusMasterOff(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, host := range []string{
		"[DMR]\nEnable=1\n[DMR Network]\nEnable=0\nType=Direct\n",
		"[DMR]\nEnable=0\n[DMR Network]\nEnable=1\nType=Gateway\n",
		"",
	} {
		in := dashInputs{host: parseINI(strings.NewReader(host)), procs: map[string]bool{}}
		if s := masterSignal(in, -1, now, now); s.State != "off" || s.Detail != "Сеть DMR выключена в конфигурации MMDVMHost." ||
			s.Source != "config: "+mmdvmINI.location() {
			t.Fatalf("%q: %+v", host, s)
		}
	}
}

// An unreadable MMDVMHost configuration does not tell which daemon logs in:
// unknown, never "DMRGateway is not running" or "off".
func TestStatusMasterUnreadableConfig(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	in := dashInputs{host: iniData{}, procs: map[string]bool{}}
	if s := masterSignal(in, 1, now, now); s.State != "unknown" || s.Detail != "Панель не может прочитать конфигурацию MMDVMHost." ||
		s.Source != "config: "+mmdvmINI.location() {
		t.Fatalf("unreadable: %+v", s)
	}
}

// The banner primeJournal finds in the journal sets firmware and modem state.
func TestStatusBannerPrime(t *testing.T) {
	resetJournal(t)
	at := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	applyBanner(followRecord{Unit: modemUnit, Stamp: itoa(at.UnixMicro()),
		Message: "MMDVM protocol version: 1, description: MMDVM_HS_Hat-v1.4.17 20190529 14.7456MHz ADF7021\n"})
	fw, _, _ := journal.snapshot()
	modem, _, _ := journal.evidence(masterUnit)
	if fw != "HS_Hat:v1.4.17" || modem.state != "up" || !modem.at.Equal(at) {
		t.Fatalf("fw=%q modem=%+v", fw, modem)
	}
}

// primeJournal asks journalctl for the banner and each unit's last login.
func TestStatusPrimeJournal(t *testing.T) {
	resetJournal(t)
	at := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	var asked []string
	primeJournal(context.Background(), func(_ context.Context, name string, args ...string) ([]byte, error) {
		unit, grep := args[slices.Index(args, "-u")+1], ""
		for _, a := range args {
			if g, ok := strings.CutPrefix(a, "--grep="); ok {
				grep = g
			}
		}
		asked = append(asked, unit+" "+grep)
		msg := map[string]string{
			modemUnit + " MMDVM protocol version": "MMDVM protocol version: 1, description: MMDVM_HS_Hat-v1.4.17 20190529 14.7456MHz ADF7021",
			modemUnit + " " + loginGrep:           "M: 2026-11-28 08:00:00.000 DMR, Logged into the master successfully",
		}[unit+" "+grep]
		if msg == "" {
			return nil, errors.New("exit status 1") // no entry
		}
		b, _ := json.Marshal(map[string]string{"MESSAGE": msg, "__REALTIME_TIMESTAMP": itoa(at.UnixMicro())})
		return b, nil
	})
	want := []string{modemUnit + " MMDVM protocol version", modemUnit + " " + loginGrep, masterUnit + " " + loginGrep}
	if !slices.Equal(asked, want) {
		t.Fatalf("queries %q, want %q", asked, want)
	}
	fw, _, _ := journal.snapshot()
	_, login, loginAt := journal.evidence(modemUnit)
	_, gw, _ := journal.evidence(masterUnit)
	if fw != "HS_Hat:v1.4.17" || login != 1 || !loginAt.Equal(at) || gw != 0 {
		t.Fatalf("fw=%q login=%d at=%v gateway=%d", fw, login, loginAt, gw)
	}
}

// The JSON keeps the shape the operator console (runtime.ts asSnapshot) reads.
func TestStatusEndpointShape(t *testing.T) {
	at := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	builds := 0
	status := &statusSource{build: func(now time.Time) Status {
		builds++
		return Status{Node: "fixture", UpdatedAt: at, HeardAvailable: true,
			Modem:  Signal{State: "up", Detail: "d", Source: "log: x", At: at},
			Master: Signal{State: "down", Detail: "d", Source: "process: DMRGateway", At: at},
			Radio:  RadioInfo{Callsign: "UT3UDX"}, Heard: []HeardRow{{At: at, Source: "RF", From: "M0ABC", To: "TG 91", Slot: "2"}}}
	}}
	mux := statusMux(&dashSnapshot{gather: func(time.Time) dashboard { return dashboard{} }}, status, nil)
	for i := 0; i < 3; i++ {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/status", nil))
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
			t.Fatalf("%d %v %s", w.Code, err, w.Body)
		}
		for _, key := range []string{"Node", "Modem", "Master", "Radio", "Heard", "HeardAvailable", "UpdatedAt"} {
			if _, ok := got[key]; !ok {
				t.Fatalf("missing %s: %s", key, w.Body)
			}
		}
		if m := got["Modem"].(map[string]any); m["State"] != "up" || m["Source"] != "log: x" || m["At"] != "2026-11-28T08:00:00Z" {
			t.Fatalf("modem: %v", m)
		}
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/last_heard.php?num_transmissions=1", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"callsign":"M0ABC"`) {
		t.Fatalf("last heard: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "UT3UDX") {
		t.Fatalf("status page: %d", w.Code)
	}
	if builds != 1 {
		t.Fatalf("status rebuilt %d times within a second", builds)
	}
}
