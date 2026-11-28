package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Live Logs (admin/live_modem_log.php) with a source selector: LOG_SOURCES in
// gospot.conf lists what the page may show. The browser only ever sends a
// source id; paths and unit names stay on the board.

const (
	liveLogPath      = "/manage/api/livelog"
	liveLogDownload  = liveLogPath + "/download"
	liveLogSources   = liveLogPath + "/sources"
	logHistory       = 64 << 10 // bytes of history the first poll of a chosen source shows
	journalHistory   = 200      // journal entries the first poll of a unit source shows
	journalDownload  = 10000    // journal entries a unit download holds
	journalDownCap   = 8 << 20  // bytes of journalctl output a download keeps
	logDays          = 62       // newest days offered for a file source
	logDayBack       = 400      // oldest day accepted, in days before today
	maxLogSources    = 64
	maxLogPrefixes   = 4
	logSourceFile    = "file"
	logSourceUnit    = "unit"
	logSourcePath    = "path"
	classicSourceID  = "mmdvmhost"
	dstarSourceID    = "dstarrepeater"
	journalSlotCount = 2
)

type logSource struct {
	ID, Kind, Label string
	Prefixes        []string // file: daily file prefixes in GOSPOT_LOG_DIR, tried in order
	Path            string   // path: the fixed file
	Unit            string   // unit: the journald unit; file and path: the service shown as running
	Conf            string   // file: the program's configuration (CONF_<ID>), "" when gospot.conf names none
}

// Set from LOG_SOURCES by applySettings.
var logSources []logSource

var (
	logSourceID    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	logSourceLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{0,31}$`)
	logFilePrefix  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	logPathKey     = regexp.MustCompile(`^[A-Z][A-Z0-9_]*_LOG$`)
	serviceUnit    = regexp.MustCompile(`^[A-Za-z0-9@_.-]{1,240}\.service$`)
	logDay         = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	journalCursor  = regexp.MustCompile(`^[A-Za-z0-9=;_-]{1,512}$`)
)

// parseLogSources reads LOG_SOURCES: comma separated id:kind:value:label[:unit].
func parseLogSources(s settings) ([]logSource, error) {
	v := s["LOG_SOURCES"]
	entries := strings.Split(v, ",")
	if v == "" || len(entries) > maxLogSources {
		return nil, fmt.Errorf("LOG_SOURCES must list 1 to %d sources", maxLogSources)
	}
	var out []logSource
	seen := map[string]bool{}
	for i, entry := range entries {
		bad := func(why string) error { return fmt.Errorf("LOG_SOURCES entry %d (%q): %s", i+1, entry, why) }
		f := strings.Split(entry, ":")
		if len(f) < 4 || len(f) > 5 {
			return nil, bad("expected id:kind:value:label[:unit]")
		}
		src := logSource{ID: f[0], Kind: f[1], Label: f[3]}
		if !logSourceID.MatchString(src.ID) {
			return nil, bad("id must be 1 to 32 of a-z, 0-9, _ and -")
		}
		if seen[src.ID] {
			return nil, bad("duplicate id")
		}
		seen[src.ID] = true
		if !logSourceLabel.MatchString(src.Label) {
			return nil, bad("label must be 1 to 32 of A-Z, a-z, 0-9, _ . + and -")
		}
		switch src.Kind {
		case logSourceFile:
			src.Prefixes = strings.Split(f[2], "+")
			if len(src.Prefixes) > maxLogPrefixes {
				return nil, bad(fmt.Sprintf("at most %d file prefixes", maxLogPrefixes))
			}
			for _, p := range src.Prefixes {
				if !logFilePrefix.MatchString(p) {
					return nil, bad("file prefix must be a plain file name start")
				}
			}
			src.Conf = logSourceConf(s, src.ID)
		case logSourceUnit:
			if len(f) == 5 {
				return nil, bad("a unit source names its unit as the value")
			}
			src.Unit = f[2]
		case logSourcePath:
			if !logPathKey.MatchString(f[2]) {
				return nil, bad("path value must be a gospot.conf key ending in _LOG")
			}
			p, err := s.abs(f[2])
			if err != nil {
				return nil, bad(err.Error())
			}
			src.Path = p
		default:
			return nil, bad("kind must be file, unit or path")
		}
		if len(f) == 5 {
			src.Unit = f[4]
		}
		if src.Unit != "" && !serviceUnit.MatchString(src.Unit) {
			return nil, bad("unit must be a systemd service name")
		}
		out = append(out, src)
	}
	return out, nil
}

func findLogSource(id string) (logSource, bool) {
	i := slices.IndexFunc(logSources, func(s logSource) bool { return s.ID == id })
	if i < 0 {
		return logSource{}, false
	}
	return logSources[i], true
}

// defaultLogSource is the source the classic page (no source) shows:
// MMDVMHost, or DStarRepeater with that controller, as liveLogFile does.
func defaultLogSource() string {
	want := classicSourceID
	if _, err := os.Stat(markerDStarRepeater); err == nil {
		want = dstarSourceID
	}
	if _, ok := findLogSource(want); ok || len(logSources) == 0 {
		return want
	}
	return logSources[0].ID
}

// file is the source's log for day: the first prefix with a regular file,
// otherwise the first prefix's name.
func (src logSource) file(day string) string {
	if src.Kind == logSourcePath {
		return src.Path
	}
	for _, p := range src.Prefixes {
		name := filepath.Join(gospotLogDir, p+"-"+day+".log")
		if st, err := os.Lstat(name); err == nil && st.Mode().IsRegular() {
			return name
		}
	}
	return filepath.Join(gospotLogDir, src.Prefixes[0]+"-"+day+".log")
}

// days lists the days with a log file, newest first.
func (src logSource) days(entries []os.DirEntry) []string {
	var days []string
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		name := e.Name()
		for _, p := range src.Prefixes {
			day, ok := strings.CutPrefix(name, p+"-")
			if !ok {
				continue
			}
			day, ok = strings.CutSuffix(day, ".log")
			if ok && logDay.MatchString(day) && !slices.Contains(days, day) {
				if _, err := time.Parse(time.DateOnly, day); err == nil {
					days = append(days, day)
				}
			}
		}
	}
	slices.Sort(days)
	slices.Reverse(days)
	return days[:min(len(days), logDays)]
}

// --- Masking ----------------------------------------------------------------

// Values that look like secrets are replaced before a line leaves the board,
// in the page and in the download alike.
var (
	secretAssignment = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:passw(?:or)?d|passphrase|passcode|api[_-]?key|auth[_-]?key|secret|token|psk|authori[sz]ation|credentials?)[A-Za-z0-9_.-]*["']?[ \t]*[:=][ \t]*)(?:(?:bearer|basic|digest|token)[ \t]+)?(?:"[^"\n]*"|'[^'\n]*'|[^\s,;&"']+)`)
	secretURL        = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^/\s:@]*:)[^/\s@]+@`)
)

const hiddenValue = "<hidden>"

// maskSecrets masks secret-looking values in text, line by line.
func maskSecrets(text []byte) []byte {
	text = secretAssignment.ReplaceAll(text, []byte("${1}"+hiddenValue))
	return secretURL.ReplaceAll(text, []byte("${1}"+hiddenValue+"@"))
}

func maskedText(b []byte) string {
	return strings.ToValidUTF8(string(maskSecrets(b)), "�")
}

// copyMasked streams r to w line by line through maskSecrets.
func copyMasked(w io.Writer, r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadSlice('\n')
		if len(line) > 0 {
			if _, werr := w.Write(maskSecrets(line)); werr != nil {
				return werr
			}
		}
		switch {
		case err == nil, errors.Is(err, bufio.ErrBufferFull):
		case err == io.EOF:
			return nil
		default:
			return err
		}
	}
}

// --- Files ------------------------------------------------------------------

// openLog opens a regular file without following a final symlink.
func openLog(path string) (*os.File, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		if err == nil {
			err = &os.PathError{Op: "open", Path: path, Err: syscall.EINVAL}
		}
		return nil, nil, err
	}
	return f, st, nil
}

// tailLines returns the complete lines appended after offset, masked. A
// negative offset is a first poll: it starts history bytes before the end, at
// a line start (history 0 shows only new lines, as the classic page). A file
// that shrank restarts at zero. A line still being written waits for its end.
func tailLines(path string, offset, history int64) (tailReply, error) {
	f, st, err := openLog(path)
	if err != nil {
		return tailReply{Offset: max(offset, 0)}, err
	}
	defer f.Close()
	size := st.Size()
	first := offset < 0
	if first {
		offset = max(size-history, 0)
	} else if offset > size {
		offset = 0
	}
	buf := make([]byte, min(size-offset, logChunk))
	if _, err := f.ReadAt(buf, offset); err != nil && err != io.EOF {
		return tailReply{}, err
	}
	if first && offset > 0 { // started mid-line
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return tailReply{Offset: offset + int64(len(buf))}, nil
		}
		buf, offset = buf[i+1:], offset+int64(i+1)
	}
	end := bytes.LastIndexByte(buf, '\n') + 1
	if end == 0 && len(buf) == logChunk {
		end = len(buf) // one line longer than a chunk
	}
	return tailReply{Offset: offset + int64(end), Data: maskedText(buf[:end])}, nil
}

// --- Journal ----------------------------------------------------------------

type journalReader func(ctx context.Context, limit int, args ...string) ([]byte, error)

type liveLogDeps struct {
	journal journalReader
	diag    diagRun
}

var liveLogRuntime = liveLogDeps{readJournal, runDiagnostic}

var journalSlot = make(chan struct{}, journalSlotCount)

var errOutputFull = errors.New("output limit reached")

type cappedBuffer struct {
	bytes.Buffer
	limit int
	full  bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); len(p) > room {
		b.Buffer.Write(p[:max(room, 0)])
		b.full = true
		return 0, errOutputFull
	}
	return b.Buffer.Write(p)
}

// readJournal runs journalctl and keeps at most limit bytes of its output; a
// longer output is cut (journalctl then ends on the closed pipe).
func readJournal(ctx context.Context, limit int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "journalctl", args...)
	cmd.WaitDelay = 200 * time.Millisecond
	out := &cappedBuffer{limit: limit}
	cmd.Stdout = struct{ io.Writer }{out}
	err := cmd.Run()
	if out.full {
		err = nil
	}
	return out.Bytes(), err
}

func journalArgs(unit string) []string {
	return []string{"--system", "--quiet", "--no-pager", "-o", "json",
		"--output-fields=MESSAGE,SYSLOG_IDENTIFIER,_COMM,_PID", "-u", unit}
}

// journalText decodes a journal JSON field: a string, bytes as a number
// array (non-UTF-8 data) or, for a repeated field, the first value.
func journalText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var b []byte
	var nums []int
	if json.Unmarshal(raw, &nums) == nil {
		for _, n := range nums {
			b = append(b, byte(n))
		}
		return string(b)
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
		return journalText(list[0])
	}
	return ""
}

// journalLines formats journalctl -o json output like the radio logs
// ("2026-11-27 09:00:00.123 ident[pid]: message", UTC) and returns the
// cursor of the last complete entry.
func journalLines(out []byte) (text []byte, cursor string) {
	var buf bytes.Buffer
	end := bytes.LastIndexByte(out, '\n') + 1 // a cut last record is dropped
	for _, line := range bytes.Split(out[:end], []byte{'\n'}) {
		var e struct {
			Cursor  string          `json:"__CURSOR"`
			Stamp   string          `json:"__REALTIME_TIMESTAMP"`
			Message json.RawMessage `json:"MESSAGE"`
			Ident   json.RawMessage `json:"SYSLOG_IDENTIFIER"`
			Comm    json.RawMessage `json:"_COMM"`
			PID     json.RawMessage `json:"_PID"`
		}
		if len(line) == 0 || json.Unmarshal(line, &e) != nil || !journalCursor.MatchString(e.Cursor) {
			continue
		}
		cursor = e.Cursor
		us, err := strconv.ParseInt(e.Stamp, 10, 64)
		if err != nil || us <= 0 {
			continue
		}
		ident := journalText(e.Ident)
		if ident == "" {
			ident = journalText(e.Comm)
		}
		if pid := journalText(e.PID); pid != "" {
			ident += "[" + pid + "]"
		}
		msg := strings.ReplaceAll(journalText(e.Message), "\r", "")
		fmt.Fprintf(&buf, "%s %s: %s\n", time.UnixMicro(us).UTC().Format("2006-01-02 15:04:05.000"), ident, msg)
	}
	return buf.Bytes(), cursor
}

func journalBusy(w http.ResponseWriter) (release func(), ok bool) {
	select {
	case journalSlot <- struct{}{}:
		return func() { <-journalSlot }, true
	default:
		http.Error(w, "Журнал занят. Повторите позже.", 503)
		return nil, false
	}
}

// --- HTTP -------------------------------------------------------------------

type liveLogQuery struct {
	src            logSource
	hasSource      bool
	day            string // "" = today
	offset         int64  // -1 = not given
	cursor         string
	explicitDay    bool
	explicitOffset bool
}

// parseLiveLogQuery validates the query before any file or journal is touched.
func parseLiveLogQuery(raw string, now time.Time, download bool) (liveLogQuery, string) {
	q := liveLogQuery{offset: -1}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return q, "Некорректный запрос"
	}
	for k, v := range values {
		if len(v) != 1 || !slices.Contains([]string{"source", "day", "offset", "cursor"}, k) {
			return q, "Некорректный запрос"
		}
	}
	if id, ok := values["source"]; ok {
		src, found := findLogSource(id[0])
		if !logSourceID.MatchString(id[0]) || !found {
			return q, "Неизвестный журнал"
		}
		q.src, q.hasSource = src, true
	}
	if v, ok := values["offset"]; ok {
		n, err := strconv.ParseInt(v[0], 10, 64)
		if err != nil || n < 0 || download || (q.hasSource && q.src.Kind == logSourceUnit) {
			return q, "Некорректная позиция"
		}
		q.offset, q.explicitOffset = n, true
	}
	if v, ok := values["cursor"]; ok {
		if !journalCursor.MatchString(v[0]) || download || !q.hasSource || q.src.Kind != logSourceUnit {
			return q, "Некорректная позиция"
		}
		q.cursor = v[0]
	}
	if v, ok := values["day"]; ok {
		day, err := time.Parse(time.DateOnly, v[0])
		today := now.UTC().Truncate(24 * time.Hour)
		if !q.hasSource || q.src.Kind != logSourceFile || !logDay.MatchString(v[0]) || err != nil ||
			day.After(today) || day.Before(today.AddDate(0, 0, -logDayBack)) {
			return q, "Некорректная дата"
		}
		q.day, q.explicitDay = v[0], true
	}
	return q, ""
}

func serveLiveLog(w http.ResponseWriter, r *http.Request, deps liveLogDeps, now time.Time) {
	path := r.URL.EscapedPath()
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Метод не поддерживается", 405)
		return
	}
	if path == liveLogSources {
		if r.URL.RawQuery != "" {
			http.Error(w, "Параметры запроса не поддерживаются", 400)
			return
		}
		writeJSON(w, 200, liveLogSourceList(r.Context(), deps, now))
		return
	}
	download := path == liveLogDownload
	q, problem := parseLiveLogQuery(r.URL.RawQuery, now, download)
	if problem != "" {
		http.Error(w, problem, 400)
		return
	}
	today := now.UTC().Format(time.DateOnly)
	day := q.day
	if day == "" {
		day = today
	}
	file := ""
	switch {
	case !q.hasSource:
		file = liveLogFile(now) // the classic page
	case q.src.Kind == logSourceUnit:
		serveJournal(w, r, deps, q, today, download)
		return
	default:
		file = q.src.file(day)
	}
	if download {
		f, _, err := openLog(file)
		if err != nil {
			http.Error(w, "Журнал недоступен", 404)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", downloadName(filepath.Base(file))))
		_ = copyMasked(w, f)
		return
	}
	history := int64(0) // the classic page shows only new lines
	if q.hasSource {
		history = logHistory
	}
	reply, err := tailLines(file, q.offset, history)
	if err != nil {
		switch {
		case !os.IsNotExist(err):
			http.Error(w, "Журнал недоступен", 503)
			return
		case q.explicitDay && day != today:
			http.Error(w, "Нет журнала за этот день", 404)
			return
		}
	}
	writeJSON(w, 200, reply)
}

func serveJournal(w http.ResponseWriter, r *http.Request, deps liveLogDeps, q liveLogQuery, today string, download bool) {
	release, ok := journalBusy(w)
	if !ok {
		return
	}
	defer release()
	limit, timeout := logChunk, 5*time.Second
	args := journalArgs(q.src.Unit)
	switch {
	case download:
		limit, timeout = journalDownCap, 20*time.Second
		args = append(args, "-n", strconv.Itoa(journalDownload))
	case q.cursor == "":
		args = append(args, "-n", strconv.Itoa(journalHistory))
	default:
		args = append(args, "--after-cursor="+q.cursor)
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	out, err := deps.journal(ctx, limit, args...)
	if err != nil {
		if q.cursor != "" {
			// A cursor from a rotated or vacuumed journal: the page starts over.
			http.Error(w, "Позиция журнала устарела", 410)
			return
		}
		http.Error(w, "Журнал недоступен", 503)
		return
	}
	text, cursor := journalLines(out)
	if download {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q",
			downloadName(strings.TrimSuffix(q.src.Unit, ".service")+"-"+today+".log")))
		_, _ = w.Write(maskSecrets(text))
		return
	}
	if cursor == "" {
		cursor = q.cursor
	}
	writeJSON(w, 200, tailReply{Cursor: cursor, Data: maskedText(text)})
}

// downloadName prefixes the file name like download_modem_log.php does.
func downloadName(base string) string {
	host, _ := os.ReadFile(hostnameFile)
	if h := strings.TrimSpace(string(host)); h != "" && h != "gospot" && !strings.ContainsAny(h, "\"/\\\r\n") {
		return "GoSpot_" + h + "_" + base
	}
	return "GoSpot_" + base
}

type liveLogSourceInfo struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Kind      string   `json:"kind"`
	Available bool     `json:"available"`
	HasToday  bool     `json:"hasToday"`
	Reason    string   `json:"reason,omitempty"`
	Days      []string `json:"days,omitempty"`
	Running   *bool    `json:"running,omitempty"`
	// Logging says why the program writes no log GoSpot reads ([Log]
	// FileLevel 0 or missing, FilePath elsewhere); see logLevelIssue.
	Logging string `json:"logging,omitempty"`
}

type liveLogSourceReply struct {
	Default string              `json:"default"`
	Today   string              `json:"today"`
	Sources []liveLogSourceInfo `json:"sources"`
}

func liveLogSourceList(ctx context.Context, deps liveLogDeps, now time.Time) liveLogSourceReply {
	today := now.UTC().Format(time.DateOnly)
	entries, _ := os.ReadDir(gospotLogDir)
	states := unitStates(ctx, deps.diag)
	reply := liveLogSourceReply{Default: defaultLogSource(), Today: today, Sources: []liveLogSourceInfo{}}
	for _, src := range logSources {
		info := liveLogSourceInfo{ID: src.ID, Label: src.Label, Kind: src.Kind}
		switch src.Kind {
		case logSourceFile:
			info.Days = src.days(entries)
			info.Available = len(info.Days) > 0
			info.HasToday = slices.Contains(info.Days, today)
			if !info.Available {
				info.Reason = "no log files"
			} else if !info.HasToday {
				info.Reason = "no log today"
			}
			if src.Conf != "" {
				if _, err := os.Stat(src.Conf); err == nil {
					info.Logging, _ = logLevelIssue(src.Conf)
				}
			}
		case logSourcePath:
			if f, _, err := openLog(src.Path); err == nil {
				f.Close()
				info.Available, info.HasToday = true, true
			} else {
				info.Reason = "no log file"
			}
		case logSourceUnit:
			info.Available, info.HasToday = true, true
		}
		if state, ok := states[src.Unit]; ok {
			running := state == "active" || state == "reloading" || state == "activating"
			info.Running = &running
		}
		reply.Sources = append(reply.Sources, info)
	}
	return reply
}

// unitStates asks systemctl once for the state of every unit the sources name.
func unitStates(ctx context.Context, run diagRun) map[string]string {
	var units []string
	for _, src := range logSources {
		if src.Unit != "" && !slices.Contains(units, src.Unit) {
			units = append(units, src.Unit)
		}
	}
	states := map[string]string{}
	if len(units) == 0 {
		return states
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// is-active exits non-zero when a unit is inactive; its output still lists them all.
	out, _ := run(ctx, "systemctl", append([]string{"is-active"}, units...)...)
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(lines) != len(units) {
		return states
	}
	for i, unit := range units {
		states[unit] = strings.TrimSpace(lines[i])
	}
	return states
}
