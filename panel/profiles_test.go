package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const profileToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// profileEnv points PROFILES_DIR and PROFILE_STATE_FILE at temporary
// directories and registers every Configuration section with probes stubbed.
func profileEnv(t *testing.T) {
	t.Helper()
	all := cfgSections
	ctlEnv(t)
	cfgSections = all
	saved := profileCfg
	t.Cleanup(func() { profileCfg = saved })
	profileCfg.dir = t.TempDir()
	profileCfg.stateFile = filepath.Join(t.TempDir(), "profile.json")
}

func standState(t *testing.T) configState {
	t.Helper()
	host, err := os.ReadFile(filepath.Join("..", "image", "stage-mmdvm", "00-install", "files", "MMDVM-Host.ini"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.NewReplacer("Callsign=NOCALL\n", "Callsign=DEMO1\n", "Id=1\n", "Id=10001\n").Replace(string(host))
	return ctlState(map[string]string{"mmdvmhost": text}, map[string]*string{"mmdvmhost": ctlMarker("zumspotgpio"), "dstarrepeater": nil})
}

func keyChanges(ch configChange) []string { return revealChanges(ch) }

func TestProfileSettingsShipped(t *testing.T) {
	s, err := readSettings(shippedSettings)
	if err != nil {
		t.Fatal(err)
	}
	p, errs := parseProfileSettings(s)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if len(p.controls) < 30 || p.dir != "/var/lib/gospot-profiles" || filepath.Dir(p.stateFile) != filepath.Dir(s["MONITOR_STATE_FILE"]) {
		t.Fatalf("%+v", p)
	}
	// Every listed control is a control of the Configuration page.
	var src strings.Builder
	files, _ := filepath.Glob("configure_*.go")
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			b, _ := os.ReadFile(f)
			src.Write(b)
		}
	}
	for _, name := range p.controls {
		if !strings.Contains(src.String(), `"`+name+`"`) {
			t.Errorf("%s is not a Configuration control", name)
		}
		for _, station := range []string{"confCallsign", "dmrId", "confLatitude", "confHardware", "bmHSSecurity", "tgifHSSecurity"} {
			if name == station {
				t.Errorf("station setting %s in PROFILE_CONTROLS", name)
			}
		}
	}
	for _, bad := range []string{"MMDVMModeDMR,bmHSSecurity", "confFREQ,adminPassword", "a b", "confFREQ,confFREQ", "", "dmrApiKey"} {
		s2 := cloneSettings(s)
		s2["PROFILE_CONTROLS"] = bad
		if _, errs := parseProfileSettings(s2); len(errs) == 0 {
			t.Errorf("PROFILE_CONTROLS=%q accepted", bad)
		}
	}
	s2 := cloneSettings(s)
	s2["PROFILE_STATE_FILE"] = "/run/elsewhere/profile.json"
	if _, errs := parseProfileSettings(s2); len(errs) == 0 {
		t.Error("PROFILE_STATE_FILE outside the monitor directory accepted")
	}
}

func cloneSettings(s settings) settings {
	out := settings{}
	for k, v := range s {
		out[k] = v
	}
	return out
}

func TestProfileCaptureTakesOnlyListedShownControls(t *testing.T) {
	profileEnv(t)
	c := &cfgContext{St: ctlBase()}
	got := captureProfile(c)
	shown := cfgConfigValues(buildCfgPage(c))
	for k, v := range got {
		if !slices.Contains(profileCfg.controls, k) {
			t.Errorf("%s captured but not listed", k)
		}
		if shown[k] != v {
			t.Errorf("%s=%q, page shows %q", k, v, shown[k])
		}
	}
	for _, want := range []string{"MMDVMModeDMR", "MMDVMModeFUSION", "confFREQ", "dmrColorCode"} {
		if _, ok := got[want]; !ok {
			t.Errorf("%s not captured: %v", want, got)
		}
	}
	// Hidden (YSF off, simplex) and station controls are not captured.
	for _, absent := range []string{"ysfStartupHost", "confFREQrx", "confFREQtx", "confCallsign", "dmrId", "bmHSSecurity"} {
		if _, ok := got[absent]; ok {
			t.Errorf("%s captured", absent)
		}
	}
	if got["MMDVMModeDMR"] != "ON" || got["MMDVMModeFUSION"] != "OFF" || got["confFREQ"] != "438.800000" {
		t.Fatalf("%v", got)
	}
}

func TestProfileIdenticalPlansNothing(t *testing.T) {
	profileEnv(t)
	for name, st := range map[string]configState{"classic": ctlBase(), "stand": standState(t)} {
		c := &cfgContext{St: st}
		ch, pv, err := planProfile(c, "r1", captureProfile(c))
		if err != nil {
			t.Fatal(name, err)
		}
		if ch.Changes != nil || ch.System != nil || ch.Restart != nil || len(pv.Changes) != 0 || len(pv.Controls) != 0 || pv.Restart {
			t.Fatalf("%s: identical profile plans %v %+v", name, keyChanges(ch), pv)
		}
	}
}

func TestProfilePlansOnlyWhatItChanges(t *testing.T) {
	profileEnv(t)
	c := &cfgContext{St: standState(t)}
	values := captureProfile(c)
	values["dmrColorCode"] = "7"
	ch, pv, err := planProfile(c, "r1", values)
	if err != nil {
		t.Fatal(err)
	}
	if got := keyChanges(ch); !slices.Equal(got, []string{"mmdvmhost|DMR|ColorCode=7"}) || len(ch.Restart) != len(cfgRadioUnits) {
		t.Fatalf("%v %v", got, ch.Restart)
	}
	if len(pv.Controls) != 1 || pv.Controls[0] != (profileControlChange{"dmrColorCode", "1", "7"}) {
		t.Fatalf("%+v", pv.Controls)
	}
	if len(pv.Changes) != 1 || *pv.Changes[0].From != "1" || *pv.Changes[0].To != "7" || pv.Changes[0].Masked {
		t.Fatalf("%+v", pv.Changes)
	}
	// A partial profile (one control) plans the same: other controls are left alone.
	ch2, _, err := planProfile(c, "r1", map[string]string{"dmrColorCode": "7"})
	if err != nil || !slices.Equal(keyChanges(ch2), keyChanges(ch)) {
		t.Fatalf("%v %v", err, keyChanges(ch2))
	}
	// Invalid values are refused like on the Configuration page.
	if _, _, err := planProfile(c, "r1", map[string]string{"dmrColorCode": "99"}); err == nil {
		t.Fatal("invalid colour code accepted")
	}
}

func TestProfileSwitchingYSFOnRevealsAndAppliesYSF(t *testing.T) {
	profileEnv(t)
	c := &cfgContext{St: ctlBase()}
	values := captureProfile(c)
	values["MMDVMModeFUSION"] = "ON"
	values["MMDVMModeDMR"] = "OFF"
	values["confFREQ"] = "433.450000"
	values["ysfStartupHost"] = "00001,ZZ Parrot"
	values["confFREQrx"] = "433.450000" // not shown on a simplex board
	ch, pv, err := planProfile(c, "r1", values)
	if err != nil {
		t.Fatal(err)
	}
	got := keyChanges(ch)
	for _, want := range []string{"mmdvmhost|System Fusion|Enable=1", "mmdvmhost|System Fusion Network|Enable=1",
		"mmdvmhost|DMR|Enable=0", "mmdvmhost|DMR Network|Enable=0", "ysfgateway|Network|Startup=00001",
		"mmdvmhost|Info|RXFrequency=433450000", "mmdvmhost|Info|TXFrequency=433450000"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s:\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, line := range got {
		if strings.Contains(line, "Callsign") || strings.Contains(line, "|Id=") || strings.HasPrefix(line, "mmdvmhost|Modem|") {
			t.Errorf("station setting changed: %s", line)
		}
	}
	// Not shown with this profile: RX/TX on a simplex board, DMR switched off.
	if !slices.Equal(pv.Skipped, []string{"confFREQrx", "dmrColorCode", "dmrMasterHost"}) {
		t.Fatalf("skipped %v", pv.Skipped)
	}
	// The profile switching YSF off again keeps the YSF settings.
	back := captureProfile(c)
	st := ctlBase()
	applyPlan(&st, ch)
	c2 := &cfgContext{St: st}
	ch2, _, err := planProfile(c2, "r1", back)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range keyChanges(ch2) {
		if strings.HasPrefix(line, "ysfgateway|Network|Startup") {
			t.Errorf("switching back touched the YSF startup host: %s", line)
		}
	}
	if !slices.Contains(keyChanges(ch2), "mmdvmhost|System Fusion|Enable=0") || !slices.Contains(keyChanges(ch2), "mmdvmhost|DMR|Enable=1") {
		t.Fatalf("%v", keyChanges(ch2))
	}
}

// applyPlan writes a plan into the parsed state (as the helper writes the files).
func applyPlan(st *configState, ch configChange) {
	for file, sections := range ch.Changes {
		if st.Files[file] == nil {
			st.Files[file] = map[string]map[string]string{}
		}
		for section, keys := range sections {
			if st.Files[file][section] == nil {
				st.Files[file][section] = map[string]string{}
			}
			for k, v := range keys {
				if v == nil {
					delete(st.Files[file][section], k)
				} else {
					st.Files[file][section][k] = *v
				}
			}
		}
	}
}

func TestProfilePreviewMasksSecrets(t *testing.T) {
	profileEnv(t)
	c := &cfgContext{St: ctlBase()}
	old, nv := ctlPass, "n3w-secret"
	ch := configChange{Changes: map[string]map[string]map[string]*string{
		"ysfgateway": {"aprs.fi": {"Password": &nv, "Server": &nv}},
		"dmrgateway": {"DMR Network 1": {"Password": &old, "AuthKey": nil}},
	}}
	got := profileKeyChanges(c, ch)
	body, _ := json.Marshal(got)
	if strings.Contains(string(body), old) || strings.Count(string(body), nv) != 1 {
		t.Fatalf("secret in the preview: %s", body)
	}
	for _, kc := range got {
		switch kc.Key {
		case "Password":
			if !kc.Masked || kc.To == nil || *kc.To != profileMasked {
				t.Errorf("%+v", kc)
			}
		case "AuthKey":
			if !kc.Masked || kc.To != nil || kc.From != nil {
				t.Errorf("%+v", kc)
			}
		case "Server":
			if kc.Masked || *kc.To != nv {
				t.Errorf("%+v", kc)
			}
		}
	}
	// End to end: a YSF profile's preview carries no aprs.fi password.
	values := captureProfile(c)
	values["MMDVMModeFUSION"], values["confFREQ"] = "ON", "433.450000"
	_, pv, err := planProfile(c, "r1", values)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = json.Marshal(pv)
	if strings.Contains(string(body), ctlPass) {
		t.Fatalf("password in the preview: %s", body)
	}
}

func TestProfileStorage(t *testing.T) {
	profileEnv(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	values := map[string]string{"MMDVMModeDMR": "ON", "confFREQ": "438.800000"}
	for _, bad := range []string{"", " lead", "trail ", strings.Repeat("x", 41), "bad\x01", "tab\there", "line\nbreak"} {
		if _, err := createProfile(bad, "", values, now); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	p, err := createProfile(strings.Repeat("Я", 40), "Forty Cyrillic letters", values, now)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(profilePath(p.ID))
	if err != nil || st.Mode().Perm() != 0o600 || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(p.ID) {
		t.Fatalf("%v %v %s", err, st, p.ID)
	}
	if _, err := createProfile(strings.ToLower(p.Name), "", values, now); err == nil {
		t.Error("duplicate name accepted")
	}
	for _, bad := range []map[string]string{{}, {"confCallsign": "M0ABC"}, {"MMDVMModeDMR": "yes"}, {"confFREQ": "1\n2"}} {
		if _, err := createProfile("Other", "", bad, now); err == nil {
			t.Errorf("values %v accepted", bad)
		}
	}
	for _, id := range []string{"../../etc/passwd", "", strings.Repeat("A", 16), p.ID + "x"} {
		if _, err := loadProfile(id); err != errProfileMissing {
			t.Errorf("id %q: %v", id, err)
		}
	}
	// Foreign files in the directory are ignored.
	os.WriteFile(filepath.Join(profileCfg.dir, "notes.json"), []byte("{}"), 0o600)
	os.Symlink(profilePath(p.ID), filepath.Join(profileCfg.dir, "00000000000000aa.json"))
	all, err := listProfiles()
	if err != nil || len(all) != 1 || all[0].ID != p.ID {
		t.Fatalf("%v %v", err, all)
	}
	for i := 1; i < profileLimit; i++ {
		if _, err := createProfile("P"+strings.Repeat("x", i), "", values, now); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := createProfile("One too many", "", values, now); err == nil || !strings.Contains(err.Error(), "At most 32") {
		t.Fatalf("limit: %v", err)
	}
	// Rename and delete keep the active record in step.
	if err := writeActiveProfile(profileState{ID: p.ID, Name: p.Name, AppliedAt: now, Stamp: "s"}); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(profileCfg.stateFile); err != nil || st.Mode().Perm() != 0o644 {
		t.Fatalf("published state %v %v", err, st)
	}
	if b, _ := os.ReadFile(profileCfg.stateFile); strings.Contains(string(b), p.ID) {
		t.Fatalf("id published: %s", b)
	}
	if _, err := renameProfile(p.ID, "BM DMR 438.800", "", now); err != nil {
		t.Fatal(err)
	}
	if got := readProfileState(profileCfg.stateFile); got == nil || got.Name != "BM DMR 438.800" {
		t.Fatalf("%+v", got)
	}
	if _, err := renameProfile(p.ID, "Px", "", now); err == nil {
		t.Fatal("rename to a used name accepted")
	}
	if err := deleteProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	if readActiveProfile() != nil || readProfileState(profileCfg.stateFile) != nil {
		t.Fatal("active record kept after delete")
	}
	if err := deleteProfile(p.ID); err != errProfileMissing {
		t.Fatalf("%v", err)
	}
}

// profileHelper serves gospot-configure read for st and records apply calls.
type profileHelper struct {
	st      configState
	applies [][]byte
	fail    error
}

func (h *profileHelper) run(_ context.Context, verb string, in []byte) ([]byte, error) {
	switch verb {
	case "read":
		raw := map[string][][2]json.RawMessage{}
		for file, secs := range h.st.Layout {
			for _, s := range secs {
				n, _ := json.Marshal(s.Name)
				k, _ := json.Marshal(s.Keys)
				raw[file] = append(raw[file], [2]json.RawMessage{n, k})
			}
		}
		st := h.st
		st.RawLayout = raw
		return json.Marshal(st)
	case "apply":
		h.applies = append(h.applies, in)
		if h.fail != nil {
			return []byte(`{"error":"operation failed; previous settings restored"}`), h.fail
		}
		var ch configChange
		json.Unmarshal(in, &ch)
		applyPlan(&h.st, ch)
		h.st.Revision += "+"
		return []byte(`{"ok":true,"changed":["mmdvmhost"],"restarted":["mmdvmhost.service"]}`), nil
	}
	return nil, os.ErrInvalid
}

func profileRequest(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, "https://node"+path, strings.NewReader(body))
	r.TLS = &tls.ConnectionState{}
	r.Header.Set("Origin", "https://node")
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: wizardCookie, Value: profileToken})
	r.Header.Set("X-GoSpot-CSRF", profileToken)
	return r
}

func profileCall(t *testing.T, h *profileHelper, method, path, body string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	serveProfiles(w, profileRequest(method, path, body), h.run, func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) })
	return w.Code, w.Body.String()
}

func TestProfileAPI(t *testing.T) {
	profileEnv(t)
	h := &profileHelper{st: standState(t)}
	code, body := profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"save","name":"BM DMR 438.800","description":"CC1"}`)
	if code != 200 {
		t.Fatal(code, body)
	}
	var saved struct{ Profile profileSummary }
	json.Unmarshal([]byte(body), &saved)
	id := saved.Profile.ID
	if !slices.Equal(saved.Profile.Modes, []string{"DMR"}) {
		t.Fatalf("%s", body)
	}
	// CSRF is required on writes.
	r := profileRequest("POST", "/manage/api/profiles", `{"action":"delete","id":"`+id+`"}`)
	r.Header.Del("X-GoSpot-CSRF")
	w := httptest.NewRecorder()
	serveProfiles(w, r, h.run, time.Now)
	if w.Code != 403 {
		t.Fatalf("no CSRF: %d", w.Code)
	}
	// Export, change, import as another profile.
	code, body = profileCall(t, h, "GET", "/manage/api/profiles/export?id="+id, "")
	if code != 200 || !strings.Contains(body, `"gospotProfile": 1`) {
		t.Fatal(code, body)
	}
	var exp profileExport
	if err := json.Unmarshal([]byte(body), &exp); err != nil {
		t.Fatal(err)
	}
	orig, _ := loadProfile(id)
	if !mapsEqual(exp.Values, orig.Values) || exp.Name != "BM DMR 438.800" {
		t.Fatalf("%+v", exp)
	}
	exp.Name, exp.Values["dmrColorCode"] = "CC7", "7"
	imp, _ := json.Marshal(map[string]any{"action": "import", "profile": exp})
	code, body = profileCall(t, h, "POST", "/manage/api/profiles", string(imp))
	if code != 200 {
		t.Fatal(code, body)
	}
	json.Unmarshal([]byte(body), &saved)
	cc7 := saved.Profile.ID
	got, _ := loadProfile(cc7)
	if got.Values["dmrColorCode"] != "7" || len(got.Values) != len(orig.Values) {
		t.Fatalf("%+v", got)
	}
	bad := strings.Replace(string(imp), `"CC7"`, `"Bad"`, 1)
	bad = strings.Replace(bad, `"dmrColorCode"`, `"confCallsign"`, 1)
	if code, body = profileCall(t, h, "POST", "/manage/api/profiles", bad); code != 422 || !strings.Contains(body, "confCallsign") {
		t.Fatalf("unknown control: %d %s", code, body)
	}
	if code, _ = profileCall(t, h, "POST", "/manage/api/profiles", string(imp)); code != 422 {
		t.Fatalf("duplicate import: %d", code)
	}
	if code, _ = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"import","profile":{"gospotProfile":2,"name":"x","values":{}}}`); code != 422 {
		t.Fatalf("wrong format: %d", code)
	}
	if code, _ = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"import","profile":{"gospotProfile":1,"name":"x","values":{},"extra":1}}`); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}

	// Preview and apply.
	code, body = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"preview","id":"`+cc7+`"}`)
	var pv profilePreview
	json.Unmarshal([]byte(body), &pv)
	if code != 200 || len(pv.Changes) != 1 || pv.Changes[0].Key != "ColorCode" || pv.Revision != "r1" {
		t.Fatal(code, body)
	}
	code, _ = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"apply","id":"`+cc7+`","revision":"stale"}`)
	if code != 409 || len(h.applies) != 0 {
		t.Fatalf("stale revision: %d, %d applies", code, len(h.applies))
	}
	h.fail = errConfigStale
	if code, _ = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"apply","id":"`+cc7+`","revision":"r1"}`); code != 409 {
		t.Fatalf("helper stale: %d", code)
	}
	h.fail = os.ErrPermission
	if code, body = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"apply","id":"`+cc7+`","revision":"r1"}`); code != 422 || !strings.Contains(body, "previous settings restored") {
		t.Fatalf("helper failure: %d %s", code, body)
	}
	if readActiveProfile() != nil {
		t.Fatal("failed apply recorded as active")
	}
	h.fail, h.applies = nil, nil
	code, body = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"apply","id":"`+cc7+`","revision":"r1"}`)
	if code != 200 || len(h.applies) != 1 || !strings.Contains(string(h.applies[0]), `"ColorCode":"7"`) {
		t.Fatalf("apply: %d %s %q", code, body, h.applies)
	}
	// Issue #33: the reply lists the keys for the dialog's summary.
	if !strings.Contains(body, `"changes":[{"file":"mmdvmhost","section":"DMR","key":"ColorCode"`) || !strings.Contains(body, `"system":[]`) {
		t.Fatalf("apply reply: %s", body)
	}
	if st := readActiveProfile(); st == nil || st.Name != "CC7" || st.ID != cc7 {
		t.Fatalf("%+v", st)
	}
	// Applying the profile again changes nothing and calls no helper.
	code, body = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"apply","id":"`+cc7+`","revision":"r1+"}`)
	if code != 200 || len(h.applies) != 1 {
		t.Fatalf("identical apply: %d %s %d", code, body, len(h.applies))
	}
	// The list shows both profiles and the active one.
	code, body = profileCall(t, h, "GET", "/manage/api/profiles", "")
	if code != 200 || !strings.Contains(body, `"name":"CC7"`) || !strings.Contains(body, `"active":{`) || strings.Contains(body, "dmrColorCode\":\"7") {
		t.Fatal(code, body)
	}
	code, _ = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"rename","id":"`+cc7+`","name":"DMR CC7","description":""}`)
	if code != 200 || readActiveProfile().Name != "DMR CC7" {
		t.Fatal(code)
	}
	if code, _ = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"delete","id":"0000000000000000"}`); code != 404 {
		t.Fatal(code)
	}
	if code, _ = profileCall(t, h, "POST", "/manage/api/profiles", `{"action":"frobnicate"}`); code != 400 {
		t.Fatal(code)
	}
}

func TestProfileFilename(t *testing.T) {
	for name, want := range map[string]string{
		"BM DMR 438.800": "GoSpot_Profile_BM_DMR_438.800.json",
		"Я":              "GoSpot_Profile_profile.json",
		`a"b/c\d`:        "GoSpot_Profile_a_b_c_d.json",
	} {
		if got := profileFilename(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestDashboardShowsActiveProfile(t *testing.T) {
	profileEnv(t)
	dir := t.TempDir()
	host := filepath.Join(dir, "mmdvmhost")
	os.WriteFile(host, []byte("[General]\nCallsign=M0ABC\n"), 0o644)
	saved := mmdvmINI.location()
	mmdvmINI.setPath(host)
	t.Cleanup(func() { mmdvmINI.setPath(saved) })
	if d := gatherDashboard(time.Now()); d.Profile != nil {
		t.Fatalf("profile without an apply: %+v", d.Profile)
	}
	if err := writeActiveProfile(profileState{ID: "0123456789abcdef", Name: "YSF 433.450", AppliedAt: time.Now(), Stamp: radioConfigStamp()}); err != nil {
		t.Fatal(err)
	}
	d := gatherDashboard(time.Now())
	if d.Profile == nil || d.Profile.Name != "YSF 433.450" || d.Profile.Modified {
		t.Fatalf("%+v", d.Profile)
	}
	out, _ := json.Marshal(d)
	if !strings.Contains(string(out), `"Profile":{"Name":"YSF 433.450"`) || strings.Contains(string(out), "0123456789abcdef") {
		t.Fatalf("%s", out)
	}
	os.WriteFile(host, []byte("[General]\nCallsign=M0ABC\nId=1\n"), 0o644)
	if d := gatherDashboard(time.Now()); d.Profile == nil || !d.Profile.Modified {
		t.Fatalf("manual change not shown: %+v", d.Profile)
	}
	// The management service republishes the record after a restart.
	os.Remove(profileCfg.stateFile)
	restoreProfileState()
	if readProfileState(profileCfg.stateFile) == nil {
		t.Fatal("not republished")
	}
}

func replyProfileID(t *testing.T, body string) string {
	t.Helper()
	var out struct{ Profile profileSummary }
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Profile.ID == "" {
		t.Fatalf("no profile in %s", body)
	}
	return out.Profile.ID
}

type profileListView struct {
	Active *struct {
		ID       string
		Name     string
		Modified bool
		Previous *struct{ ID, Name string }
	}
	Profiles []profileSummary
}

func profileList(t *testing.T, h *profileHelper) profileListView {
	t.Helper()
	code, body := profileCall(t, h, "GET", "/manage/api/profiles", "")
	if code != 200 {
		t.Fatal(code, body)
	}
	var v profileListView
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestProfilePinPreviousUpdateDuplicate(t *testing.T) {
	profileEnv(t)
	h := &profileHelper{st: standState(t)}
	post := func(body string) (int, string) {
		return profileCall(t, h, "POST", "/manage/api/profiles", body)
	}
	_, body := post(`{"action":"save","name":"B one","description":""}`)
	one := replyProfileID(t, body)
	exp, _ := loadProfile(one)
	values := map[string]string{}
	for k, v := range exp.Values {
		values[k] = v
	}
	values["dmrColorCode"] = "7"
	imp, _ := json.Marshal(map[string]any{"action": "import", "profile": profileExport{GoSpotProfile: 1, Name: "A two", Values: values}})
	_, body = post(string(imp))
	two := replyProfileID(t, body)

	// Pin: stored in the profile, listed first, published by name for /kiosk.
	if code, body := post(`{"action":"pin","id":"` + one + `"}`); code != 400 {
		t.Fatalf("pin without the flag: %d %s", code, body)
	}
	before, _ := loadProfile(one)
	if code, body := post(`{"action":"pin","id":"` + one + `","pinned":true}`); code != 200 || !strings.Contains(body, `"pinned":true`) {
		t.Fatal(code, body)
	}
	if p, _ := loadProfile(one); !p.Pinned || !p.Updated.Equal(before.Updated) || !mapsEqual(p.Values, before.Values) {
		t.Fatalf("pinned profile %+v", p)
	}
	if l := profileList(t, h); l.Profiles[0].ID != one || !l.Profiles[0].Pinned || l.Profiles[1].Pinned {
		t.Fatalf("pinned not first: %+v", l.Profiles)
	}
	st := readProfileState(profileCfg.stateFile)
	if st == nil || st.Name != "" || !slices.Equal(st.Pinned, []string{"B one"}) {
		t.Fatalf("published %+v", st)
	}
	if dashboardProfile(st, radioConfigStamp()) != nil {
		t.Fatal("a pin alone shows an active profile")
	}
	raw, _ := os.ReadFile(profileCfg.stateFile)
	if strings.Contains(string(raw), one) || strings.Contains(string(raw), two) {
		t.Fatalf("ids published: %s", raw)
	}
	// The export format is unchanged by the pin.
	if _, body := profileCall(t, h, "GET", "/manage/api/profiles/export?id="+one, ""); strings.Contains(body, "pinned") {
		t.Fatalf("pin exported: %s", body)
	}

	// Previous: apply one, then two; two remembers one; a re-apply keeps it.
	apply := func(id string) {
		t.Helper()
		_, body := post(`{"action":"preview","id":"` + id + `"}`)
		var pv profilePreview
		json.Unmarshal([]byte(body), &pv)
		if code, body := post(`{"action":"apply","id":"` + id + `","revision":"` + pv.Revision + `"}`); code != 200 {
			t.Fatal(code, body)
		}
	}
	apply(one)
	if l := profileList(t, h); l.Active == nil || l.Active.ID != one || l.Active.Previous != nil {
		t.Fatalf("after one: %+v", l.Active)
	}
	apply(two)
	l := profileList(t, h)
	if l.Active == nil || l.Active.ID != two || l.Active.Previous == nil || l.Active.Previous.ID != one || l.Active.Previous.Name != "B one" {
		t.Fatalf("after two: %+v", l.Active)
	}
	apply(two)
	if l := profileList(t, h); l.Active.Previous == nil || l.Active.Previous.ID != one {
		t.Fatalf("re-apply lost the previous profile: %+v", l.Active)
	}
	if st := readProfileState(profileCfg.stateFile); st == nil || st.Name != "A two" || st.PrevID != "" || !slices.Equal(st.Pinned, []string{"B one"}) {
		t.Fatalf("published %+v", st)
	}

	// Update: capture shows profile -> current, update needs the revision.
	edit := h.st.Files["mmdvmhost"]["DMR"]
	edit["ColorCode"] = "3"
	h.st.Revision = "r9"
	code, body := post(`{"action":"capture","id":"` + two + `"}`)
	var cap profileCapture
	json.Unmarshal([]byte(body), &cap)
	if code != 200 || cap.Revision != "r9" || len(cap.Controls) != 1 || cap.Controls[0] != (profileControlChange{"dmrColorCode", "7", "3"}) {
		t.Fatalf("capture: %d %s", code, body)
	}
	if code, _ := post(`{"action":"update","id":"` + two + `","revision":"r1"}`); code != 409 {
		t.Fatalf("stale update: %d", code)
	}
	if p, _ := loadProfile(two); p.Values["dmrColorCode"] != "7" {
		t.Fatal("stale update stored")
	}
	if code, body := post(`{"action":"update","id":"` + two + `","revision":"r9"}`); code != 200 || !strings.Contains(body, `"changed":1`) {
		t.Fatal(code, body)
	}
	if p, _ := loadProfile(two); p.Values["dmrColorCode"] != "3" || !p.Updated.Equal(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("updated %+v", p)
	}
	if code, body := post(`{"action":"update","id":"0000000000000000","revision":"r9"}`); code != 404 {
		t.Fatal(code, body)
	}
	if code, _ := post(`{"action":"capture","id":"` + two + `"}`); code != 200 {
		t.Fatal(code)
	}

	// Duplicate: same values, new name, not pinned; a taken name is refused.
	if code, _ := post(`{"action":"duplicate","id":"` + one + `","name":"a TWO"}`); code != 422 {
		t.Fatalf("duplicate onto a taken name: %d", code)
	}
	code, body = post(`{"action":"duplicate","id":"` + one + `","name":"B one copy"}`)
	if code != 200 {
		t.Fatal(code, body)
	}
	dup, _ := loadProfile(replyProfileID(t, body))
	if src, _ := loadProfile(one); dup.Pinned || !mapsEqual(dup.Values, src.Values) || dup.Description != src.Description {
		t.Fatalf("duplicate %+v", dup)
	}

	// Rename and unpin republish the names; deleting the previous profile drops "Back to".
	post(`{"action":"rename","id":"` + one + `","name":"B first","description":""}`)
	if st := readProfileState(profileCfg.stateFile); !slices.Equal(st.Pinned, []string{"B first"}) {
		t.Fatalf("rename not republished: %+v", st)
	}
	if code, _ := post(`{"action":"delete","id":"` + one + `"}`); code != 200 {
		t.Fatal(code)
	}
	if l := profileList(t, h); l.Active.Previous != nil || readActiveProfile().PrevID != "" {
		t.Fatalf("deleted previous profile still offered: %+v", l.Active)
	}
	if st := readProfileState(profileCfg.stateFile); st.Name != "A two" || len(st.Pinned) != 0 {
		t.Fatalf("after delete %+v", st)
	}
	// Deleting the active profile with no pins left removes the published file.
	post(`{"action":"delete","id":"` + two + `"}`)
	if _, err := os.Stat(profileCfg.stateFile); !os.IsNotExist(err) {
		t.Fatalf("state file kept: %v", err)
	}
}

func TestDashboardShowsPinnedProfiles(t *testing.T) {
	profileEnv(t)
	os.WriteFile(profileCfg.stateFile, []byte(`{"name":"","pinned":["YSF 433.450","BM DMR"]}`), 0o644)
	d := gatherDashboard(time.Now())
	if d.Profile != nil || !slices.Equal(d.PinnedProfiles, []string{"YSF 433.450", "BM DMR"}) {
		t.Fatalf("%+v %v", d.Profile, d.PinnedProfiles)
	}
	for _, bad := range []string{`{"name":"","pinned":["bad\u0007"]}`, `{"name":""}`, `{"name":" x"}`} {
		os.WriteFile(profileCfg.stateFile, []byte(bad), 0o644)
		if st := readProfileState(profileCfg.stateFile); st != nil {
			t.Errorf("%s accepted: %+v", bad, st)
		}
	}
}
