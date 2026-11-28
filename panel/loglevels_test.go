package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Issue #26: YSFGateway on gospot3 wrote no log ([Log] FileLevel=0) and its
// file never got the YSFGateway every-save defaults.

// gospot3YSFGateway is /etc/ysfgateway of gospot3 on 2026-11-28 (values
// that could be personal replaced): FileLevel=0, no [GPSD], no [Remote
// Commands], [APRS] with only Description, an empty [aprs.fi].
const gospot3YSFGateway = `[General]
Callsign=M0ABC
Suffix=ND
RptAddress=127.0.0.1
RptPort=3200
LocalAddress=127.0.0.1
LocalPort=4200
Daemon=1
Id=2345678
WiresXCommandPassthrough=0
WiresXMakeUpper=0

[Info]
RXFrequency=438800000
TXFrequency=438800000
Power=1
Latitude=50.00
Longitude=-3.00
Height=0
Name=M0ABC_GoSpot
Description="Country"

[Log]
DisplayLevel=0
FileLevel=0
FilePath=/var/log/gospot
FileRoot=YSFGateway

[aprs.fi]

[Network]
Startup=ZZ Parrot
InactivityTimeout=0
Revert=0
Debug=0

[YSF Network]
Enable=1
Port=42000
Hosts=@HOSTS@/YSFHosts.txt
ReloadTime=60
ParrotAddress=127.0.0.1
ParrotPort=42012
YSF2DMRAddress=127.0.0.1
YSF2DMRPort=42013
YSF2NXDNAddress=127.0.0.1
YSF2NXDNPort=42014
YSF2P25Address=127.0.0.1
YSF2P25Port=42015

[FCS Network]
Enable=1
Port=42001
Rooms=@HOSTS@/FCSHosts.txt

[APRS]
Description=M0ABC_GoSpot_ND
`

// p25gatewayClean is the [Log] of the Pi-Star defaults' p25gateway (earlier
// GoSpot releases seeded it): no level.
const p25gatewayClean = "[General]\nCallsign=M0ABC\n\n[Log]\nFilePath=/var/log/gospot\nFileRoot=P25Gateway\n\n[Network]\nStatic=10200\n"

// logLevelsState is a hotspot with YSF on (or off) and gospot3's ysfgateway.
func logLevelsState(t *testing.T, ysf bool, ysfgateway bool) configState {
	t.Helper()
	hosts := dsyEnv(t)
	files := ctlBaseFiles()
	on := map[bool]string{true: "1", false: "0"}[ysf]
	host := strings.Replace(files["mmdvmhost"], "[System Fusion]\nEnable=0", "[System Fusion]\nEnable="+on, 1)
	host = strings.Replace(host, "[System Fusion Network]\nEnable=0", "[System Fusion Network]\nEnable="+on, 1)
	files["mmdvmhost"] = host
	if ysfgateway {
		files["ysfgateway"] = strings.ReplaceAll(gospot3YSFGateway, "@HOSTS@", hosts)
	} else {
		delete(files, "ysfgateway")
	}
	files["p25gateway"] = p25gatewayClean
	return ctlState(files, map[string]*string{"mmdvmhost": ctlMarker("zumspotgpio"), "dstarrepeater": nil})
}

func logLevelsEnv(t *testing.T) {
	t.Helper()
	all := cfgSections
	ctlEnv(t)
	cfgSections = all
	saved := radioLogSource
	t.Cleanup(func() { radioLogSource = saved })
	radioLogSource = "files"
}

func flatPlan(ch configChange) map[string]string {
	out := map[string]string{}
	for file, secs := range ch.Changes {
		for sec, keys := range secs {
			for k, v := range keys {
				val := "<del>"
				if v != nil {
					val = *v
				}
				out[file+"|"+sec+"|"+k] = val
			}
		}
	}
	return out
}

var ysfGatewayCompleted = map[string]string{
	"ysfgateway|Remote Commands|Enable": "1", "ysfgateway|Remote Commands|Port": "6073",
	"ysfgateway|GPSD|Enable": "0", "ysfgateway|GPSD|Address": "127.0.0.1", "ysfgateway|GPSD|Port": "2947",
	"ysfgateway|APRS|Enable": "1", "ysfgateway|APRS|Address": "127.0.0.1", "ysfgateway|APRS|Port": "8673",
	"ysfgateway|APRS|Suffix": "Y", "ysfgateway|General|Debug": "0",
}

func TestConfigureCompletesYSFGatewayOnEveryWrite(t *testing.T) {
	logLevelsEnv(t)
	st := logLevelsState(t, true, true)
	c := &cfgContext{St: st}
	if buildYSFSection(c) == nil {
		t.Fatal("the fixture must show the YSF section")
	}
	// CFG-01 rule 1: an untouched form still writes nothing, although the
	// file lacks the defaults.
	if req, err := planCfgApply(c, "r1", ctlForm(c)); err != nil || req.Changes != nil || req.Restart != nil {
		t.Fatalf("untouched: %v %v", err, flatPlan(req))
	}
	for name, edit := range map[string][2]string{
		// The reproduction of #26: editing YSF alone used to write only the
		// startup host, so the board never got the defaults.
		"YSF section":   {"ysfStartupHost", "12345,GB_TEST"},
		"other section": {"dmrColorCode", "7"},
	} {
		t.Run(name, func(t *testing.T) {
			form := ctlForm(c)
			form[edit[0]] = edit[1]
			req, err := planCfgApply(c, "r1", form)
			if err != nil {
				t.Fatal(err)
			}
			got := flatPlan(req)
			for k, v := range ysfGatewayCompleted {
				if got[k] != v {
					t.Errorf("%s = %q, want %q", k, got[k], v)
				}
			}
			if _, ok := got["ysfgateway|Log|FileLevel"]; ok {
				t.Errorf("the explicit FileLevel=0 was changed: %v", got)
			}
			if got["p25gateway|Log|FileLevel"] != "1" {
				t.Errorf("p25gateway without a level: %q", got["p25gateway|Log|FileLevel"])
			}
			if len(req.Restart) != len(cfgRadioUnits) {
				t.Errorf("restart %v", req.Restart)
			}
			// Committed, the same edit again completes nothing more.
			next := dsyCommit(st, req)
			next.Revision = "r2"
			c2 := &cfgContext{St: next}
			if again, err := planCfgApply(c2, "r2", ctlForm(c2)); err != nil || again.Changes != nil {
				t.Fatalf("after commit, untouched: %v %v", err, flatPlan(again))
			}
		})
	}
	// The password form writes no radio file, so it completes nothing.
	req, err := planCfgApply(c, "r1", cfgForm{"adminPassword": "n3w-Pass", "adminPasswordConfirm": "n3w-Pass"})
	if err != nil || req.Changes != nil || req.Restart != nil {
		t.Fatalf("password: %v %v", err, flatPlan(req))
	}
}

func TestConfigureEveryWriteLeavesUnusedAndMissingFiles(t *testing.T) {
	logLevelsEnv(t)
	// YSF off: ysfgateway is not in use and stays as it is.
	c := &cfgContext{St: logLevelsState(t, false, true)}
	form := ctlForm(c)
	form["dmrColorCode"] = "7"
	req, err := planCfgApply(c, "r1", form)
	if err != nil {
		t.Fatal(err)
	}
	if req.Changes["ysfgateway"] != nil {
		t.Fatalf("YSF off, ysfgateway changed: %v", flatPlan(req))
	}
	// Switching YSF on in the same form completes it (CFG-01 effective state).
	if _, ok := form["MMDVMModeFUSION"]; !ok {
		t.Fatal("no YSF mode switch on the page")
	}
	form["MMDVMModeFUSION"] = "ON"
	if req, err = planCfgApply(c, "r1", form); err != nil {
		t.Fatal(err)
	}
	if v := req.Changes["ysfgateway"]["Remote Commands"]["Enable"]; v == nil || *v != "1" {
		t.Errorf("YSF switched on: ysfgateway not completed: %v", flatPlan(req))
	}
	// No ysfgateway: nothing is created.
	c = &cfgContext{St: logLevelsState(t, true, false)}
	form = ctlForm(c)
	form["dmrColorCode"] = "7"
	if req, err = planCfgApply(c, "r1", form); err != nil || req.Changes["ysfgateway"] != nil {
		t.Fatalf("missing ysfgateway: %v %v", err, flatPlan(req))
	}
	// RADIO_LOG_SOURCE=journal (upstream layout): no file levels are added.
	radioLogSource = "journal"
	c = &cfgContext{St: logLevelsState(t, false, false)}
	form = ctlForm(c)
	form["dmrColorCode"] = "7"
	if req, err = planCfgApply(c, "r1", form); err != nil || req.Changes["p25gateway"] != nil {
		t.Fatalf("journal layout: %v %v", err, flatPlan(req))
	}
}

func TestLogLevelIssue(t *testing.T) {
	saved, savedLog := radioLogSource, gospotLogDir
	t.Cleanup(func() { radioLogSource, gospotLogDir = saved, savedLog })
	radioLogSource, gospotLogDir = "files", "/var/log/gospot"
	dir := t.TempDir()
	for name, tc := range map[string]struct{ text, want string }{
		"logs":       {"[Log]\nFileLevel=1\nFilePath=/var/log/gospot\n", ""},
		"level 2":    {"[Log]\nFileLevel=2\nFilePath=/var/log/gospot/\n", ""},
		"off":        {"[Log]\nFileLevel=0\nFilePath=/var/log/gospot\n", "file logging is off ([Log] FileLevel=0)"},
		"no level":   {"[Log]\nFilePath=/var/log/gospot\n", "file logging is off (no [Log] FileLevel)"},
		"junk":       {"[Log]\nFileLevel=x\nFilePath=/var/log/gospot\n", "file logging is off ([Log] FileLevel=x)"},
		"elsewhere":  {"[Log]\nFileLevel=1\nFilePath=/var/log/old\n", "logs outside the GoSpot log directory ([Log] FilePath)"},
		"flat file":  {"gatewayCallsign=M0ABC\nlogEnabled=1\n", ""},
		"other [Log": {"[General]\nCallsign=M0ABC\n", ""},
	} {
		p := filepath.Join(dir, strings.ReplaceAll(name, " ", "-"))
		os.WriteFile(p, []byte(tc.text), 0o644)
		if got, readable := logLevelIssue(p); got != tc.want || !readable {
			t.Errorf("%s: %q %v, want %q", name, got, readable, tc.want)
		}
	}
	if _, readable := logLevelIssue(filepath.Join(dir, "missing")); readable {
		t.Error("a missing file is not readable")
	}
	radioLogSource = "journal"
	if got, _ := logLevelIssue(filepath.Join(dir, "off")); got != "" {
		t.Errorf("journal layout: %q", got)
	}
}

func TestLiveLogSourcesSayWhenLoggingIsOff(t *testing.T) {
	st := newLiveLogStand(t)
	saved := radioLogSource
	t.Cleanup(func() { radioLogSource = saved })
	radioLogSource = "files"
	ysf, _ := findLogSource("ysfgateway")
	dmr, _ := findLogSource("dmrgateway")
	if ysf.Conf == "" || dmr.Conf == "" {
		t.Fatalf("file sources without their configuration: %+v %+v", ysf, dmr)
	}
	os.WriteFile(ysf.Conf, []byte("[Log]\nFileLevel=0\nFilePath="+st.dir+"\n"), 0o644)
	os.WriteFile(dmr.Conf, []byte("[Log]\nFileLevel=1\nFilePath="+st.dir+"\n"), 0o644)
	w := st.get(t, "/manage/api/livelog/sources")
	var reply liveLogSourceReply
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for _, s := range reply.Sources {
		want := ""
		if s.ID == "ysfgateway" {
			want = "file logging is off ([Log] FileLevel=0)"
		}
		if s.Logging != want {
			t.Errorf("%s logging %q, want %q", s.ID, s.Logging, want)
		}
	}
	if strings.Contains(w.Body.String(), ysf.Conf) {
		t.Errorf("a configuration path reached the browser: %s", w.Body.String())
	}
}

func TestCLIDoctorWarnsWhenAProgramDoesNotLog(t *testing.T) {
	f := newCLIFixture(t)
	f.panelReplies(fixtureDashboard())
	conf, _ := os.ReadFile(f.conf)
	etc := filepath.Join(f.dir, "etc")
	os.Mkdir(etc, 0o755)
	conf = regexp.MustCompile(`(?m)^(CONF_[A-Z0-9_]+)=/etc/(.*)$`).ReplaceAll(conf, []byte("${1}="+etc+"/${2}"))
	os.WriteFile(f.conf, conf, 0o644)
	write := func(name, text string) { os.WriteFile(filepath.Join(etc, name), []byte(text), 0o644) }
	write("mmdvmhost", "[Log]\nFileLevel=1\nFilePath="+f.dir+"\n")
	write("ysfgateway", "[Log]\nDisplayLevel=0\nFileLevel=0\nFilePath="+f.dir+"\n")
	write("ysf2dmr", "[Log]\nFileLevel=0\nFilePath="+f.dir+"\n") // not in use
	write("p25gateway", "[Log]\nFilePath="+f.dir+"\n")
	inUse := map[string]bool{"mmdvmhost.service": true, "ysfgateway.service": true, "p25gateway.service": true}
	f.route("RUN systemctl", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		f.mu.Lock()
		call := f.diag[len(f.diag)-1]
		f.mu.Unlock()
		if len(call) < 2 || (call[1] != "is-enabled" && call[1] != "is-active") {
			return
		}
		for _, u := range call[2:] {
			state := map[bool]string{true: "enabled", false: "disabled"}[inUse[u]]
			if call[1] == "is-active" {
				state = map[bool]string{true: "active", false: "inactive"}[inUse[u]]
			}
			fmt.Fprintln(w, state)
		}
	})
	check := func() cliCheck {
		t.Helper()
		r := f.run("", "--json", "doctor")
		var out struct{ Checks []cliCheck }
		if err := json.Unmarshal([]byte(r.out), &out); err != nil {
			t.Fatalf("doctor --json: %v\n%s", err, r.out)
		}
		for _, c := range out.Checks {
			if c.Name == "radio logging" {
				return c
			}
		}
		t.Fatalf("no radio logging check: %v", out.Checks)
		return cliCheck{}
	}
	c := check()
	if c.Status != "warn" || !strings.Contains(c.Detail, "YSFGateway: file logging is off ([Log] FileLevel=0)") ||
		!strings.Contains(c.Detail, "P25Gateway: file logging is off (no [Log] FileLevel)") || strings.Contains(c.Detail, "YSF2DMR") {
		t.Fatalf("doctor: %+v", c)
	}
	write("ysfgateway", "[Log]\nFileLevel=1\nFilePath="+f.dir+"\n")
	write("p25gateway", "[Log]\nFileLevel=2\nFilePath="+f.dir+"\n")
	if c = check(); c.Status != "ok" || !strings.Contains(c.Detail, "3 radio programs in use log to "+f.dir) {
		t.Fatalf("doctor after the fix: %+v", c)
	}
}
