package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// modemLastError is the last error MMDVMHost left, for the network status
// monitor and gospot doctor when it does not run (issue #30): the newer of
//
//   - the last line its unit's own processes wrote to the journal: MMDVMHost's
//     stderr, which in the foreground (gospot-radio-foreground) holds an
//     assertion such as "Assertion `!device.empty()' failed.", or the start
//     condition's "mmdvmhost: not started: ..." reason;
//   - the last E:/F: line (or a bare assertion, which daemon mode wrote into
//     the log) of today's or yesterday's MMDVM log in GOSPOT_LOG_DIR.
//
// Secrets are masked; "" when there is none.
func modemLastError(ctx context.Context, run diagRun, now time.Time) string {
	var line string
	var at time.Time
	if run != nil && modemUnit != "" {
		jctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		out, err := run(jctx, "journalctl", "--system", "-q", "--no-pager", "-b", "_SYSTEMD_UNIT="+modemUnit,
			"-n", "1", "-o", "json", "--output-fields=MESSAGE")
		cancel()
		if err == nil {
			line, at = journalLastMessage(out)
		}
	}
	if l, t := mmdvmLogLastError(now); l != "" && (line == "" || t.After(at)) {
		line = l
	}
	line = strings.TrimSpace(maskedText([]byte(line)))
	if len(line) > 240 {
		line = line[:240] + "…"
	}
	return line
}

// journalLastMessage reads the last record of journalctl -o json output.
func journalLastMessage(out []byte) (string, time.Time) {
	lines := bytes.Split(bytes.TrimSpace(out), []byte{'\n'})
	var e struct {
		Message any    `json:"MESSAGE"`
		Stamp   string `json:"__REALTIME_TIMESTAMP"`
	}
	if len(lines) == 0 || json.Unmarshal(lines[len(lines)-1], &e) != nil {
		return "", time.Time{}
	}
	msg, _ := e.Message.(string) // journald sends binary messages as byte arrays
	us, _ := strconv.ParseInt(e.Stamp, 10, 64)
	return msg, time.UnixMicro(us)
}

// mmdvmLogLastError is the last error line of the newest MMDVM daily log.
func mmdvmLogLastError(now time.Time) (string, time.Time) {
	for _, day := range []time.Time{now, now.Add(-24 * time.Hour)} {
		p := filepath.Join(gospotLogDir, "MMDVM-"+day.UTC().Format("2006-01-02")+".log")
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		// Only the tail: a busy day's log is megabytes.
		if st, err := f.Stat(); err == nil && st.Size() > 64<<10 {
			_, _ = f.Seek(st.Size()-64<<10, io.SeekStart)
		}
		last, stamp := "", time.Time{}
		modTime := time.Time{}
		if st, err := f.Stat(); err == nil {
			modTime = st.ModTime()
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 64<<10)
		for sc.Scan() {
			l := sc.Text()
			switch {
			case (strings.HasPrefix(l, "E: ") || strings.HasPrefix(l, "F: ")) && len(l) > 26:
				t, err := time.Parse("2006-01-02 15:04:05.000", l[3:26])
				if err != nil {
					t = modTime
				}
				last, stamp = l, t
			case strings.Contains(l, "Assertion") && strings.Contains(l, "failed"):
				last, stamp = l, modTime
			}
		}
		f.Close()
		if last != "" {
			return last, stamp
		}
	}
	return "", time.Time{}
}
