package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// bmHostsSetup puts the DMR_Hosts.txt fixture and a small TGList_BM.txt into
// a fresh GOSPOT_HOSTS_DIR and points BM_API_KEY_FILE into it.
func bmHostsSetup(t *testing.T) string {
	t.Helper()
	savedDir, savedKey := gospotHostsDir, bmKeyFile
	t.Cleanup(func() { gospotHostsDir, bmKeyFile = savedDir, savedKey })
	gospotHostsDir = t.TempDir()
	for name, body := range map[string]string{
		"DMR_Hosts.txt":  dmrTestHostsFile,
		"TGList_BM.txt":  "# id;option;name\n9;0;Local\n91;0;World-wide\n235;0;UK Wide\n2341;0;UK Call\n25501;0;Ukraine Kyiv\n",
		"TGList_P25.txt": "10200;0;Not BM\n",
	} {
		if err := os.WriteFile(filepath.Join(gospotHostsDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bmKeyFile = filepath.Join(gospotHostsDir, "bmapi.key")
	return gospotHostsDir
}

func TestBMPeerFollowsTheConfigurationDMRSection(t *testing.T) {
	bmHostsSetup(t)
	uk := "44.131.4.1,passw0rd,62031,BM_2341_United_Kingdom"
	de := "2.3.4.5,passw0rd,62031,BM_2621_Germany"
	masters := []bmMaster{{uk, "BM_2341_United_Kingdom", "44.131.4.1"}, {de, "BM_2621_Germany", "2.3.4.5"}}
	cases := []struct {
		name  string
		c     *cfgContext
		want  bmPeer
		error string
	}{
		{"DMRGateway: BrandMeister is DMR Network 1", dmrMode(t, "gateway", nil),
			bmPeer{ID: 234567801, BM: true, Master: "BM 2341 United Kingdom", Field: "dmrMasterHost1", Selected: uk, Masters: masters}, ""},
		{"DMRGateway, simplex, Network 1 Id missing", dmrMode(t, "gateway", map[string]string{"mmdvmhost|DMR Network|Slot1": "0",
			"dmrgateway|DMR Network 1|Id": "\x00", "dmrgateway|DMR Network 1|Address": "2.3.4.5"}),
			bmPeer{ID: 2345678, Simplex: true, BM: true, Master: "BM 2621 Germany", Field: "dmrMasterHost1", Selected: de, Masters: masters}, ""},
		{"DMRGateway with a non-BM Network 1", dmrMode(t, "gateway", map[string]string{"dmrgateway|DMR Network 1|Address": "10.1.1.1"}),
			bmPeer{ID: 234567801, Master: "10.1.1.1", Field: "dmrMasterHost1", Masters: masters}, ""},
		{"direct BrandMeister master", dmrMode(t, "bm", nil),
			bmPeer{ID: 234567801, BM: true, Master: "BM 2341 United Kingdom", Field: "dmrMasterHost", Selected: uk, Masters: masters}, ""},
		{"direct TGIF master", dmrMode(t, "tgif", nil),
			bmPeer{ID: 234567801, Master: "tgif.network", Field: "dmrMasterHost", Masters: masters}, ""},
		{"DMR off", dmrMode(t, "bm", map[string]string{"mmdvmhost|DMR|Enable": "0"}), bmPeer{}, "DMR is not enabled"},
		{"no ID", dmrMode(t, "bm", map[string]string{"mmdvmhost|DMR|Id": "\x00", "mmdvmhost|General|Id": "\x00"}), bmPeer{}, "No DMR ID"},
	}
	for _, tc := range cases {
		got, err := bmPeerOf(tc.c)
		if tc.error != "" {
			if err == nil || !strings.Contains(err.Error(), tc.error) {
				t.Errorf("%s: %v %+v", tc.name, err, got)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %+v %v\nwant %+v", tc.name, got, err, tc.want)
		}
	}
}

// bmStand is the BrandMeister page against a fake gospot-configure and a
// fake BrandMeister API.
type bmStand struct {
	t        *testing.T
	bm       *bmManager
	state    *cfgContext
	mu       sync.Mutex
	calls    []string // method path body auth-kind
	status   int      // next API status for talkgroup changes
	written  [][]byte // keys-write requests
	key      string   // the key the fake API expects
	readFail bool
}

func newBMStand(t *testing.T, state *cfgContext) *bmStand {
	bmHostsSetup(t)
	s := &bmStand{t: t, state: state, status: 200, key: "eyJ0eXAiOiJKV1QifQ." + strings.Repeat("Qa-Stand_Key.", 20) + "end"}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		auth := r.Header.Get("Authorization")
		switch {
		case auth == "":
		case auth == "Bearer "+s.key:
			auth = "key"
		default:
			auth = "other"
		}
		s.mu.Lock()
		s.calls = append(s.calls, strings.Join(strings.Fields(r.Method+" "+r.URL.Path+" "+string(body)+" "+auth), " "))
		status := s.status
		s.mu.Unlock()
		if r.Method == "GET" {
			w.Write([]byte(`{"dynamicSubscriptions":[{"slot":"2","talkgroup":"9990"}],"staticSubscriptions":[{"talkgroup":"91","slot":"1","repeaterid":"234567801"},{"talkgroup":235,"slot":2}]}`))
			return
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(api.Close)
	run := func(_ context.Context, verb string, input []byte) ([]byte, error) {
		switch verb {
		case "read":
			if s.readFail {
				return nil, errors.New("helper failed")
			}
			return json.Marshal(s.state.St)
		case "keys-read":
			return []byte(`{"targets":[{"id":"bm","title":"BrandMeister API Key","sections":[["key",[["apikey","None"]]],["extra",[["keep","1"]]]]},` +
				`{"id":"tgif","title":"TGIF","sections":[["key",[["apikey","tgif-secret"]]]]}]}`), nil
		case "keys-write":
			s.written = append(s.written, input)
			var in struct {
				Values map[string]map[string]string
			}
			json.Unmarshal(input, &in)
			return []byte(`{"ok":true}`), os.WriteFile(bmKeyFile, []byte("[key]\napikey="+in.Values["key"]["apikey"]+"\n"), 0o600)
		}
		t.Fatalf("unexpected helper verb %q", verb)
		return nil, nil
	}
	s.bm = newBMManager(run)
	s.bm.base = api.URL + "/v2/"
	return s
}

func (s *bmStand) do(method, path, body string, csrf bool) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.bm.serve(w, maintenanceRequest(method, "/manage/api/bm/"+path, body, csrf))
	return w
}

func (s *bmStand) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.calls
	s.calls = nil
	return out
}

func TestBMPageUsesTheOneKeyAndSendsItOnlyOnChanges(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := newBMStand(t, dmrMode(t, "gateway", nil))
	const peer = `"peer":234567801`

	// No key: the peer is shown, the profile is public, a change is refused before any API call.
	w := s.do("GET", "peer", "", false)
	var reply struct {
		CSRF, Revision string
		HasKey         bool
		Peer           bmPeer
	}
	if json.Unmarshal(w.Body.Bytes(), &reply) != nil || w.Code != 200 || reply.HasKey || reply.Peer.ID != 234567801 || reply.CSRF == "" || reply.Revision != "rev" {
		t.Fatalf("peer without key: %d %s", w.Code, w.Body.String())
	}
	w = s.do("GET", "profile", "", false)
	if w.Code != 200 || w.Body.String() != `{"dynamic":[{"slot":2,"talkgroup":9990}],"id":234567801,"static":[{"slot":1,"talkgroup":91},{"slot":2,"talkgroup":235}]}`+"\n" {
		t.Fatalf("profile: %d %s", w.Code, w.Body.String())
	}
	if got := s.take(); !reflect.DeepEqual(got, []string{"GET /v2/device/234567801/profile"}) {
		t.Fatalf("profile calls: %v", got)
	}
	if w = s.do("POST", "subscription", `{`+peer+`,"slot":2,"group":2341,"action":"add"}`, true); w.Code != 422 || !strings.Contains(w.Body.String(), "API key") {
		t.Fatalf("no key: %d %s", w.Code, w.Body.String())
	}
	if got := s.take(); got != nil {
		t.Fatalf("calls without a key: %v", got)
	}

	// The key form: format checked, saved through keys-write keeping the file's other values, never echoed.
	if w = s.do("POST", "key", `{"key":"short-key"}`, true); w.Code != 400 || len(s.written) != 0 {
		t.Fatalf("short key: %d %v", w.Code, s.written)
	}
	if w = s.do("POST", "key", `{"key":"`+s.key+`"}`, false); w.Code != 403 || len(s.written) != 0 {
		t.Fatalf("key without CSRF: %d", w.Code)
	}
	if w = s.do("POST", "key", `{"key":"`+s.key+`"}`, true); w.Code != 204 || w.Body.Len() != 0 || len(s.written) != 1 {
		t.Fatalf("key: %d %q %d", w.Code, w.Body.String(), len(s.written))
	}
	var write map[string]any
	json.Unmarshal(s.written[0], &write)
	want := map[string]any{"target": "bm", "values": map[string]any{"key": map[string]any{"apikey": s.key}, "extra": map[string]any{"keep": "1"}}}
	if !reflect.DeepEqual(write, want) || !strings.HasPrefix(string(s.written[0]), `{"target":"bm","values":{"key":{"apikey":`) {
		t.Fatalf("keys-write request (file order kept): %s", s.written[0])
	}
	if readBMKey() != s.key {
		t.Fatal("the saved key is not the one readBMKey returns")
	}
	w = s.do("GET", "peer", "", false)
	if json.Unmarshal(w.Body.Bytes(), &reply) != nil || !reply.HasKey || strings.Contains(w.Body.String(), s.key) || strings.Contains(w.Body.String(), "tgif-secret") {
		t.Fatalf("peer with key: %s", w.Body.String())
	}

	// With the key: one authorized request per change; the profile stays key-less.
	if w = s.do("POST", "subscription", `{`+peer+`,"slot":2,"group":2341,"action":"add"}`, true); w.Code != 204 {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	if w = s.do("POST", "subscription", `{`+peer+`,"slot":1,"group":91,"action":"delete"}`, true); w.Code != 204 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	s.do("GET", "profile", "", false)
	if got, want := s.take(), []string{
		`POST /v2/device/234567801/talkgroup/ {"group":"2341","slot":"2"} key`,
		`DELETE /v2/device/234567801/talkgroup/1/91 key`,
		`GET /v2/device/234567801/profile`,
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("calls:\n%s", strings.Join(got, "\n"))
	}

	// Refusals: nothing reaches the API.
	for _, tc := range []struct {
		body string
		csrf bool
		code int
		text string
	}{
		{`{` + peer + `,"slot":0,"group":2341,"action":"add"}`, true, 409, "slot"},
		{`{"peer":234567899,"slot":2,"group":2341,"action":"add"}`, true, 409, "peer ID"},
		{`{` + peer + `,"slot":2,"group":0,"action":"add"}`, true, 400, "talkgroup"},
		{`{` + peer + `,"slot":2,"group":16777216,"action":"add"}`, true, 400, "talkgroup"},
		{`{` + peer + `,"slot":2,"group":2341,"action":"drop"}`, true, 400, "talkgroup"},
		{`{` + peer + `,"group":2341,"action":"add"}`, true, 400, "slot"},
		{`{` + peer + `,"slot":2,"group":2341,"action":"add"}`, false, 403, ""},
	} {
		if w := s.do("POST", "subscription", tc.body, tc.csrf); w.Code != tc.code || !strings.Contains(w.Body.String(), tc.text) {
			t.Errorf("%s: %d %s", tc.body, w.Code, w.Body.String())
		}
	}
	if w := s.do("GET", "subscription", "", false); w.Code != 405 {
		t.Errorf("GET subscription: %d", w.Code)
	}
	if w := s.do("POST", "profile", "{}", true); w.Code != 405 {
		t.Errorf("POST profile: %d", w.Code)
	}
	if w := s.do("GET", "master", "", false); w.Code != 404 {
		t.Errorf("the BrandMeister master proxy is gone: %d", w.Code)
	}
	if got := s.take(); got != nil {
		t.Fatalf("refused changes reached the API: %v", got)
	}

	// Upstream refusals carry BrandMeister's status and never read as success.
	for status, text := range map[int]string{401: "refused the API key (HTTP 401)", 403: "refused the API key (HTTP 403)", 503: "BrandMeister API: HTTP 503."} {
		s.status = status
		if w := s.do("POST", "subscription", `{`+peer+`,"slot":2,"group":2341,"action":"add"}`, true); w.Code != 502 || !strings.Contains(w.Body.String(), text) {
			t.Errorf("upstream %d: %d %s", status, w.Code, w.Body.String())
		}
		if got := s.take(); len(got) != 1 {
			t.Errorf("upstream %d: calls %v", status, got)
		}
	}
	s.bm.base = "http://127.0.0.1:1/v2/"
	if w := s.do("POST", "subscription", `{`+peer+`,"slot":2,"group":2341,"action":"add"}`, true); w.Code != 502 || !strings.Contains(w.Body.String(), "unreachable") {
		t.Errorf("unreachable: %d %s", w.Code, w.Body.String())
	}
	s.readFail = true
	if w := s.do("GET", "profile", "", false); w.Code != 502 {
		t.Errorf("helper failure: %d", w.Code)
	}
	if strings.Contains(logs.String(), s.key) {
		t.Fatal("the key was logged")
	}
}

func TestBMPageSimplexAndNonBMPeers(t *testing.T) {
	s := newBMStand(t, dmrMode(t, "gateway", map[string]string{"mmdvmhost|DMR Network|Slot1": "0"}))
	os.WriteFile(bmKeyFile, []byte("[key]\napikey="+s.key+"\n"), 0o600)
	for slot, code := range map[string]int{"0": 204, "1": 409, "2": 409} {
		if w := s.do("POST", "subscription", `{"peer":234567801,"slot":`+slot+`,"group":2341,"action":"add"}`, true); w.Code != code {
			t.Errorf("simplex slot %s: %d %s", slot, w.Code, w.Body.String())
		}
	}
	if got := s.take(); !reflect.DeepEqual(got, []string{`POST /v2/device/234567801/talkgroup/ {"group":"2341","slot":"0"} key`}) {
		t.Fatalf("simplex calls: %v", got)
	}
	// A master that is not BrandMeister: the page offers the masters, but no profile or change.
	s.state = dmrMode(t, "tgif", nil)
	w := s.do("GET", "peer", "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"bm":false`) || !strings.Contains(w.Body.String(), `"field":"dmrMasterHost"`) {
		t.Fatalf("TGIF peer: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", "profile", "", false); w.Code != 409 {
		t.Errorf("TGIF profile: %d", w.Code)
	}
	if w := s.do("POST", "subscription", `{"peer":234567801,"slot":2,"group":2341,"action":"add"}`, true); w.Code != 409 {
		t.Errorf("TGIF subscription: %d", w.Code)
	}
	// DMR off: the key form still gets its CSRF token, the reason is shown.
	s.state = dmrMode(t, "bm", map[string]string{"mmdvmhost|DMR|Enable": "0"})
	w = s.do("GET", "peer", "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"peer":null`) || !strings.Contains(w.Body.String(), "DMR is not enabled") || !strings.Contains(w.Body.String(), `"hasKey":true`) {
		t.Fatalf("DMR off: %d %s", w.Code, w.Body.String())
	}
	if got := s.take(); got != nil {
		t.Fatalf("calls: %v", got)
	}
}

func TestBMTalkgroupsComeFromTGListBM(t *testing.T) {
	s := newBMStand(t, dmrMode(t, "gateway", nil))
	w := s.do("GET", "talkgroup", "", false)
	if w.Code != 200 || w.Body.String() != `[[9,"Local"],[91,"World-wide"],[235,"UK Wide"],[2341,"UK Call"],[25501,"Ukraine Kyiv"]]`+"\n" {
		t.Fatalf("talkgroups: %d %s", w.Code, w.Body.String())
	}
	if got := s.take(); got != nil {
		t.Fatalf("the talkgroup list called the API: %v", got)
	}
	// The Hoseline catalog keeps its own range (TG 91 and up).
	if got := hoselineCatalog(); len(got) != 4 || got[0][0] != 91 {
		t.Fatalf("hoseline catalog: %v", got)
	}
}

// The page saves a master by posting only the master control to the
// Configuration apply path; with every section registered, that one field
// changes only the master keys.
func TestBMMasterSaveIsAPartialConfigureForm(t *testing.T) {
	bmHostsSetup(t)
	for _, tc := range []struct {
		mode, field, value string
		want               []string
	}{
		{"gateway", "dmrMasterHost1", "2.3.4.5,passw0rd,62031,BM_2621_Germany",
			[]string{"dmrgateway|DMR Network 1|Address=2.3.4.5", "dmrgateway|DMR Network 1|Name=BM_2621_Germany"}},
		{"bm", "dmrMasterHost", "2.3.4.5,passw0rd,62031,BM_2621_Germany",
			[]string{"mmdvmhost|DMR Network|Address=2.3.4.5", "mmdvmhost|DMR Network|RemoteAddress=2.3.4.5"}},
	} {
		c := dmrMode(t, tc.mode, nil)
		var applied []configChange
		run := func(_ context.Context, verb string, input []byte) ([]byte, error) {
			if verb == "read" {
				return json.Marshal(c.St)
			}
			var ch configChange
			if err := json.Unmarshal(input, &ch); err != nil {
				t.Fatal(err)
			}
			applied = append(applied, ch)
			return []byte(`{"ok":true}`), nil
		}
		form, _ := json.Marshal(map[string]any{"revision": "rev", "form": map[string]string{tc.field: tc.value}})
		w := httptest.NewRecorder()
		serveConfigure(w, maintenanceRequest("POST", "/manage/api/configure", string(form), true), run)
		if w.Code != 200 || len(applied) != 1 {
			t.Fatalf("%s: %d %s %v", tc.mode, w.Code, w.Body.String(), applied)
		}
		got := dmrFlatten(applied[0])
		if !reflect.DeepEqual(got, tc.want) || applied[0].System != nil || applied[0].Revision != "rev" || !reflect.DeepEqual(applied[0].Restart, cfgRadioUnits) {
			t.Fatalf("%s: %v %+v", tc.mode, got, applied[0])
		}
		// The unchanged master writes nothing.
		applied = nil
		peer, _ := bmPeerOf(c)
		form, _ = json.Marshal(map[string]any{"revision": "rev", "form": map[string]string{tc.field: peer.Selected}})
		w = httptest.NewRecorder()
		serveConfigure(w, maintenanceRequest("POST", "/manage/api/configure", string(form), true), run)
		if w.Code != 200 || len(applied) != 0 {
			t.Fatalf("%s unchanged: %d %v", tc.mode, w.Code, applied)
		}
		// A master that is not in DMR_Hosts.txt is refused.
		form, _ = json.Marshal(map[string]any{"revision": "rev", "form": map[string]string{tc.field: "6.6.6.6,x,62031,BM_6666_Nowhere"}})
		w = httptest.NewRecorder()
		serveConfigure(w, maintenanceRequest("POST", "/manage/api/configure", string(form), true), run)
		if w.Code != 422 || len(applied) != 0 {
			t.Fatalf("%s unknown host: %d %v", tc.mode, w.Code, applied)
		}
	}
}
