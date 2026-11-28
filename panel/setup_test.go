package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Quick Setup (WIZ-01): the read-only routes, the Configuration plan request
// the wizard's summary uses, and the Configuration rules it relies on.

func TestSetupSettingsShipped(t *testing.T) {
	s, err := readSettings(shippedSettings)
	if err != nil {
		t.Fatal(err)
	}
	calls, errs := parseSetupSettings(s)
	if len(errs) > 0 || !slices.Equal(calls, []string{"M1ABC", "NOCALL"}) || !slices.Equal(setupFactoryCallsigns, calls) {
		t.Fatalf("%v %v %v", calls, errs, setupFactoryCallsigns)
	}
	for _, bad := range []string{"", "M1ABC,", "m1abc", "M1ABC,M1ABC", "TOOLONGCALL", "M1 ABC"} {
		s2 := cloneSettings(s)
		s2["SETUP_FACTORY_CALLSIGNS"] = bad
		if _, errs := parseSetupSettings(s2); len(errs) == 0 {
			t.Errorf("SETUP_FACTORY_CALLSIGNS=%q accepted", bad)
		}
		if err := applySettings(s2); err == nil || !strings.Contains(err.Error(), "SETUP_FACTORY_CALLSIGNS") {
			t.Errorf("applySettings with %q: %v", bad, err)
		}
	}
	if err := loadSettings(shippedSettings); err != nil {
		t.Fatal(err)
	}
}

func TestSetupStatus(t *testing.T) {
	ctlEnv(t)
	adminPasswordChanged.Store(false) // other tests apply passwords too
	t.Cleanup(func() { adminPasswordChanged.Store(false) })
	files := ctlBaseFiles()
	with := func(call string, marker *string, dstar *string) *cfgContext {
		f := map[string]string{}
		for k, v := range files {
			f[k] = strings.Replace(v, "Callsign=M0ABC\n", "Callsign="+call+"\n", 1)
		}
		st := ctlState(f, map[string]*string{"mmdvmhost": marker, "dstarrepeater": dstar})
		delete(st.Files, "ircddbgateway") // the callsign is then MMDVMHost's
		if marker == nil {
			delete(st.System.Markers, "mmdvmhost")
		}
		if dstar == nil {
			delete(st.System.Markers, "dstarrepeater")
		}
		return &cfgContext{St: st}
	}
	for _, tc := range []struct {
		name       string
		c          *cfgContext
		reasons    []string
		controller string
	}{
		{"set up", with("G4ABC", ctlMarker("zumspotgpio"), nil), []string{}, "mmdvmhost"},
		{"factory callsign", with("M1ABC", ctlMarker("zumspotgpio"), nil), []string{"callsign"}, "mmdvmhost"},
		{"lower-case factory callsign", with("m1abc", ctlMarker("zumspotgpio"), nil), []string{"callsign"}, "mmdvmhost"},
		{"stand template callsign", with("NOCALL", ctlMarker("zumspotgpio"), nil), []string{"callsign"}, "mmdvmhost"},
		{"no callsign", with("", ctlMarker("zumspotgpio"), nil), []string{"callsign"}, "mmdvmhost"},
		{"seeded marker", with("G4ABC", ctlMarker(""), nil), []string{"modem"}, "mmdvmhost"},
		{"no marker", with("G4ABC", nil, nil), []string{"modem"}, ""},
		{"fresh board", with("M1ABC", ctlMarker(""), nil), []string{"callsign", "modem"}, "mmdvmhost"},
		{"DStarRepeater", with("G4ABC", nil, ctlMarker("dvmpis")), []string{}, "dstarrepeater"},
	} {
		st := setupState(tc.c, true)
		if !slices.Equal(st.Reasons, tc.reasons) || st.Configured != (len(tc.reasons) == 0) || st.Controller != tc.controller || !st.FactoryPassword {
			t.Errorf("%s: %+v", tc.name, st)
		}
	}
	if st := setupState(with("G4ABC", ctlMarker("zumspotgpio"), nil), false); st.FactoryPassword {
		t.Fatal("a changed password reported as the factory one")
	}
	adminPasswordChanged.Store(true)
	if st := setupState(with("G4ABC", ctlMarker("zumspotgpio"), nil), true); st.FactoryPassword {
		t.Fatal("factory password still reported after this process applied a new one")
	}
}

func setupRequest(method, target string) *http.Request {
	return maintenanceRequest(method, target, "", method == http.MethodPost)
}

func TestSetupRoutes(t *testing.T) {
	ctlEnv(t)
	adminPasswordChanged.Store(false)
	read, _ := json.Marshal(ctlState(ctlBaseFiles(), map[string]*string{"mmdvmhost": ctlMarker(""), "dstarrepeater": nil}))
	var verbs []string
	run := func(_ context.Context, verb string, _ []byte) ([]byte, error) {
		verbs = append(verbs, verb)
		return read, nil
	}
	call := func(method, target string, factory bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		serveSetup(w, setupRequest(method, target), run, factory)
		return w
	}

	w := call("GET", "/manage/api/setup", true)
	var st setupStatus
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.Configured || !slices.Equal(st.Reasons, []string{"modem"}) ||
		!st.FactoryPassword || st.Callsign != "M0ABC" || !slices.Equal(st.FactoryCallsigns, []string{"M1ABC", "NOCALL"}) || st.Revision != "r1" ||
		st.ModemPorts["zumspotusb"] != "/dev/ttyACM0" || st.ModemPorts["zumspotgpio"] != "/dev/ttyAMA0" || len(st.ModemPorts) < 40 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"/manage/api/setup", "/manage/api/setup/modem", "/manage/api/setup/radioid"} {
		if w := call("POST", path, true); w.Code != 405 || w.Header().Get("Allow") != "GET" {
			t.Errorf("POST %s: %d", path, w.Code)
		}
	}
	if !slices.Equal(verbs, []string{"read"}) {
		t.Fatalf("the routes ran %v: only a read is allowed", verbs)
	}

	// Check modem: the status panel's modem signal; MMDVMHost is never started.
	panel := setupPanel
	t.Cleanup(func() { setupPanel = panel })
	answers := map[string]string{}
	setupPanel = func(_ context.Context, path string, out any) error {
		body, ok := answers[path]
		if !ok {
			return errors.New("down")
		}
		return json.Unmarshal([]byte(body), out)
	}
	if w := call("GET", "/manage/api/setup/modem", true); w.Code != 502 {
		t.Fatalf("panel down: %d", w.Code)
	}
	answers["/api/status"] = `{"Modem":{"State":"down","Detail":"MMDVMHost не запущен.","Source":"process: MMDVMHost"}}`
	answers["/api/dashboard"] = `{"Controller":"mmdvmhost","Firmware":"","TCXO":""}`
	var m setupModem
	if w := call("GET", "/manage/api/setup/modem", true); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &m) != nil ||
		m.Running || m.State != "down" || m.Detail != "MMDVMHost is not running." {
		t.Fatalf("not running: %d %s", w.Code, w.Body.String())
	}
	answers["/api/status"] = `{"Modem":{"State":"up","Detail":"Modem is up","Source":"journal: mmdvmhost.service"}}`
	answers["/api/dashboard"] = `{"Controller":"mmdvmhost","Firmware":"MMDVM_HS_Hat:v1.6.1","TCXO":"14.7456 MHz"}`
	m = setupModem{}
	if w := call("GET", "/manage/api/setup/modem", true); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &m) != nil ||
		!m.Running || m.Firmware != "MMDVM_HS_Hat:v1.6.1" || m.TCXO != "14.7456 MHz" || m.Detail != "Modem is up" {
		t.Fatalf("running: %d %s", w.Code, w.Body.String())
	}

	// DMR ID lookup in DMRIds.dat.
	hosts := gospotHostsDir
	t.Cleanup(func() { gospotHostsDir = hosts })
	gospotHostsDir = t.TempDir()
	var id struct {
		Name         string
		Found, Ready bool
	}
	if w := call("GET", "/manage/api/setup/radioid?id=2345678", true); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &id) != nil || id.Ready || id.Found {
		t.Fatalf("no DMRIds.dat: %d %s", w.Code, w.Body.String())
	}
	if err := os.WriteFile(filepath.Join(gospotHostsDir, userDBFile), []byte("2345678\tM0ABC\tAlice\n2345679\tM0ABD\tBob\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := call("GET", "/manage/api/setup/radioid?id=2345678", true); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &id) != nil ||
		!id.Ready || !id.Found || id.Name != "Alice" {
		t.Fatalf("listed ID: %d %s", w.Code, w.Body.String())
	}
	id.Name = ""
	if w := call("GET", "/manage/api/setup/radioid?id=1234567", true); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &id) != nil ||
		!id.Ready || id.Found || id.Name != "" {
		t.Fatalf("unlisted ID: %d %s", w.Code, w.Body.String())
	}
	for _, bad := range []string{"", "abc", "0", "12345678901", "1%0a2"} {
		if w := call("GET", "/manage/api/setup/radioid?id="+bad, true); w.Code != 400 {
			t.Errorf("id=%q: %d", bad, w.Code)
		}
	}
	if w := call("GET", "/manage/api/setup/other", true); w.Code != 404 {
		t.Errorf("unknown route: %d", w.Code)
	}
}

// The wizard's summary asks the board what an Apply would write: the same
// plan as the Apply, secrets masked, nothing written; a refusal is the
// Apply's refusal.
func TestConfigurePlanWritesNothing(t *testing.T) {
	all := cfgSections
	ctlEnv(t)
	for _, s := range all {
		if s.ID == "adminpass" {
			cfgSections = append(cfgSections, s)
		}
	}
	adminPasswordChanged.Store(false)
	t.Cleanup(func() { adminPasswordChanged.Store(false) })
	serve, applied := replyServe(t, ctlBase(), `{"ok":true,"changed":[],"restarted":[]}`)
	var page cfgPage
	json.Unmarshal(serve("GET", "").Body.Bytes(), &page)
	form := revealForm(page.Sections)
	form["MMDVMModeFUSION"] = "ON"
	body, _ := json.Marshal(map[string]any{"revision": "r1", "form": form, "plan": true})
	w := serve("POST", string(body))
	var plan struct {
		Revision string             `json:"revision"`
		Changes  []profileKeyChange `json:"changes"`
		System   []string           `json:"system"`
		Restart  bool               `json:"restart"`
		Enable   []string           `json:"enable"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &plan) != nil || len(*applied) != 0 {
		t.Fatalf("%d %s (%d applied)", w.Code, w.Body.String(), len(*applied))
	}
	var places []string
	for _, c := range plan.Changes {
		places = append(places, c.File+" ["+c.Section+"] "+c.Key)
	}
	if plan.Revision != "r1" || !plan.Restart || !slices.Contains(places, "mmdvmhost [System Fusion] Enable") ||
		!slices.Equal(plan.Enable, []string{"mmdvmhost.service", "gospot-watchdog.service"}) || plan.System == nil {
		t.Fatalf("plan %s", w.Body.String())
	}
	// The Apply of the same form plans the same keys.
	body, _ = json.Marshal(map[string]any{"revision": "r1", "form": form})
	if w := serve("POST", string(body)); w.Code != 200 || len(*applied) != 1 {
		t.Fatalf("apply: %d %s", w.Code, w.Body.String())
	}
	if got := revealChanges((*applied)[0]); len(got) != len(plan.Changes) {
		t.Fatalf("plan lists %d keys, the Apply writes %v", len(plan.Changes), got)
	}

	// The password form: the plan names the setting, never the value, and
	// does not count as a changed password.
	pw := "Qa-New-Admin-7"
	body, _ = json.Marshal(map[string]any{"revision": "r1", "form": map[string]string{"adminPassword": pw, "adminPasswordConfirm": pw}, "plan": true})
	w = serve("POST", string(body))
	if w.Code != 200 || strings.Contains(w.Body.String(), pw) || !strings.Contains(w.Body.String(), `"system":["password"]`) ||
		!strings.Contains(w.Body.String(), `"restart":false`) || len(*applied) != 1 || adminPasswordChanged.Load() {
		t.Fatalf("password plan: %d %s", w.Code, w.Body.String())
	}
	for name, f := range map[string]map[string]string{
		"factory":  {"adminPassword": "raspberry", "adminPasswordConfirm": "raspberry"},
		"mismatch": {"adminPassword": pw, "adminPasswordConfirm": pw + "x"},
	} {
		body, _ = json.Marshal(map[string]any{"revision": "r1", "form": f, "plan": true})
		if w := serve("POST", string(body)); w.Code != 422 || len(*applied) != 1 {
			t.Errorf("%s password plan: %d %s", name, w.Code, w.Body.String())
		}
	}
	// The Apply of a password marks it changed for /manage/api/setup.
	body, _ = json.Marshal(map[string]any{"revision": "r1", "form": map[string]string{"adminPassword": pw, "adminPasswordConfirm": pw}})
	if w := serve("POST", string(body)); w.Code != 200 || len(*applied) != 2 || !adminPasswordChanged.Load() || strings.Contains(w.Body.String(), pw) {
		t.Fatalf("password apply: %d %s", w.Code, w.Body.String())
	}
	// A refused form is refused by the plan too, with the Apply's message.
	body, _ = json.Marshal(map[string]any{"revision": "r1", "form": map[string]string{"confCallsign": "TOO-LONG-CALL"}, "plan": true})
	if w := serve("POST", string(body)); w.Code != 422 || !strings.Contains(w.Body.String(), "Node Callsign") || len(*applied) != 2 {
		t.Fatalf("refused plan: %d %s", w.Code, w.Body.String())
	}
}

// A fresh board has every mode off, so the page hides the DMR ID row until
// DMR is switched on; the switch reveals the row (CFG-01) and the same Apply
// saves the switch and the ID.
func TestConfigureIDsFollowTheModeSwitches(t *testing.T) {
	ctlEnv(t)
	files := ctlBaseFiles()
	text := files["mmdvmhost"]
	for _, section := range []string{"[DMR]", "[D-Star]", "[System Fusion]", "[P25]", "[NXDN]"} {
		i := strings.Index(text, section+"\nEnable=1")
		if i >= 0 {
			text = text[:i] + section + "\nEnable=0" + text[i+len(section)+len("\nEnable=1"):]
		}
	}
	files["mmdvmhost"] = text
	st := ctlState(files, map[string]*string{"mmdvmhost": ctlMarker("zumspotgpio"), "dstarrepeater": nil})
	c := &cfgContext{St: st}
	if _, shown := cfgDisplayed(c)["dmrId"]; shown {
		t.Fatal("DMR ID row shown with every mode off")
	}
	form := ctlForm(c)
	form["MMDVMModeDMR"] = "ON"
	if v, shown := cfgDisplayedIn(buildCfgPage(cfgEffective(c, form)))["dmrId"]; !shown || v != "2345678" {
		t.Fatalf("DMR switch does not reveal the DMR ID row: %q %v", v, shown)
	}
	form["dmrId"] = "234512301"
	form["MMDVMModeNXDN"] = "ON"
	form["nxdnId"] = "4321"
	ch, err := planCfgApply(c, "r1", form)
	if err != nil {
		t.Fatal(err)
	}
	got := revealChanges(ch)
	for _, want := range []string{"mmdvmhost|DMR|Enable=1", "mmdvmhost|General|Id=234512301", "mmdvmhost|DMR|Id=234512301",
		"mmdvmhost|NXDN|Enable=1", "mmdvmhost|NXDN|Id=4321"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	// Without the switch the hidden row is still not applied.
	form = ctlForm(c)
	form["dmrId"] = "234512301"
	ch, err = planCfgApply(c, "r1", form)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range revealChanges(ch) {
		if strings.Contains(k, "|Id=") {
			t.Errorf("a hidden DMR ID row was applied: %v", revealChanges(ch))
		}
	}
}

// Choosing Duplex shows the RX and TX rows at once (the preview), so one
// Apply sets the controller mode and both frequencies; Simplex shows the
// single row again.
func TestConfigureDuplexRevealsRXAndTX(t *testing.T) {
	ctlEnv(t)
	// A duplex hat: a simplex-only modem writes Duplex=0 for either mode.
	c := &cfgContext{St: ctlState(ctlBaseFiles(), map[string]*string{"mmdvmhost": ctlMarker("zumspotduplexgpio"), "dstarrepeater": nil})}
	form := ctlForm(c)
	if form["trxMode"] != "SIMPLEX" || !form.has("confFREQ") || form.has("confFREQrx") {
		t.Fatalf("simplex page: %v", form)
	}
	var marked bool
	for _, s := range buildCfgPage(c) {
		for _, row := range s.Rows {
			for _, cell := range row.Cells {
				for _, ctl := range cell.Controls {
					marked = marked || (ctl.Name == "trxMode" && ctl.Attrs["reveal"] == "1")
				}
			}
		}
	}
	if !marked {
		t.Fatal("Controller Mode does not ask for the preview")
	}
	form["trxMode"] = "DUPLEX"
	shown := cfgDisplayedIn(buildCfgPage(cfgEffective(c, form)))
	if _, single := shown["confFREQ"]; single || shown["confFREQrx"] != "438.799999" || shown["confFREQtx"] != "438.800000" || shown["trxMode"] != "DUPLEX" {
		t.Fatalf("duplex preview: %v", shown)
	}
	posted := cfgForm{}
	for k := range shown {
		posted[k] = form[k]
		if _, ok := form[k]; !ok {
			posted[k] = shown[k]
		}
	}
	posted["trxMode"], posted["confFREQrx"], posted["confFREQtx"] = "DUPLEX", "431.200000", "438.800000"
	ch, err := planCfgApply(c, "r1", posted)
	if err != nil {
		t.Fatal(err)
	}
	got := revealChanges(ch)
	for _, want := range []string{"mmdvmhost|Info|RXFrequency=431200000", "mmdvmhost|General|Duplex=1"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if slices.Contains(got, "mmdvmhost|Info|TXFrequency=438800000") {
		t.Errorf("unchanged TX written: %v", got)
	}
	// An untouched simplex form reveals nothing.
	if cfgEffective(c, ctlForm(c)) != c {
		t.Fatal("an untouched form changes the preview")
	}
	// Back to Simplex on a split board: the single row again.
	split := ctlBase()
	split.Files["mmdvmhost"]["Info"]["RXFrequency"] = "431200000"
	sc := &cfgContext{St: split}
	f := ctlForm(sc)
	if f["trxMode"] != "DUPLEX" || !f.has("confFREQrx") {
		t.Fatalf("split page: %v", f)
	}
	f["trxMode"] = "SIMPLEX"
	shown = cfgDisplayedIn(buildCfgPage(cfgEffective(sc, f)))
	if _, rx := shown["confFREQrx"]; rx || shown["confFREQ"] != "438.800000" {
		t.Fatalf("simplex preview: %v", shown)
	}
}

// Quick Setup's new profile can be saved without applying it: "save" with a
// form stores what that form would set, as the profile's controls; a form the
// Apply would refuse is refused.
func TestProfileSaveFromAForm(t *testing.T) {
	profileEnv(t)
	h := &profileHelper{st: standState(t)}
	c := &cfgContext{St: h.st}
	form := cfgConfigValues(buildCfgPage(c))
	form["MMDVMModeDSTAR"] = "ON"
	form["confFREQ"] = "433.45"
	body, _ := json.Marshal(map[string]any{"action": "save", "name": "D-Star 433.450", "form": form})
	code, out := profileCall(t, h, "POST", "/manage/api/profiles", string(body))
	var saved struct{ Profile profileSummary }
	if code != 200 || len(h.applies) != 0 || json.Unmarshal([]byte(out), &saved) != nil {
		t.Fatalf("%d %s", code, out)
	}
	p, err := loadProfile(saved.Profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Values["confFREQ"] != "433.450000" || p.Values["MMDVMModeDSTAR"] != "ON" || p.Values["MMDVMModeDMR"] != "ON" {
		t.Fatalf("values %v", p.Values)
	}
	for k := range p.Values {
		if !slices.Contains(profileCfg.controls, k) {
			t.Errorf("%s stored", k)
		}
	}
	// The current settings are what a plain "save" still captures.
	if cur := captureProfile(c); cur["confFREQ"] == "433.450000" || cur["MMDVMModeDSTAR"] == "ON" {
		t.Fatalf("the board changed: %v", cur)
	}
	form["confFREQ"] = "not a frequency"
	body, _ = json.Marshal(map[string]any{"action": "save", "name": "Broken", "form": form})
	if code, out := profileCall(t, h, "POST", "/manage/api/profiles", string(body)); code != 422 || !strings.Contains(out, "Radio Frequency") {
		t.Fatalf("refused form: %d %s", code, out)
	}
	if all, _ := listProfiles(); len(all) != 1 {
		t.Fatalf("%d profiles", len(all))
	}
}
