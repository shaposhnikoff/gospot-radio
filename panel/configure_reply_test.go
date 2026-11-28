package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Issue #33: the Apply answer carries what the page's summary shows (the
// helper's files and units, every key changed with password-like values
// masked, the names of system settings), and the page learns which forms
// write something although untouched.

func replyServe(t *testing.T, st configState, helperOut string) (func(method, body string) *httptest.ResponseRecorder, *[]configChange) {
	t.Helper()
	read, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var applied []configChange
	run := func(_ context.Context, verb string, input []byte) ([]byte, error) {
		if verb == "read" {
			return read, nil
		}
		var c configChange
		if err := json.Unmarshal(input, &c); err != nil {
			t.Fatal(err)
		}
		applied = append(applied, c)
		return []byte(helperOut), nil
	}
	return func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		serveConfigure(w, maintenanceRequest(method, "/manage/api/configure", body, method == "POST"), run)
		return w
	}, &applied
}

func TestConfigureApplyReplyListsMaskedChanges(t *testing.T) {
	all := cfgSections
	ctlEnv(t)
	cfgSections = all
	t.Cleanup(func() { cfgSections = all })
	serve, applied := replyServe(t, ctlBase(), `{"ok":true,"changed":["mmdvmhost"],"restarted":["mmdvmhost.service"]}`)

	w := serve("GET", "")
	var page cfgPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if page.Pending != nil || strings.Contains(w.Body.String(), `"pending"`) {
		t.Fatalf("a board with a marker has a pending form: %v", page.Pending)
	}

	form := revealForm(page.Sections)
	form["MMDVMModeFUSION"] = "ON"
	body, _ := json.Marshal(map[string]any{"revision": "r1", "form": form})
	w = serve("POST", string(body))
	if w.Code != 200 || len(*applied) != 1 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var reply struct {
		OK        bool               `json:"ok"`
		Changed   []string           `json:"changed"`
		Restarted []string           `json:"restarted"`
		Changes   []profileKeyChange `json:"changes"`
		System    []string           `json:"system"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if !reply.OK || !slices.Equal(reply.Changed, []string{"mmdvmhost"}) || !slices.Equal(reply.Restarted, []string{"mmdvmhost.service"}) {
		t.Fatalf("helper fields: %s", w.Body.String())
	}
	var places []string
	for _, c := range reply.Changes {
		places = append(places, c.File+" ["+c.Section+"] "+c.Key)
	}
	if !slices.Contains(places, "mmdvmhost [System Fusion] Enable") || reply.System == nil {
		t.Fatalf("changes %v system %v", places, reply.System)
	}

	// An untouched form: nothing written, the same fields, all empty.
	w = serve("POST", `{"revision":"r1","form":{}}`)
	if w.Code != 200 || len(*applied) != 1 {
		t.Fatalf("untouched: %d %s", w.Code, w.Body.String())
	}
	if got := strings.TrimSpace(w.Body.String()); got != `{"changed":[],"changes":[],"ok":true,"restarted":[],"system":[]}` {
		t.Fatalf("untouched reply: %s", got)
	}
}

func TestConfigureApplyReplyMasksSecrets(t *testing.T) {
	c := &cfgContext{St: configState{Files: map[string]map[string]map[string]string{
		"mmdvmhost": {"DMR Network": {"Password": `"old-secret"`, "Port": "62031"}}}}}
	pw, port := `"New-Secret-5"`, "62032"
	req := configChange{Changes: map[string]map[string]map[string]*string{"mmdvmhost": {"DMR Network": {"Password": &pw, "Port": &port}}},
		System: map[string]any{"modem_ini": map[string]map[string]*string{"BrandMeister": {"Password": &pw}}, "password": "admin-pass-9"}}
	b, _ := json.Marshal(cfgApplyReply(c, req, []byte(`{"ok":true,"changed":["mmdvmhost"],"restarted":[],"enabled":["mmdvmhost.service"]}`)))
	got := string(b)
	for _, secret := range []string{"old-secret", "New-Secret-5", "admin-pass-9"} {
		if strings.Contains(got, secret) {
			t.Fatalf("reply shows %s: %s", secret, got)
		}
	}
	for _, want := range []string{`"key":"Password","from":"••••","to":"••••","masked":true`, `"from":"62031","to":"62032"`,
		`"system":["modem_ini","password"]`, `"enabled":["mmdvmhost.service"]`} {
		if !strings.Contains(got, want) {
			t.Errorf("reply lacks %s: %s", want, got)
		}
	}
}

func TestConfigurePendingWithoutAMarker(t *testing.T) {
	all := cfgSections
	ctlEnv(t)
	cfgSections = all
	t.Cleanup(func() { cfgSections = all })
	// Issue #28: no controller marker; the untouched form's Apply creates it,
	// so the page must offer that Apply.
	serve, _ := replyServe(t, ctlState(ctlBaseFiles(), map[string]*string{"mmdvmhost": nil, "dstarrepeater": nil}), `{"ok":true}`)
	w := serve("GET", "")
	var page cfgPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !slices.Equal(page.Pending, []string{"config"}) {
		t.Fatalf("pending %v", page.Pending)
	}
}
