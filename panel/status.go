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

// masterSignal: the DMR master login DMRGateway last logged, the same state
// the DMR Network cell of /api/dashboard turns amber on.
func masterSignal(running bool, login int, at, now time.Time) Signal {
	if !running {
		return Signal{State: "down", Detail: "DMRGateway не запущен.", Source: "process: DMRGateway", At: now}
	}
	s := Signal{State: "unknown", Detail: "В журнале нет записи о входе на мастер-сервер с момента запуска панели.",
		Source: radioLogOrigin(masterUnit, "DMRGateway"), At: now}
	switch login {
	case 1:
		s.State, s.Detail = "up", "DMRGateway подтвердил вход на мастер-сервер."
	case -1:
		s.State, s.Detail = "down", "DMRGateway сообщил об отказе входа или потере связи с мастер-сервером."
	}
	if login != 0 && !at.IsZero() {
		s.At = at
	}
	return s
}

func buildStatus(now time.Time) Status {
	node, _ := os.Hostname()
	in := dashInputs{procs: runningProcesses()}
	modem, login, loginAt := journal.evidence(masterUnit)
	rows, _, ok := recentHeard.live()
	return Status{Node: node, Radio: readRadio(), Heard: rows, HeardAvailable: ok, UpdatedAt: now.UTC(),
		Modem:  modemSignal(in.running("MMDVMHost"), modem, now.UTC()),
		Master: masterSignal(in.running("DMRGateway"), login, loginAt, now.UTC())}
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
