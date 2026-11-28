package main

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// /api/status, the HTML page at / and /api/last_heard.php are built from the
// same inputs as /api/dashboard: the radio log follower (journal or files, by
// RADIO_LOG_SOURCE), the process table and the MMDVMHost INI. Nothing here
// forks systemctl or journalctl.

type Signal struct {
	State, Detail, Source string
	At                    time.Time
}

type Status struct {
	Node           string
	Modem, Master  Signal
	Radio          RadioInfo
	Heard          []HeardRow
	HeardAvailable bool
	UpdatedAt      time.Time
}

// radioLogOrigin names where the radio log records of a unit come from.
func radioLogOrigin(unit, root string) string {
	if radioLogSource == "journal" {
		return "journal: " + unit
	}
	return "log: " + filepath.Join(gospotLogDir, root+"-*.log")
}

// modemSignal: down when MMDVMHost is not running, otherwise what MMDVMHost
// last logged about the modem.
func modemSignal(running bool, e logEvidence, now time.Time) Signal {
	if !running {
		return Signal{State: "down", Detail: "MMDVMHost не запущен.", Source: "process: MMDVMHost", At: now}
	}
	s := Signal{State: "unknown", Detail: "В журнале нет записи о модеме с момента запуска панели.",
		Source: radioLogOrigin(modemUnit, "MMDVM"), At: now}
	if e.state != "" {
		s.State, s.Detail = e.state, e.detail
		if !e.at.IsZero() {
			s.At = e.at
		}
	}
	return s
}

// masterPath is the daemon that logs into the DMR master, chosen as the DMR
// Network cell of /api/dashboard chooses it (dmrViaGateway): DMRGateway when
// MMDVMHost's DMR network points at the local gateway, otherwise MMDVMHost
// itself (Type=Direct). unit and root name its journal unit and log files.
func (in dashInputs) masterPath() (daemon, unit, root string) {
	if in.dmrViaGateway() {
		return "DMRGateway", masterUnit, "DMRGateway"
	}
	return "MMDVMHost", modemUnit, "MMDVM"
}

// masterSignal: unknown when the panel cannot read MMDVMHost's configuration
// (nothing tells which daemon holds the login); off when its DMR network is
// disabled; down when the daemon of masterPath is not running; otherwise the
// DMR master login that daemon last logged, the same state the DMR Network
// cell turns amber on. login and at are the evidence of the masterPath unit.
func masterSignal(in dashInputs, login int, at, now time.Time) Signal {
	if !in.host.loaded() {
		return Signal{State: "unknown", Detail: "Панель не может прочитать конфигурацию MMDVMHost.",
			Source: "config: " + mmdvmINI.location(), At: now}
	}
	if !in.enabled("DMR") || !in.enabled("DMR Network") {
		return Signal{State: "off", Detail: "Сеть DMR выключена в конфигурации MMDVMHost.",
			Source: "config: " + mmdvmINI.location(), At: now}
	}
	daemon, unit, root := in.masterPath()
	if !in.running(daemon) {
		return Signal{State: "down", Detail: daemon + " не запущен.", Source: "process: " + daemon, At: now}
	}
	s := Signal{State: "unknown", Detail: "В журнале нет записи о входе на мастер-сервер с момента запуска панели.",
		Source: radioLogOrigin(unit, root), At: now}
	switch login {
	case 1:
		s.State, s.Detail = "up", daemon+" подтвердил вход на мастер-сервер."
	case -1:
		s.State, s.Detail = "down", daemon+" сообщил об отказе входа или потере связи с мастер-сервером."
	}
	if login != 0 && !at.IsZero() {
		s.At = at
	}
	return s
}

func buildStatus(now time.Time) Status {
	node, _ := os.Hostname()
	in := dashInputs{procs: runningProcesses(), host: mmdvmINI.load()}
	_, unit, _ := in.masterPath()
	modem, login, loginAt := journal.evidence(unit)
	rows, _, ok := recentHeard.live()
	return Status{Node: node, Radio: readRadio(), Heard: rows, HeardAvailable: ok, UpdatedAt: now.UTC(),
		Modem:  modemSignal(in.running("MMDVMHost"), modem, now.UTC()),
		Master: masterSignal(in, login, loginAt, now.UTC())}
}

// statusSource shares one Status between viewers, rebuilt at most every
// second (the operator page polls every 5 s).
type statusSource struct {
	mu    sync.Mutex
	snap  Status
	built time.Time
	build func(time.Time) Status
}

func newStatusSource() *statusSource { return &statusSource{build: buildStatus} }

func (s *statusSource) get() *Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := time.Now(); s.built.IsZero() || now.Sub(s.built) > time.Second {
		s.snap, s.built = s.build(now), now
	}
	snap := s.snap
	return &snap
}
