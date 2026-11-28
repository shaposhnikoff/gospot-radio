package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// journalState holds what the classic dashboard derives from MMDVMHost and
// DMRGateway logs. A single long-running `journalctl -f` feeds it, so a page
// refresh never forks a log scan.
type journalState struct {
	mu       sync.Mutex
	firmware string
	tcxo     string
	// DMR master login per unit: 1 logged in, -1 failed/timed out, 0 unknown,
	// and when it last changed.
	login   map[string]int
	loginAt map[string]time.Time
	// The modem as MMDVMHost last reported it (modemRules), for /api/status.
	modem logEvidence
}

// logEvidence is the latest radio log record that matched a diagnostic rule.
type logEvidence struct {
	state, detail string
	at            time.Time
}

var journal = journalState{login: map[string]int{}, loginAt: map[string]time.Time{}}

var protocolLine = regexp.MustCompile(`MMDVM protocol version: [0-9]+, description: (.+)$`)
var tcxoPattern = regexp.MustCompile(`([0-9]{2}\.[0-9]{3,4}) ?M[Hh]z`)

// DMR master login events as MMDVMHost (DMR network Type=Direct: "DMR, Logged
// into the master successfully") and DMRGateway ("BrandMeister, Login to the
// master has failed, retrying login"; "XLX, Connection to the master has timed
// out, retrying connection") log them: "<network>, <event>" at the start of a
// record, so a talker alias or other embedded text is not an event.
var loginOK = regexp.MustCompile(eventPrefix + `[^,]*, (?i:[^,"'()]*master[^,"'()]*successfully)`)
var loginFail = regexp.MustCompile(eventPrefix + `[^,]*, (?i:[^,"'()]*master[^,"'()]*(failed|timed out))`)

// loginGrep finds the same records with journalctl --grep (lower case, so
// case-insensitive); observe applies the exact patterns.
const loginGrep = "master.*(successfully|failed|timed out)"

// observe applies one radio log record written at the time at.
func (j *journalState) observe(unit, message string, at time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.login == nil {
		j.login = map[string]int{}
	}
	if j.loginAt == nil {
		j.loginAt = map[string]time.Time{}
	}
	if unit == modemUnit {
		for i, m := range modemDiagnostic.matchers {
			if m.MatchString(message) {
				j.modem = logEvidence{modemDiagnostic.rules[i].state, modemDiagnostic.rules[i].detail, at}
				break
			}
		}
	}
	if m := protocolLine.FindStringSubmatch(message); m != nil {
		j.firmware = modemFirmware(m[1])
		j.tcxo = ""
		if t := tcxoPattern.FindStringSubmatch(m[1]); t != nil {
			j.tcxo = t[1] + " MHz"
		}
	}
	switch {
	case loginOK.MatchString(message):
		j.login[unit], j.loginAt[unit] = 1, at
	case loginFail.MatchString(message):
		j.login[unit], j.loginAt[unit] = -1, at
	}
}

// evidence returns the modem record and the master login of unit (the one
// masterPath names) with its time.
func (j *journalState) evidence(unit string) (modem logEvidence, login int, loginAt time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.modem, j.login[unit], j.loginAt[unit]
}

func (j *journalState) snapshot() (firmware, tcxo string, login map[string]int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	login = make(map[string]int, len(j.login))
	for k, v := range j.login {
		login[k] = v
	}
	return j.firmware, j.tcxo, login
}

var firmwareVersion = regexp.MustCompile(`^v?([0-9][0-9A-Za-z.]*)`)

// modemFirmware reproduces the classic "Type:version" labels from the modem
// description, e.g. "MMDVM_HS_Dual_Hat-v1.5.2 ..." -> "HS_Hat:v1.5.2".
func modemFirmware(desc string) string {
	token := func(rest string, trimV bool) string {
		rest = strings.Fields(rest + " ")[0]
		if trimV {
			rest = strings.TrimLeft(rest, "v")
		}
		if len(rest) > 12 {
			rest = rest[:12]
		}
		return rest
	}
	for _, p := range []struct {
		prefix, label string
		trimV         bool
	}{
		{"MMDVM_HS_Dual_Hat-", "HS_Hat:", false},
		{"MMDVM_HS_Hat-", "HS_Hat:", false},
		{"D2RG_MMDVM_HS-", "HS_Hat:", false},
		{"MMDVM_HS-", "MMDVM_HS:", true},
		{"MMDVM_HS ", "MMDVM_HS:", true},
		{"MMDVM_MDO ", "MMDVM_MDO:", true},
		{"ZUMspot-", "ZUMspot:", false},
		{"ZUMspot ", "ZUMspot:", false},
	} {
		if rest, ok := strings.CutPrefix(desc, p.prefix); ok {
			return p.label + token(rest, p.trimV)
		}
	}
	if strings.Contains(desc, "DVMEGA") {
		if len(desc) > 15 {
			return desc[:15]
		}
		return desc
	}
	if rest, ok := strings.CutPrefix(desc, "MMDVM "); ok {
		v := token(rest, false)
		if m := firmwareVersion.FindString(v); m != "" {
			v = m
		}
		if len(v) > 8 {
			v = v[:8]
		}
		return "MMDVM:" + v
	}
	return ""
}

type followRecord struct {
	Message    string `json:"MESSAGE"`
	Unit       string `json:"_SYSTEMD_UNIT"`
	Stamp      string `json:"__REALTIME_TIMESTAMP"`
	Cursor     string `json:"__CURSOR"`
	Invocation string `json:"_SYSTEMD_INVOCATION_ID"`
}

// followJournal keeps one journalctl process attached to the radio units and
// restarts it after the last seen cursor if it exits.
func followJournal(ctx context.Context) {
	primeJournal(ctx, runDiagnostic)
	cursor := ""
	for ctx.Err() == nil {
		args := []string{"--system", "-q", "--no-pager", "-b", "-f", "-o", "json",
			"--output-fields=MESSAGE,_SYSTEMD_UNIT,_SYSTEMD_INVOCATION_ID",
			"-u", modemUnit, "-u", masterUnit}
		if cursor == "" {
			args = append(args, "-n", "400")
		} else {
			args = append(args, "--after-cursor="+cursor)
		}
		cmd := exec.CommandContext(ctx, "journalctl", args...)
		out, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			s := bufio.NewScanner(out)
			s.Buffer(make([]byte, 64<<10), 64<<10)
			for s.Scan() {
				var r followRecord
				if json.Unmarshal(s.Bytes(), &r) != nil {
					continue
				}
				cursor = r.Cursor
				applyRecord(r, time.Now())
			}
			_ = cmd.Wait()
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func applyRecord(r followRecord, now time.Time) {
	if r.Unit != modemUnit && r.Unit != masterUnit {
		return
	}
	at := now
	if us, err := strconv.ParseInt(r.Stamp, 10, 64); err == nil && us > 0 {
		at = time.UnixMicro(us).UTC()
	}
	journal.observe(r.Unit, r.Message, at)
	if r.Unit == modemUnit {
		recentHeard.stream(heardRecordJSON{Message: r.Message, Stamp: r.Stamp, Cursor: r.Cursor, Invocation: r.Invocation}, now)
	}
}

// primeJournal reads the modem banner and each unit's last DMR master login
// event since boot: both are written once at start-up or on reconnect,
// usually long before the tail the follower begins with.
func primeJournal(ctx context.Context, run diagRun) {
	for _, q := range []struct{ unit, grep string }{
		{modemUnit, "MMDVM protocol version"}, {modemUnit, loginGrep}, {masterUnit, loginGrep},
	} {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		out, err := run(qctx, "journalctl", "--system", "-q", "--no-pager", "-b", "-u", q.unit,
			"--grep="+q.grep, "-n", "1", "-o", "json", "--output-fields=MESSAGE")
		cancel()
		var r followRecord
		if err == nil && json.Unmarshal(bytes.TrimSpace(out), &r) == nil {
			r.Unit = q.unit
			applyBanner(r)
		}
	}
}

// applyBanner records a modem banner or login event found when the follower
// starts; unlike applyRecord it does not feed the heard list.
func applyBanner(r followRecord) {
	at := time.Time{}
	if us, err := strconv.ParseInt(r.Stamp, 10, 64); err == nil && us > 0 {
		at = time.UnixMicro(us).UTC()
	}
	journal.observe(r.Unit, strings.TrimSpace(r.Message), at)
}
