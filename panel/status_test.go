package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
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
	evidence := func() (Signal, Signal) {
		modem, login, at := journal.evidence(masterUnit)
		return modemSignal(true, modem, now), masterSignal(true, login, at, now)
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
	if s := masterSignal(false, login, at, now); s.State != "down" || s.Source != "process: DMRGateway" {
		t.Fatalf("stopped DMRGateway: %+v", s)
	}
	radioLogSource = "journal"
	if s := modemSignal(true, modem, now); s.Source != "journal: "+modemUnit {
		t.Fatalf("journal source: %+v", s)
	}
}

// The banner primeFirmware finds in the journal sets firmware and modem state.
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
