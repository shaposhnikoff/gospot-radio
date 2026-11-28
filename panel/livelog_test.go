package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestShippedLogSources(t *testing.T) {
	want := map[string]string{"mmdvmhost": "file", "dmrgateway": "file", "ysfgateway": "file", "dstarrepeater": "file",
		"gospot-panel": "unit", "gospot-wizard": "unit", "update": "path", "modemflash": "path"}
	for id, kind := range want {
		src, ok := findLogSource(id)
		if !ok || src.Kind != kind {
			t.Errorf("%s: %+v", id, src)
		}
	}
	if logSources[0].ID != "mmdvmhost" || !slices.Equal(logSources[0].Prefixes, []string{"MMDVM"}) || logSources[0].Unit != "mmdvmhost.service" {
		t.Errorf("first source: %+v", logSources[0])
	}
	if d, _ := findLogSource("dstarrepeater"); !slices.Equal(d.Prefixes, []string{"dstarrepeaterd", "DStarRepeater"}) {
		t.Errorf("dstarrepeater prefixes: %v", d.Prefixes)
	}
	if u, _ := findLogSource("update"); u.Path != updateLog {
		t.Errorf("update path %q, want GOSPOT_UPDATE_LOG %q", u.Path, updateLog)
	}
	if p, _ := findLogSource("gospot-panel"); p.Unit != "gospot-panel.service" {
		t.Errorf("unit source: %+v", p)
	}
}

func TestLogSourcesRejected(t *testing.T) {
	base, err := readSettings(shippedSettings)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"empty":          "",
		"short":          "a:file:MMDVM",
		"long":           "a:file:MMDVM:Label:x.service:extra",
		"upper id":       "MMDVM:file:MMDVM:MMDVMHost",
		"dup id":         "a:file:MMDVM:A,a:file:DMRGateway:B",
		"kind":           "a:socket:MMDVM:A",
		"slash prefix":   "a:file:../etc/shadow:A",
		"dot prefix":     "a:file:..:A",
		"empty prefix":   "a:file:MMDVM+:A",
		"many prefixes":  "a:file:A+B+C+D+E:A",
		"unit suffix":    "a:unit:gospot-panel:A",
		"unit traversal": "a:unit:../x.service:A",
		"unit and extra": "a:unit:gospot-panel.service:A:other.service",
		"path key":       "a:path:BM_API_KEY_FILE:A",
		"path missing":   "a:path:NO_SUCH_LOG:A",
		"label":          "a:file:MMDVM:",
		"bad unit":       "a:file:MMDVM:A:mmdvmhost",
	} {
		s := settings{}
		for k, v := range base {
			s[k] = v
		}
		s["LOG_SOURCES"] = value
		if _, err := parseLogSources(s); err == nil {
			t.Errorf("%s accepted: %q", name, value)
		}
		if err := applySettings(s); err == nil || !strings.Contains(err.Error(), "LOG_SOURCES") {
			t.Errorf("%s: applySettings %v", name, err)
		}
	}
	if logSources[0].ID != "mmdvmhost" || len(logSources) < 20 {
		t.Fatal("a rejected settings file must not change the active sources")
	}
}

func TestMaskSecrets(t *testing.T) {
	for in, want := range map[string]string{
		"M: 2026-11-27 09:00:00.000 Password=s3cret\n":              "M: 2026-11-27 09:00:00.000 Password=<hidden>\n",
		"    Password: passw0rd, Port: 62031":                       "    Password: <hidden>, Port: 62031",
		"aprsPassword=12345 ircddbPassword='a b'":                   "aprsPassword=<hidden> ircddbPassword=<hidden>",
		"APIKey = 0123456789abcdef":                                 "APIKey = <hidden>",
		"api_key=abc&x=1":                                           "api_key=<hidden>&x=1",
		"Authorization: Bearer eyJhbGciOi.payload.sig":              "Authorization: <hidden>",
		"authorization: Basic Z29zcG90OnJhc3BiZXJyeQ==":             "authorization: <hidden>",
		"TGIF token=TGIFSTG1.00112233.aabbcc.Secret":                "TGIF token=<hidden>",
		"wifi psk=\"my wifi key\" ssid=Home":                        "wifi psk=<hidden> ssid=Home",
		`{"password":"x","user":"gospot"}`:                          `{"password":<hidden>,"user":"gospot"}`,
		"AuthKey=abcd SECRET: z":                                    "AuthKey=<hidden> SECRET: <hidden>",
		"fetch https://gospot:raspberry@host/x":                     "fetch https://gospot:<hidden>@host/x",
		"DMR Slot 2, received RF end of voice transmission, BER: 0": "DMR Slot 2, received RF end of voice transmission, BER: 0",
		"Logged into the master successfully":                       "Logged into the master successfully",
		"Password:":                                                 "Password:",
	} {
		if got := string(maskSecrets([]byte(in))); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
	var out strings.Builder
	long := strings.Repeat("x", 70<<10)
	in := "a\nPassword=one\n" + long + "\ntoken=two"
	if err := copyMasked(&out, strings.NewReader(in)); err != nil || out.String() != "a\nPassword=<hidden>\n"+long+"\ntoken=<hidden>" {
		t.Errorf("copyMasked: %v %q", err, out.String()[:40])
	}
}

func TestTailLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.log")
	os.WriteFile(p, []byte("one\ntwo\nthree\n"), 0o644)
	if r, err := tailLines(p, -1, 0); err != nil || r.Offset != 14 || r.Data != "" {
		t.Fatalf("classic start at end: %+v %v", r, err)
	}
	if r, _ := tailLines(p, -1, 9); r.Offset != 14 || r.Data != "three\n" {
		t.Fatalf("history from a line start: %+v", r)
	}
	if r, _ := tailLines(p, -1, 100); r.Offset != 14 || r.Data != "one\ntwo\nthree\n" {
		t.Fatalf("whole short file: %+v", r)
	}
	os.WriteFile(p, []byte("one\ntwo\nthree\nPassword=x\npart"), 0o644)
	if r, _ := tailLines(p, 14, 0); r.Offset != 25 || r.Data != "Password=<hidden>\n" {
		t.Fatalf("masked complete lines only: %+v", r)
	}
	if r, _ := tailLines(p, 25, 0); r.Offset != 25 || r.Data != "" {
		t.Fatalf("partial line waits: %+v", r)
	}
	os.WriteFile(p, []byte("new\n"), 0o644)
	if r, _ := tailLines(p, 25, 0); r.Offset != 4 || r.Data != "new\n" {
		t.Fatalf("shrunk file restarts: %+v", r)
	}
	link := filepath.Join(filepath.Dir(p), "link.log")
	os.Symlink(p, link)
	if _, err := tailLines(link, 0, 0); err == nil {
		t.Fatal("a symlinked log must not be followed")
	}
}

// liveLogStand points the Live Logs at a temporary log directory with
// MMDVMHost, DMRGateway and YSFGateway fixture logs and the update log.
type liveLogStand struct {
	dir     string
	now     time.Time
	journal [][]string // journalctl argument lists
	jout    []byte
	jerr    error
}

const (
	standToday     = "2026-11-27"
	standYesterday = "2026-11-26"
)

func newLiveLogStand(t *testing.T) *liveLogStand {
	t.Helper()
	savedDir, savedSources, savedHost, savedMarker := gospotLogDir, logSources, hostnameFile, markerDStarRepeater
	t.Cleanup(func() {
		gospotLogDir, logSources, hostnameFile, markerDStarRepeater = savedDir, savedSources, savedHost, savedMarker
	})
	st := &liveLogStand{dir: t.TempDir(), now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	s, _ := readSettings(shippedSettings)
	s["GOSPOT_UPDATE_LOG"] = filepath.Join(st.dir, "gospot_update.log")
	s["MODEM_FLASH_LOG"] = filepath.Join(st.dir, "missing_modemflash.log")
	// The programs' configurations (FileLevel notes) live in the stand too.
	for k := range s {
		if strings.HasPrefix(k, "CONF_") {
			s[k] = filepath.Join(st.dir, "etc-"+strings.ToLower(strings.TrimPrefix(k, "CONF_")))
		}
	}
	sources, err := parseLogSources(s)
	if err != nil {
		t.Fatal(err)
	}
	gospotLogDir, logSources = st.dir, sources
	hostnameFile, markerDStarRepeater = filepath.Join(st.dir, "hostname"), filepath.Join(st.dir, "no-marker")
	os.WriteFile(hostnameFile, []byte("gospot3\n"), 0o644)
	for name, body := range map[string]string{
		"MMDVM-" + standToday + ".log":          "M: 2026-11-27 08:00:00.000 MMDVMHost-today\nM: 2026-11-27 08:00:01.000 Password=hunter2\n",
		"MMDVM-" + standYesterday + ".log":      "M: 2026-11-26 23:59:00.000 MMDVMHost-yesterday\n",
		"DMRGateway-" + standToday + ".log":     "M: 2026-11-27 08:00:00.000 DMRGateway-today\n",
		"YSFGateway-" + standYesterday + ".log": "M: 2026-11-26 10:00:00.000 YSFGateway-yesterday\n",
		"gospot_update.log":                     "update ok\n",
	} {
		os.WriteFile(filepath.Join(st.dir, name), []byte(body), 0o644)
	}
	// A planted link is neither listed nor followed.
	os.Symlink("/etc/passwd", filepath.Join(st.dir, "P25Gateway-"+standToday+".log"))
	return st
}

func (st *liveLogStand) deps() liveLogDeps {
	return liveLogDeps{
		journal: func(_ context.Context, limit int, args ...string) ([]byte, error) {
			st.journal = append(st.journal, args)
			return st.jout, st.jerr
		},
		diag: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name != "systemctl" || args[0] != "is-active" {
				return nil, fmt.Errorf("unexpected %s %v", name, args)
			}
			var out strings.Builder
			for _, u := range args[1:] {
				state := "inactive"
				if u == "mmdvmhost.service" || u == "gospot-panel.service" {
					state = "active"
				}
				out.WriteString(state + "\n")
			}
			return []byte(out.String()), fmt.Errorf("exit status 3")
		},
	}
}

func (st *liveLogStand) get(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	serveLiveLog(w, maintenanceRequest("GET", target, "", false), st.deps(), st.now)
	return w
}

func (st *liveLogStand) poll(t *testing.T, target string) tailReply {
	t.Helper()
	w := st.get(t, target)
	var r tailReply
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil {
		t.Fatalf("%s: %d %s", target, w.Code, w.Body.String())
	}
	return r
}

func TestLiveLogSourcesAPI(t *testing.T) {
	st := newLiveLogStand(t)
	w := st.get(t, "/manage/api/livelog/sources")
	var reply liveLogSourceReply
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if reply.Default != "mmdvmhost" || reply.Today != standToday || len(reply.Sources) != len(logSources) {
		t.Fatalf("reply: %+v", reply)
	}
	by := map[string]liveLogSourceInfo{}
	for _, s := range reply.Sources {
		by[s.ID] = s
	}
	check := func(id string, available, today bool, reason string, days []string, running *bool) {
		t.Helper()
		s := by[id]
		if s.Available != available || s.HasToday != today || s.Reason != reason || !slices.Equal(s.Days, days) ||
			(running == nil) != (s.Running == nil) || (running != nil && *running != *s.Running) {
			t.Errorf("%s: %+v", id, s)
		}
	}
	yes, no := true, false
	check("mmdvmhost", true, true, "", []string{standToday, standYesterday}, &yes)
	check("dmrgateway", true, true, "", []string{standToday}, &no)
	check("ysfgateway", true, false, "no log today", []string{standYesterday}, &no)
	check("p25gateway", false, false, "no log files", nil, &no)
	check("gospot-panel", true, true, "", nil, &yes)
	check("update", true, true, "", nil, nil)
	check("modemflash", false, false, "no log file", nil, nil)
	if by["mmdvmhost"].Label != "MMDVMHost" || by["gospot-panel"].Kind != "unit" || strings.Contains(w.Body.String(), st.dir) ||
		strings.Contains(w.Body.String(), ".service") {
		t.Errorf("labels, kinds and no paths or unit names: %s", w.Body.String())
	}
	if w := st.get(t, "/manage/api/livelog/sources?x=1"); w.Code != 400 {
		t.Errorf("sources with a query: %d", w.Code)
	}
	os.WriteFile(markerDStarRepeater, nil, 0o644)
	if defaultLogSource() != "dstarrepeater" {
		t.Error("the DStarRepeater controller defaults to its log")
	}
}

func TestLiveLogFileSources(t *testing.T) {
	st := newLiveLogStand(t)
	today := filepath.Join(st.dir, "MMDVM-"+standToday+".log")
	// Classic page (no source): only new lines, as live_modem_log.php.
	r := st.poll(t, "/manage/api/livelog")
	size, _ := os.Stat(today)
	if r.Offset != size.Size() || r.Data != "" {
		t.Fatalf("classic first poll: %+v", r)
	}
	f, _ := os.OpenFile(today, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("M: 2026-11-27 09:00:00.000 appended Password=x\n")
	f.Close()
	if r = st.poll(t, fmt.Sprintf("/manage/api/livelog?offset=%d", r.Offset)); r.Data != "M: 2026-11-27 09:00:00.000 appended Password=<hidden>\n" {
		t.Fatalf("classic append is masked: %+v", r)
	}
	// A chosen source shows its own lines only, with history, masked.
	r = st.poll(t, "/manage/api/livelog?source=dmrgateway")
	if r.Data != "M: 2026-11-27 08:00:00.000 DMRGateway-today\n" {
		t.Fatalf("dmrgateway: %+v", r)
	}
	r = st.poll(t, "/manage/api/livelog?source=mmdvmhost")
	if !strings.Contains(r.Data, "MMDVMHost-today") || strings.Contains(r.Data, "hunter2") || !strings.Contains(r.Data, "Password=<hidden>") ||
		strings.Contains(r.Data, "DMRGateway") {
		t.Fatalf("mmdvmhost: %+v", r)
	}
	if again := st.poll(t, fmt.Sprintf("/manage/api/livelog?source=mmdvmhost&offset=%d", r.Offset)); again.Data != "" || again.Offset != r.Offset {
		t.Fatalf("no new lines: %+v", again)
	}
	// Another day.
	r = st.poll(t, "/manage/api/livelog?source=mmdvmhost&day="+standYesterday)
	if r.Data != "M: 2026-11-26 23:59:00.000 MMDVMHost-yesterday\n" {
		t.Fatalf("yesterday: %+v", r)
	}
	r = st.poll(t, "/manage/api/livelog?source=ysfgateway&day="+standYesterday+"&offset=0")
	if r.Data != "M: 2026-11-26 10:00:00.000 YSFGateway-yesterday\n" {
		t.Fatalf("ysf yesterday: %+v", r)
	}
	// Today without a file yet is empty; a past day without one is 404.
	if r = st.poll(t, "/manage/api/livelog?source=ysfgateway"); r.Data != "" || r.Offset != 0 {
		t.Fatalf("no file today: %+v", r)
	}
	if w := st.get(t, "/manage/api/livelog?source=dmrgateway&day="+standYesterday); w.Code != 404 {
		t.Fatalf("missing past day: %d", w.Code)
	}
	// A planted link is not followed.
	if w := st.get(t, "/manage/api/livelog?source=p25gateway"); w.Code != 503 || strings.Contains(w.Body.String(), "root:") {
		t.Fatalf("symlink followed: %d %s", w.Code, w.Body.String())
	}
	if r = st.poll(t, "/manage/api/livelog?source=update"); r.Data != "update ok\n" {
		t.Fatalf("path source: %+v", r)
	}
	if len(st.journal) != 0 {
		t.Fatalf("file sources ran journalctl: %v", st.journal)
	}
}

func TestLiveLogRejectsBadQueries(t *testing.T) {
	st := newLiveLogStand(t)
	st.jerr = fmt.Errorf("must not run")
	for _, target := range []string{
		"/manage/api/livelog?source=../../etc/shadow",
		"/manage/api/livelog?source=%2e%2e%2fetc%2fshadow",
		"/manage/api/livelog?source=nosuch",
		"/manage/api/livelog?source=MMDVM",
		"/manage/api/livelog?source=mmdvmhost&source=dmrgateway",
		"/manage/api/livelog?source=mmdvmhost&path=/etc/shadow",
		"/manage/api/livelog?source=mmdvmhost&day=2026-11-28",
		"/manage/api/livelog?source=mmdvmhost&day=2026-02-30",
		"/manage/api/livelog?source=mmdvmhost&day=../../etc",
		"/manage/api/livelog?source=mmdvmhost&day=2026-11-27/../../x",
		"/manage/api/livelog?source=mmdvmhost&day=2024-01-01",
		"/manage/api/livelog?day=" + standYesterday,
		"/manage/api/livelog?source=update&day=" + standToday,
		"/manage/api/livelog?source=gospot-panel&day=" + standToday,
		"/manage/api/livelog?source=gospot-panel&offset=0",
		"/manage/api/livelog?source=mmdvmhost&cursor=s%3D1",
		"/manage/api/livelog?source=gospot-panel&cursor=a%20b",
		"/manage/api/livelog?source=mmdvmhost&offset=-5",
		"/manage/api/livelog?offset=x",
		"/manage/api/livelog/download?source=nosuch",
		"/manage/api/livelog/download?source=mmdvmhost&offset=0",
		"/manage/api/livelog/download?source=mmdvmhost&day=2099-01-01",
	} {
		if w := st.get(t, target); w.Code != 400 {
			t.Errorf("%s: %d %s", target, w.Code, w.Body.String())
		}
	}
	if len(st.journal) != 0 {
		t.Fatalf("rejected requests ran journalctl: %v", st.journal)
	}
	// Validation alone decides: no source, file or day is looked at first.
	if _, problem := parseLiveLogQuery("source=../../etc/shadow", st.now, false); problem == "" {
		t.Fatal("traversal accepted")
	}
	if q, problem := parseLiveLogQuery("source=ysfgateway&day="+standYesterday+"&offset=3", st.now, false); problem != "" ||
		q.src.ID != "ysfgateway" || q.day != standYesterday || q.offset != 3 {
		t.Fatalf("valid query: %+v %s", q, problem)
	}
	w := httptest.NewRecorder()
	serveLiveLog(w, maintenanceRequest("POST", "/manage/api/livelog?source=mmdvmhost", "", true), st.deps(), st.now)
	if w.Code != 405 {
		t.Fatalf("POST: %d", w.Code)
	}
}

func journalJSON(cursor string, us int64, ident, pid string, msg any) string {
	b, _ := json.Marshal(map[string]any{"__CURSOR": cursor, "__REALTIME_TIMESTAMP": fmt.Sprint(us),
		"SYSLOG_IDENTIFIER": ident, "_PID": pid, "MESSAGE": msg})
	return string(b) + "\n"
}

func TestLiveLogUnitSource(t *testing.T) {
	st := newLiveLogStand(t)
	at := time.Date(2026, 11, 27, 8, 30, 0, 123000, time.UTC).UnixMicro()
	st.jout = []byte(journalJSON("s=1;i=1", at, "panel", "42", "listening on :8787") +
		journalJSON("s=1;i=2", at+1000, "panel", "42", "token=abc") +
		journalJSON("s=1;i=3", at+2000, "panel", "42", []int{0x62, 0x69, 0x6e}) +
		`{"__CURSOR":"s=1;i=4","MESSAGE":"cut`) // an output cut at the limit
	r := st.poll(t, "/manage/api/livelog?source=gospot-panel")
	want := "2026-11-27 08:30:00.000 panel[42]: listening on :8787\n2026-11-27 08:30:00.001 panel[42]: token=<hidden>\n" +
		"2026-11-27 08:30:00.002 panel[42]: bin\n"
	if r.Data != want || r.Cursor != "s=1;i=3" {
		t.Fatalf("unit first poll: %+v", r)
	}
	args := strings.Join(st.journal[0], " ")
	if !strings.Contains(args, "-u gospot-panel.service") || !strings.Contains(args, "-n 200") || !strings.Contains(args, "-o json") {
		t.Fatalf("journalctl args: %s", args)
	}
	st.jout = nil
	r = st.poll(t, "/manage/api/livelog?source=gospot-panel&cursor=s%3D1%3Bi%3D3")
	if r.Data != "" || r.Cursor != "s=1;i=3" || !slices.Contains(st.journal[1], "--after-cursor=s=1;i=3") {
		t.Fatalf("follow: %+v %v", r, st.journal[1])
	}
	st.jerr = fmt.Errorf("exit status 1")
	if w := st.get(t, "/manage/api/livelog?source=gospot-panel&cursor=s%3D9"); w.Code != 410 {
		t.Fatalf("stale cursor: %d", w.Code)
	}
	if w := st.get(t, "/manage/api/livelog?source=gospot-panel"); w.Code != 503 {
		t.Fatalf("journal error: %d", w.Code)
	}
	st.jerr = nil
	st.jout = []byte(journalJSON("s=1;i=1", at, "panel", "42", "Password=x"))
	w := st.get(t, "/manage/api/livelog/download?source=gospot-panel")
	if w.Code != 200 || w.Body.String() != "2026-11-27 08:30:00.000 panel[42]: Password=<hidden>\n" ||
		w.Header().Get("Content-Disposition") != `attachment; filename="GoSpot_gospot3_gospot-panel-2026-11-27.log"` {
		t.Fatalf("unit download: %d %q %s", w.Code, w.Body.String(), w.Header().Get("Content-Disposition"))
	}
	if !slices.Contains(st.journal[len(st.journal)-1], "10000") {
		t.Fatalf("download size: %v", st.journal[len(st.journal)-1])
	}
}

func TestLiveLogDownloadSources(t *testing.T) {
	st := newLiveLogStand(t)
	for target, want := range map[string][2]string{
		"/manage/api/livelog/download": {`attachment; filename="GoSpot_gospot3_MMDVM-2026-11-27.log"`,
			"M: 2026-11-27 08:00:00.000 MMDVMHost-today\nM: 2026-11-27 08:00:01.000 Password=<hidden>\n"},
		"/manage/api/livelog/download?source=mmdvmhost&day=" + standYesterday: {`attachment; filename="GoSpot_gospot3_MMDVM-2026-11-26.log"`,
			"M: 2026-11-26 23:59:00.000 MMDVMHost-yesterday\n"},
		"/manage/api/livelog/download?source=dmrgateway": {`attachment; filename="GoSpot_gospot3_DMRGateway-2026-11-27.log"`,
			"M: 2026-11-27 08:00:00.000 DMRGateway-today\n"},
		"/manage/api/livelog/download?source=update": {`attachment; filename="GoSpot_gospot3_gospot_update.log"`, "update ok\n"},
	} {
		w := st.get(t, target)
		if w.Code != 200 || w.Header().Get("Content-Disposition") != want[0] || w.Body.String() != want[1] {
			t.Errorf("%s: %d %s %q", target, w.Code, w.Header().Get("Content-Disposition"), w.Body.String())
		}
	}
	for _, target := range []string{"/manage/api/livelog/download?source=ysfgateway", "/manage/api/livelog/download?source=modemflash"} {
		if w := st.get(t, target); w.Code != 404 {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
}

// Issue #18: the classic /admin/download_modem_log.php bookmark lands on the
// MMDVMHost log of the day (LOG-01), not on the journald event summary,
// which is almost empty with RADIO_LOG_SOURCE=files (the shipped default).
func TestClassicModemLogDownload(t *testing.T) {
	if radioLogSource != "files" {
		t.Fatalf("shipped RADIO_LOG_SOURCE: %q", radioLogSource)
	}
	st := newLiveLogStand(t)
	redirect := httptest.NewRecorder()
	operatorHandler(t.TempDir(), "http://127.0.0.1:1", 8788).ServeHTTP(redirect,
		httptest.NewRequest("GET", "http://station.example:8789/admin/download_modem_log.php", nil))
	location := redirect.Header().Get("Location")
	if redirect.Code != 302 || location != "https://station.example:8788/manage/api/livelog/download" {
		t.Fatalf("redirect: %d %q", redirect.Code, location)
	}
	u, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	w := st.get(t, u.RequestURI())
	if w.Code != 200 || w.Header().Get("Content-Disposition") != `attachment; filename="GoSpot_gospot3_MMDVM-2026-11-27.log"` ||
		w.Body.String() != "M: 2026-11-27 08:00:00.000 MMDVMHost-today\nM: 2026-11-27 08:00:01.000 Password=<hidden>\n" {
		t.Fatalf("download: %d %s %q", w.Code, w.Header().Get("Content-Disposition"), w.Body.String())
	}
}

func TestJournalText(t *testing.T) {
	for raw, want := range map[string]string{`"a"`: "a", `[104,105]`: "hi", `["x","y"]`: "x", `null`: "", `{}`: ""} {
		if got := journalText(json.RawMessage(raw)); got != want {
			t.Errorf("%s: %q", raw, got)
		}
	}
}
