package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// gospot setup asks the Quick Setup steps in a terminal and posts the
// Configuration form as the page does: previews for the switches, the
// board's plan, one Apply, then the password with the new revision.
func TestCLISetup(t *testing.T) {
	f := newCLIFixture(t)
	f.secrets = append(f.secrets, "Hotspot-Pass-7", "Admin-Pass-9")
	bm := "192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom"
	page := func(form map[string]string) cfgPage {
		general := []cfgRow{
			{Cells: []cfgCell{th("Node Callsign", nil), td(text("confCallsign", "M1ABC", nil))}},
			{Cells: []cfgCell{th("Radio Frequency", nil), td(text("confFREQ", "438.800000", nil))}},
			{Cells: []cfgCell{th("Radio/Modem Type", nil), td(selectBox("confHardware", "", []linkOption{{"", "--"}, {"zumspotusb", "ZUMspot - USB Stick"}}))}},
			{Cells: []cfgCell{th("System Time Zone", nil), td(selectBox("systemTimezone", "Etc/UTC", []linkOption{{"Etc/UTC", "Etc/UTC"}, {"Europe/London", "Europe/London"}}))}},
		}
		dmrOn, ysfOn := form["MMDVMModeDMR"] == "ON", form["MMDVMModeFUSION"] == "ON"
		if dmrOn || ysfOn {
			general = append(general, cfgRow{Cells: []cfgCell{th("CCS7/DMR ID", nil), td(text("dmrId", "1234567", nil))}})
		}
		secs := []cfgSection{
			{ID: "control-software", Title: "Control Software", Apply: true, Rows: []cfgRow{{Cells: []cfgCell{th("Controller Mode", nil),
				td(cfgRevealing(cfgControl{Kind: "radio", Name: "trxMode", Value: "SIMPLEX", Options: []linkOption{{"SIMPLEX", "Simplex Node "}, {"DUPLEX", "Duplex"}}}))}}}},
			{ID: "mmdvmhost", Title: "MMDVMHost Configuration", Apply: true, Rows: []cfgRow{
				{Cells: []cfgCell{th("DMR", nil), td(cfgRevealing(toggle("MMDVMModeDMR", false)))}},
				{Cells: []cfgCell{th("YSF", nil), td(cfgRevealing(toggle("MMDVMModeFUSION", false)))}},
			}},
			{ID: "general", Title: "General Configuration", Apply: true, Rows: general},
		}
		if dmrOn {
			rows := []cfgRow{{Cells: []cfgCell{th("DMR Master", nil), td(cfgRevealing(selectBox("dmrMasterHost", "", []linkOption{{"", "--"}, {bm, "BM_2341_United_Kingdom"}})))}}}
			if form["dmrMasterHost"] == bm {
				rows = append(rows, cfgRow{Cells: []cfgCell{th("Hotspot Security", nil), td(cfgControl{Kind: "password", Name: "bmHSSecurity"})}})
			}
			secs = append(secs, cfgSection{ID: "dmr", Title: "DMR Configuration", Apply: true, Rows: rows})
		}
		if ysfOn {
			secs = append(secs, cfgSection{ID: "ysf", Title: "YSF", Apply: true, Rows: []cfgRow{{Cells: []cfgCell{th("YSF Startup Host", nil),
				td(selectBox("ysfStartupHost", "none", []linkOption{{"none", "None"}, {"00001,ZZ Parrot", "YSF00001 - Parrot"}}))}}}})
		}
		secs = append(secs, cfgSection{ID: "adminpass", Title: "Remote Access Password", Form: "adminPassForm", Rows: []cfgRow{{Cells: []cfgCell{
			td(cfgControl{Kind: "password", Name: "adminPassword"}, cfgControl{Kind: "password", Name: "adminPasswordConfirm"})}}}})
		return cfgPage{CSRF: cliTestToken, Revision: "rev-1", Sections: secs}
	}
	revision := "rev-1"
	f.route("GET /manage/api/setup", func(w http.ResponseWriter, r *http.Request, body []byte) {
		writeJSON(w, 200, setupStatus{Reasons: []string{"callsign", "modem"}, Callsign: "M1ABC", FactoryPassword: true,
			FactoryCallsigns: []string{"M1ABC", "NOCALL"}, Revision: revision})
	})
	f.reply("GET /manage/api/configure", 200, page(nil))
	f.reply("GET /manage/api/setup/radioid", 200, map[string]any{"id": "234123401", "name": "Quinn", "found": true, "ready": true})
	var applied []map[string]string
	var revisions []string
	plans := 0
	f.route("POST /manage/api/configure", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var in struct {
			Revision string            `json:"revision"`
			Form     map[string]string `json:"form"`
			Preview  bool              `json:"preview"`
			Plan     bool              `json:"plan"`
		}
		json.Unmarshal(body, &in)
		switch {
		case in.Preview:
			if _, ok := in.Form["bmHSSecurity"]; ok && in.Form["bmHSSecurity"] != "" {
				t.Error("a preview carried the Hotspot Security password")
			}
			writeJSON(w, 200, map[string]any{"revision": "rev-1", "sections": page(in.Form).Sections})
		case in.Plan:
			plans++
			writeJSON(w, 200, map[string]any{"revision": in.Revision, "restart": true, "system": []string{"modem"}, "enable": []string{"mmdvmhost.service"},
				"changes": []profileKeyChange{{File: "mmdvmhost", Section: "General", Key: "Callsign", From: ptr("M1ABC"), To: ptr("G4QAS")},
					{File: "mmdvmhost", Section: "DMR Network", Key: "Password", From: ptr(profileMasked), To: ptr(profileMasked), Masked: true}}})
		default:
			applied = append(applied, in.Form)
			revisions = append(revisions, in.Revision)
			revision = "rev-2"
			writeJSON(w, 200, map[string]any{"ok": true, "changed": []string{"mmdvmhost"}, "restarted": []string{"mmdvmhost.service"},
				"enabled": []string{"mmdvmhost.service"}})
		}
	})
	var saved []string
	f.route("POST /manage/api/profiles", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var in struct{ Action, Name string }
		json.Unmarshal(body, &in)
		saved = append(saved, in.Action+":"+in.Name)
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	hidden := []string{"Hotspot-Pass-7", "Admin-Pass-9", "Admin-Pass-9"}
	tty := func(e *cliEnv) {
		e.stdinTTY = true
		e.readHidden = func() (string, error) {
			if len(hidden) == 0 {
				return "", errors.New("no more input")
			}
			v := hidden[0]
			hidden = hidden[1:]
			return v, nil
		}
	}
	answers := strings.Join([]string{
		"M1ABC", "G4QAS", // the factory callsign is refused
		"234123401", // DMR ID
		"",          // time zone kept
		"?", "ZUMspot - USB Stick",
		"",        // simplex kept
		"433.450", // frequency
		"dmr,ysf",
		"BM_2341_United_Kingdom", // DMR master, then Hotspot Security hidden
		"YSF00001 - Parrot",
		"yes",             // Apply?
		"DMR+YSF 433.450", // profile
	}, "\n") + "\n"
	r := f.runEnv(answers, tty, "setup").want(t, 0)
	for _, want := range []string{"is the factory callsign", "RadioID: Quinn", "ZUMspot - USB Stick", "factory password raspberry"} {
		if !strings.Contains(r.errOut, want) {
			t.Errorf("prompts lack %q:\n%s", want, r.errOut)
		}
	}
	for _, want := range []string{"mmdvmhost [General] Callsign: M1ABC → G4QAS", "mmdvmhost [DMR Network] Password: •••• → ••••",
		"The radio services restart.", "Profile \"DMR+YSF 433.450\" saved", "Admin password changed"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	if len(applied) != 2 || plans != 2 {
		t.Fatalf("applied %d forms, %d plans", len(applied), plans)
	}
	want := map[string]string{"trxMode": "SIMPLEX", "MMDVMModeDMR": "ON", "MMDVMModeFUSION": "ON", "confCallsign": "G4QAS", "confFREQ": "433.450",
		"confHardware": "zumspotusb", "systemTimezone": "Etc/UTC", "dmrId": "234123401", "dmrMasterHost": bm, "bmHSSecurity": "Hotspot-Pass-7",
		"ysfStartupHost": "00001,ZZ Parrot"}
	if !mapsEqual(applied[0], want) {
		t.Fatalf("posted form\n got %v\nwant %v", applied[0], want)
	}
	if !mapsEqual(applied[1], map[string]string{"adminPassword": "Admin-Pass-9", "adminPasswordConfirm": "Admin-Pass-9"}) ||
		!slices.Equal(revisions, []string{"rev-1", "rev-2"}) {
		t.Fatalf("password form %v, revisions %v", applied[1], revisions)
	}
	if !slices.Equal(saved, []string{"save:DMR+YSF 433.450"}) {
		t.Fatalf("profiles %v", saved)
	}

	// Not a terminal: refused before anything is read or written.
	before := len(f.posts())
	f.run("", "setup").want(t, 2)
	// Ctrl-D at a question writes nothing.
	hidden = nil
	f.runEnv("G4QAS\n", tty, "setup").want(t, 1)
	if len(f.posts()) != before {
		t.Fatalf("a cancelled setup posted %v", f.posts()[before:])
	}
}

func ptr(s string) *string { return &s }

// The terminal and the page offer the same modes and essential controls.
func TestCLISetupModesMatchPage(t *testing.T) {
	src, err := os.ReadFile("../dashboard/src/setup.ts")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\{ id: '(\w+)', label: '[^']*', toggle: '(\w+)', section: '(\w+)',\s*controls: \[([^\]]*)\]`)
	var page []string
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		page = append(page, m[1]+"|"+m[2]+"|"+m[3]+"|"+strings.NewReplacer("'", "", " ", "", "\n", "").Replace(m[4]))
	}
	var cli []string
	for _, md := range cliSetupModes {
		cli = append(cli, md.id+"|"+md.toggle+"|"+md.section+"|"+strings.Join(md.controls, ","))
	}
	if !slices.Equal(page, cli) {
		t.Fatalf("setup.ts modes\n%v\ncli_setup.go modes\n%v", page, cli)
	}
}
