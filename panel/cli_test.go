package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The CLI against fixture listeners: a TLS management server that checks the
// login, the CSRF double submit, the Origin and the content type of every
// write, a status panel and an operator page.

const (
	cliTestPassword = "fixture-admin-password-7f3a"
	cliTestToken    = "aa11bb22cc33dd44ee55ff66aa11bb22cc33dd44ee55ff66aa11bb22cc33dd44"
)

type fixReq struct {
	Method, Path, Query, ContentType string
	Body                             []byte
}

type cliFixture struct {
	t                     *testing.T
	dir, conf             string
	mgmt, panel, operator *httptest.Server
	mu                    sync.Mutex
	routes                map[string]func(w http.ResponseWriter, r *http.Request, body []byte)
	reqs                  []fixReq
	diag                  [][]string
	polls                 int
	secrets               []string
}

func newCLIFixture(t *testing.T) *cliFixture {
	t.Helper()
	f := &cliFixture{t: t, dir: t.TempDir(), routes: map[string]func(http.ResponseWriter, *http.Request, []byte){}}
	f.secrets = []string{cliTestPassword, cliTestToken}
	f.mgmt = httptest.NewTLSServer(http.HandlerFunc(f.serveManagement))
	f.panel = httptest.NewServer(http.HandlerFunc(f.servePanel))
	f.operator = httptest.NewServer(http.HandlerFunc(f.serveOperator))
	t.Cleanup(func() {
		f.mgmt.Close()
		f.panel.Close()
		f.operator.Close()
		if err := loadSettings(shippedSettings); err != nil {
			t.Error(err)
		}
	})
	wiz := filepath.Join(f.dir, "wizard")
	if err := os.Mkdir(wiz, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wiz, "admin-password"), []byte(cliTestPassword+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.mgmt.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(wiz, "tls-cert.pem"), cert, 0o644); err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(shippedSettings)
	if err != nil {
		t.Fatal(err)
	}
	set := func(key, value string) {
		conf = regexp.MustCompile(`(?m)^`+key+`=.*$`).ReplaceAll(conf, []byte(key+"="+value))
	}
	set("WIZARD_CONFIG_DIR", wiz)
	set("MANAGEMENT_PORT", portOf(t, f.mgmt.URL))
	set("PANEL_PORT", portOf(t, f.panel.URL))
	set("OPERATOR_PORT", portOf(t, f.operator.URL))
	set("GOSPOT_HOSTS_DIR", f.dir)
	set("GOSPOT_LOG_DIR", f.dir)
	set("MARKER_MMDVMHOST", filepath.Join(f.dir, "dstar-radio.mmdvmhost"))
	set("MARKER_DSTARREPEATER", filepath.Join(f.dir, "dstar-radio.dstarrepeater"))
	f.conf = filepath.Join(f.dir, "gospot.conf")
	if err := os.WriteFile(f.conf, conf, 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func portOf(t *testing.T, raw string) string {
	_, port, err := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(raw, "https://"), "http://"))
	if err != nil {
		t.Fatal(err)
	}
	return port
}

// route answers METHOD PATH (the path without the query).
func (f *cliFixture) route(key string, h func(w http.ResponseWriter, r *http.Request, body []byte)) {
	f.routes[key] = h
}

func (f *cliFixture) reply(key string, status int, v any) {
	f.route(key, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if v == nil {
			w.WriteHeader(status)
			return
		}
		writeJSON(w, status, v)
	})
}

func (f *cliFixture) serveManagement(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	user, pass, ok := r.BasicAuth()
	if r.TLS == nil || !ok || user != "gospot" || pass != cliTestPassword {
		f.t.Errorf("%s %s: bad login", r.Method, r.URL.Path)
		http.Error(w, "login", 401)
		return
	}
	if r.Method == http.MethodPost {
		cookie, err := r.Cookie(wizardCookie)
		switch {
		case len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != "https://"+r.Host:
			f.t.Errorf("POST %s: Origin %q, Host %q", r.URL.Path, r.Header.Get("Origin"), r.Host)
			http.Error(w, "origin", 403)
			return
		case err != nil || cookie.Value != cliTestToken || len(r.Header.Values("X-GoSpot-CSRF")) != 1 || r.Header.Get("X-GoSpot-CSRF") != cliTestToken:
			f.t.Errorf("POST %s: CSRF cookie/header missing or different", r.URL.Path)
			http.Error(w, "csrf", 403)
			return
		}
		ct := r.Header.Get("Content-Type")
		if ct != "application/json" && ct != "application/zip" {
			f.t.Errorf("POST %s: Content-Type %q", r.URL.Path, ct)
			http.Error(w, "type", 415)
			return
		}
		if ct == "application/json" && !json.Valid(body) {
			f.t.Errorf("POST %s: body is not JSON: %s", r.URL.Path, body)
		}
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, fixReq{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"), body})
	f.mu.Unlock()
	if _, err := r.Cookie(wizardCookie); err != nil {
		http.SetCookie(w, &http.Cookie{Name: wizardCookie, Value: cliTestToken, Path: "/", Secure: true, HttpOnly: true})
	}
	if r.Method == http.MethodGet && r.URL.Path == "/manage/api/backup/classic" && r.URL.RawQuery == "csrf=1" {
		writeJSON(w, 200, map[string]string{"csrf": cliTestToken})
		return
	}
	h, ok := f.routes[r.Method+" "+r.URL.Path]
	if !ok {
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	h(w, r, body)
}

func (f *cliFixture) servePanel(w http.ResponseWriter, r *http.Request) {
	h, ok := f.routes["PANEL "+r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	h(w, r, nil)
}

func (f *cliFixture) serveOperator(w http.ResponseWriter, r *http.Request) {
	h, ok := f.routes["OPERATOR "+r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	h(w, r, nil)
}

// posts returns the POST requests made so far.
func (f *cliFixture) posts() []fixReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fixReq
	for _, r := range f.reqs {
		if r.Method == http.MethodPost {
			out = append(out, r)
		}
	}
	return out
}

type cliResult struct {
	code        int
	out, errOut string
}

func (f *cliFixture) run(stdin string, args ...string) cliResult {
	return f.runEnv(stdin, nil, args...)
}

func (f *cliFixture) runEnv(stdin string, tweak func(*cliEnv), args ...string) cliResult {
	f.t.Helper()
	var out, errOut bytes.Buffer
	polls := 0
	env := cliEnv{
		ctx: context.Background(), stdin: strings.NewReader(stdin), stdout: &out, stderr: &errOut,
		getenv: func(string) string { return "" }, now: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) },
		run: func(ctx context.Context, name string, a ...string) ([]byte, error) {
			f.mu.Lock()
			f.diag = append(f.diag, append([]string{name}, a...))
			f.mu.Unlock()
			if h, ok := f.routes["RUN "+name]; ok {
				rec := httptest.NewRecorder()
				h(rec, nil, []byte(strings.Join(a, " "))) // the arguments as the body
				return rec.Body.Bytes(), nil
			}
			return nil, fmt.Errorf("%s not available", name)
		},
		statfs: func(string, *syscall.Statfs_t) error { return fmt.Errorf("no statfs") },
		lookupHost: func(context.Context, string) ([]string, error) {
			return []string{"192.0.2.1"}, nil
		},
		readHidden: func() (string, error) { return "", fmt.Errorf("no terminal") },
		pause: func(time.Duration) bool {
			polls++
			return polls <= f.polls
		},
		editor: func(context.Context, string) error { return fmt.Errorf("no editor") },
		euid:   1000,
	}
	if tweak != nil {
		tweak(&env)
	}
	code := runCLI(append([]string{"--config", f.conf}, args...), env)
	r := cliResult{code, out.String(), errOut.String()}
	for _, s := range f.secrets {
		if strings.Contains(r.out, s) || strings.Contains(r.errOut, s) {
			f.t.Errorf("gospot %v printed a secret", args)
		}
	}
	f.mu.Lock()
	for _, call := range f.diag {
		for _, s := range f.secrets {
			if strings.Contains(strings.Join(call, " "), s) {
				f.t.Errorf("gospot %v passed a secret to %v", args, call[0])
			}
		}
	}
	f.mu.Unlock()
	return r
}

func (r cliResult) want(t *testing.T, code int) cliResult {
	t.Helper()
	if r.code != code {
		t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", r.code, code, r.out, r.errOut)
	}
	return r
}

func decodeBody(t *testing.T, r fixReq) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(r.Body, &v); err != nil {
		t.Fatalf("%s body: %v", r.Path, err)
	}
	return v
}

// --- argument parsing ------------------------------------------------------------

func TestCLIArguments(t *testing.T) {
	f := newCLIFixture(t)
	if r := f.run(""); r.code != 2 || !strings.Contains(r.errOut, "Usage: gospot") {
		t.Fatalf("no command: %+v", r)
	}
	f.run("", "frobnicate").want(t, 2)
	f.run("", "--bogus", "status").want(t, 2)
	f.run("", "heard", "-n", "99").want(t, 2)
	f.run("", "heard", "--what").want(t, 2)
	f.run("", "status", "extra").want(t, 2)
	f.run("", "power", "explode", "--yes").want(t, 2)
	f.run("", "completion", "fish").want(t, 2)
	if r := f.run("", "help", "config").want(t, 0); !strings.Contains(r.out, "gospot config show") {
		t.Fatalf("help config: %s", r.out)
	}
	if r := f.run("", "expert", "--help").want(t, 0); !strings.Contains(r.out, "expert get") {
		t.Fatalf("expert --help: %s", r.out)
	}
	// --json anywhere; usage errors are JSON too.
	if r := f.run("", "frobnicate", "--json").want(t, 2); !strings.Contains(r.out, `"error"`) {
		t.Fatalf("json usage error: %s", r.out)
	}
	if len(f.reqs) != 0 {
		t.Fatalf("usage errors made requests: %v", f.reqs)
	}

	a := newArgs()
	n := a.value("-n")
	follow := a.flag("-f")
	secrets := a.list("--secret")
	pos, err := a.parse([]string{"x", "-n", "5", "-15", "--secret=a", "-f", "--secret", "b", "--", "-y"})
	if err != nil || *n != "5" || !*follow || strings.Join(*secrets, ",") != "a,b" || strings.Join(pos, ",") != "x,-15,-y" {
		t.Fatalf("parse: %v %q %v %v %v", err, *n, *follow, *secrets, pos)
	}
	if _, err := newArgs().parse([]string{"-n"}); err == nil {
		t.Fatal("unknown option accepted")
	}
	if _, err := a.parse([]string{"-n"}); err == nil {
		t.Fatal("missing value accepted")
	}
	if _, err := a.parse([]string{"-f=1"}); err == nil {
		t.Fatal("value for a flag accepted")
	}
	for _, v := range []string{"on", "ON", "1", "yes", "true"} {
		if got, ok := cliToggle(v); !ok || got != "ON" {
			t.Fatalf("toggle %s", v)
		}
	}
	if _, ok := cliToggle("maybe"); ok {
		t.Fatal("toggle maybe")
	}
}

func TestCLICompletion(t *testing.T) {
	f := newCLIFixture(t)
	for _, sh := range []string{"bash", "zsh"} {
		r := f.run("", "completion", sh).want(t, 0)
		for _, w := range []string{"status", "factory-reset", "profiles", "show set"} {
			if !strings.Contains(r.out, w) {
				t.Fatalf("%s completion lacks %q", sh, w)
			}
		}
	}
}

func TestCLIMask(t *testing.T) {
	in := map[string]any{"csrf": "abc", "hasKey": true, "keys": []any{[]any{"Password", "p1"}, []any{"Port", "62031"}},
		"controls": []any{map[string]any{"kind": "password", "name": "confPassword", "value": "p2"},
			map[string]any{"kind": "text", "name": "confHostname", "value": "gospot"}},
		"sections": []any{[]any{"key", []any{[]any{"apikey", "p3"}}}}, "psk": "p4", "data": "M: x Password=p5 ok",
		"changes": []any{map[string]any{"file": "mmdvmhost", "section": "Info", "key": "RXFrequency", "to": "433450000"}}}
	b, _ := json.Marshal(cliMask(in))
	for _, s := range []string{"abc", "p1", "p2", "p3", "p4", "p5"} {
		if bytes.Contains(b, []byte(`"`+s+`"`)) || bytes.Contains(b, []byte("="+s)) {
			t.Fatalf("%s not masked: %s", s, b)
		}
	}
	for _, s := range []string{"62031", "gospot", "true", "RXFrequency", "433450000"} {
		if !bytes.Contains(b, []byte(s)) {
			t.Fatalf("%s masked: %s", s, b)
		}
	}
}

// --- connection ------------------------------------------------------------------

func TestCLIManagementNeedsPasswordAndPinnedCertificate(t *testing.T) {
	f := newCLIFixture(t)
	f.reply("GET /manage/api/expert/css", 200, map[string]any{"csrf": cliTestToken, "revision": "r1", "exists": false, "sections": []any{}})
	f.run("", "css", "show").want(t, 0)
	pw := filepath.Join(f.dir, "wizard", "admin-password")
	if os.Geteuid() != 0 {
		if err := os.Chmod(pw, 0); err != nil {
			t.Fatal(err)
		}
		if r := f.run("", "css", "show").want(t, 1); !strings.Contains(r.errOut, "sudo") {
			t.Fatalf("unreadable password: %s", r.errOut)
		}
		// The exact message, not masked as if "run" were the password.
		want := "this command uses the management API and needs the admin password: run it with sudo"
		if r := f.run("", "config", "set", "DMR/ColorCode=1").want(t, 1); r.errOut != "gospot: "+want+"\n" {
			t.Fatalf("without sudo\n got %q\nwant %q", r.errOut, "gospot: "+want+"\n")
		}
		r := f.run("", "--json", "config", "set", "DMR/ColorCode=1").want(t, 1)
		var doc struct{ Error string }
		if json.Unmarshal([]byte(r.out), &doc) != nil || doc.Error != want {
			t.Fatalf("without sudo --json: %s", r.out)
		}
		os.Chmod(pw, 0o600)
	}
	// Another certificate: refused, nothing sent.
	cert := otherCertificate(t)
	if err := os.WriteFile(filepath.Join(f.dir, "wizard", "tls-cert.pem"), cert, 0o644); err != nil {
		t.Fatal(err)
	}
	before := len(f.reqs)
	if r := f.run("", "css", "show").want(t, 1); !strings.Contains(r.errOut, "certificate") {
		t.Fatalf("pinned certificate: %s", r.errOut)
	}
	if len(f.reqs) != before {
		t.Fatal("a request reached a server with another certificate")
	}
}

// otherCertificate is a self-signed certificate for 127.0.0.1 that the
// fixture server does not have (httptest servers share one).
func otherCertificate(t *testing.T) []byte {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// --- reads -----------------------------------------------------------------------

func fixtureDashboard() dashboard {
	dur, ber := 4.1, 0.2
	return dashboard{Hostname: "gospot", Callsign: "M1ABC", Version: "0.10.0", Controller: "mmdvmhost",
		Modes:    []dashCell{{"D-Star", "off"}, {"DMR", "on"}},
		Networks: []dashCell{{"D-Star Net", "off"}, {"DMR Net", "fail"}, {"YSF Net", "on"}},
		TRX:      dashTRX{"listening", "", "Listening"}, TX: "435.000000 MHz", RX: "435.000000 MHz",
		DMR: &dashDMR{ID: "1234567", CC: "1", TS2: true, Network: true, Masters: []string{"BM 2341 United Ki.."}},
		YSF: &dashLink{Code: "-", Link: "YSF00001"},
		Heard: []dashRow{
			{Time: time.Date(2026, 11, 28, 11, 59, 0, 0, time.UTC), Clock: "13:59:00 Nov 28th", Mode: "DMR Slot 2", Callsign: "M0ABC", Target: "TG 2350", Source: "Net", Live: true, Name: "Ann", TargetName: "UK Chat"},
			{Time: time.Date(2026, 11, 28, 11, 50, 0, 0, time.UTC), Clock: "13:50:00 Nov 28th", Mode: "DMR Slot 2", Callsign: "SP1ABC", Target: "TG 260", Source: "Net", Duration: &dur, BER: &ber},
		},
		HeardReady: true}
}

func (f *cliFixture) panelReplies(d dashboard) {
	f.route("PANEL /api/dashboard", func(w http.ResponseWriter, r *http.Request, _ []byte) { writeJSON(w, 200, d) })
	f.route("PANEL /api/status", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, Status{Node: "gospot", Modem: Signal{State: "up", Detail: "modem answered"}, Master: Signal{State: "down", Detail: "login failed"}})
	})
}

func TestCLIStatusHeardLinksVersion(t *testing.T) {
	f := newCLIFixture(t)
	f.panelReplies(fixtureDashboard())
	r := f.run("", "status").want(t, 0)
	for _, w := range []string{"gospot (M1ABC)", "DMR Net=failed", "modem answered", "login failed", "ID 1234567"} {
		if !strings.Contains(r.out, w) {
			t.Fatalf("status lacks %q:\n%s", w, r.out)
		}
	}
	if strings.Contains(r.out, "Update") {
		t.Fatalf("no update row without a newer package:\n%s", r.out)
	}
	up := fixtureDashboard()
	up.Update = &dashUpdate{Version: "0.12.9-1", Packages: []dashUpdatePackage{{Name: "gospot", Installed: "0.12.8-1", Available: "0.12.9-1", Newer: true}}}
	f.panelReplies(up)
	if r := f.run("", "status").want(t, 0); !strings.Contains(r.out, "0.12.9-1 available") {
		t.Fatalf("status lacks the update row:\n%s", r.out)
	}
	f.panelReplies(fixtureDashboard())
	r = f.run("", "--json", "status").want(t, 0)
	var doc struct{ Dashboard dashboard }
	if json.Unmarshal([]byte(r.out), &doc) != nil || doc.Dashboard.Callsign != "M1ABC" {
		t.Fatalf("status --json: %s", r.out)
	}
	r = f.run("", "heard", "-n", "1").want(t, 0)
	if !strings.Contains(r.out, "M0ABC") || strings.Contains(r.out, "SP1ABC") || !strings.Contains(r.out, "on air") {
		t.Fatalf("heard -n 1:\n%s", r.out)
	}
	r = f.run("", "heard", "--json").want(t, 0)
	var rows []dashRow
	if json.Unmarshal([]byte(r.out), &rows) != nil || len(rows) != 2 || rows[1].Callsign != "SP1ABC" {
		t.Fatalf("heard --json: %s", r.out)
	}
	// Follow: the existing rows oldest first, then the end of the live call once.
	d := fixtureDashboard()
	f.polls = 2
	calls := 0
	f.route("PANEL /api/dashboard", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		calls++
		if calls > 1 {
			dur := 9.0
			d.Heard[0].Live, d.Heard[0].Duration = false, &dur
		}
		writeJSON(w, 200, d)
	})
	r = f.run("", "heard", "-f").want(t, 0)
	if strings.Index(r.out, "SP1ABC") > strings.Index(r.out, "M0ABC") || strings.Count(r.out, "M0ABC") != 2 || !strings.Contains(r.out, "9s") {
		t.Fatalf("heard -f:\n%s", r.out)
	}
	f.polls = 0
	f.panelReplies(fixtureDashboard())
	r = f.run("", "links").want(t, 0)
	if !strings.Contains(r.out, "YSF00001") || !strings.Contains(r.out, "BM 2341") {
		t.Fatalf("links:\n%s", r.out)
	}
	r = f.run("", "--json", "version").want(t, 0)
	if !strings.Contains(r.out, `"panel": "0.10.0"`) {
		t.Fatalf("version: %s", r.out)
	}
	if len(f.posts()) != 0 {
		t.Fatal("reads posted")
	}
}

func TestCLIServiceListAndGap(t *testing.T) {
	f := newCLIFixture(t)
	f.route("RUN systemctl", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		io.WriteString(w, "Id=mmdvmhost.service\nLoadState=loaded\nActiveState=active\n\nId=dmrgateway.service\nLoadState=loaded\nActiveState=failed\n")
	})
	r := f.run("", "service", "list").want(t, 0)
	if !regexp.MustCompile(`MMDVMHost\s+active`).MatchString(r.out) || !regexp.MustCompile(`DMRGateway\s+failed`).MatchString(r.out) {
		t.Fatalf("service list:\n%s", r.out)
	}
	if r := f.run("", "service", "restart", "mmdvmhost").want(t, 1); !strings.Contains(r.errOut, "no route") {
		t.Fatalf("service restart: %s", r.errOut)
	}
	if len(f.reqs) != 0 {
		t.Fatal("service commands called the management API")
	}
}

func TestCLILog(t *testing.T) {
	f := newCLIFixture(t)
	running := true
	f.reply("GET /manage/api/livelog/sources", 200, liveLogSourceReply{Default: "mmdvmhost", Sources: []liveLogSourceInfo{
		{ID: "mmdvmhost", Label: "MMDVMHost", Kind: "file", Available: true, Running: &running},
		{ID: "update", Label: "Update", Kind: "path", Reason: "no log file"}}})
	r := f.run("", "log").want(t, 0)
	if !strings.Contains(r.out, "mmdvmhost *") || !strings.Contains(r.out, "no log file") {
		t.Fatalf("log sources:\n%s", r.out)
	}
	f.route("GET /manage/api/livelog", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		q := r.URL.Query()
		if q.Get("source") != "mmdvmhost" {
			t.Errorf("log query %s", r.URL.RawQuery)
		}
		if q.Get("offset") == "" {
			writeJSON(w, 200, tailReply{Offset: 10, Data: "M: first Password=" + cliTestPassword + "\n"})
		} else {
			if q.Get("offset") != "10" {
				t.Errorf("follow offset %s", q.Get("offset"))
			}
			writeJSON(w, 200, tailReply{Offset: 20, Data: "M: second\n"})
		}
	})
	f.polls = 1
	r = f.run("", "log", "mmdvmhost", "-f").want(t, 0)
	if !strings.Contains(r.out, "M: first Password=<hidden>") || !strings.Contains(r.out, "M: second") {
		t.Fatalf("log -f:\n%s", r.out)
	}
}

func TestCLIDoctor(t *testing.T) {
	f := newCLIFixture(t)
	f.panelReplies(fixtureDashboard())
	f.route("RUN timedatectl", func(w http.ResponseWriter, _ *http.Request, _ []byte) { io.WriteString(w, "yes\n") })
	f.route("RUN journalctl", func(w http.ResponseWriter, _ *http.Request, _ []byte) {})
	for _, n := range []string{"DMR_Hosts.txt", "DMRIds.dat"} {
		os.WriteFile(filepath.Join(f.dir, n), []byte("x\n"), 0o644)
	}
	os.WriteFile(filepath.Join(f.dir, "MMDVM-2026-11-28.log"), []byte("E: 2026-11-28 10:00:00.000 Cannot open the modem token=abc\nM: 2026-11-28 10:00:01.000 ok\n"), 0o644)
	env := func(e *cliEnv) {
		e.now = time.Now
		e.statfs = func(_ string, s *syscall.Statfs_t) error {
			s.Blocks, s.Bfree, s.Bavail, s.Bsize = 1000, 500, 500, 4096
			return nil
		}
	}
	r := f.runEnv("", env, "--json", "doctor")
	var out struct{ Checks []cliCheck }
	if err := json.Unmarshal([]byte(r.out), &out); err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, r.out)
	}
	got := map[string]string{}
	for _, c := range out.Checks {
		got[c.Name] = c.Status
	}
	want := map[string]string{"status panel": "ok", "modem": "ok", "DMR master": "fail", "networks": "warn", "DNS": "ok",
		"disk": "ok", "clock": "ok", "journal": "skip", "host files": "ok"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("doctor %s = %s, want %s (%v)", k, got[k], v, out.Checks)
		}
	}
	if r.code != 1 {
		t.Fatalf("doctor with a failed check exits %d", r.code)
	}
	if strings.Contains(r.out, "abc") {
		t.Fatalf("doctor printed a token: %s", r.out)
	}
	// The DMR master check follows /api/status Master: up from MMDVMHost's own
	// login (Type=Direct) is ok, a disabled network is skipped, not failed.
	for state, want := range map[string]string{"up": "ok", "off": "skip", "unknown": "warn"} {
		f.route("PANEL /api/status", func(w http.ResponseWriter, r *http.Request, _ []byte) {
			writeJSON(w, 200, Status{Node: "gospot", Modem: Signal{State: "up", Detail: "modem answered"},
				Master: Signal{State: state, Detail: "d", Source: "log: /var/log/gospot/MMDVM-*.log"}})
		})
		r = f.runEnv("", env, "--json", "doctor")
		out.Checks = nil
		if err := json.Unmarshal([]byte(r.out), &out); err != nil {
			t.Fatal(err)
		}
		for _, c := range out.Checks {
			if c.Name == "DMR master" && c.Status != want {
				t.Errorf("Master %s: doctor DMR master = %s, want %s", state, c.Status, want)
			}
		}
	}
}

// Issue #27: on a new board MMDVMHost is neither enabled nor configured (no
// controller marker, only the seeded INI), so the modem and DMR checks are
// skipped; once the unit is enabled or the marker exists, a stopped MMDVMHost
// fails. Missing host files fail with the command that fetches them.
func TestCLIDoctorRadioNotEnabled(t *testing.T) {
	f := newCLIFixture(t)
	d := fixtureDashboard()
	d.DMR.Network = true
	modem := Signal{State: "down", Detail: "MMDVMHost не запущен.", Source: "process: MMDVMHost"}
	master := Signal{State: "down", Detail: "MMDVMHost не запущен.", Source: "process: MMDVMHost"}
	f.route("PANEL /api/dashboard", func(w http.ResponseWriter, r *http.Request, _ []byte) { writeJSON(w, 200, d) })
	f.route("PANEL /api/status", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		writeJSON(w, 200, Status{Node: "gospot", Modem: modem, Master: master})
	})
	enabled := "disabled"
	f.route("RUN systemctl", func(w http.ResponseWriter, _ *http.Request, args []byte) {
		if string(args) == "is-enabled mmdvmhost.service" {
			io.WriteString(w, enabled+"\n")
		}
	})
	f.route("RUN timedatectl", func(w http.ResponseWriter, _ *http.Request, _ []byte) { io.WriteString(w, "yes\n") })
	unitLog := ""
	f.route("RUN journalctl", func(w http.ResponseWriter, _ *http.Request, args []byte) {
		if strings.Contains(string(args), "_SYSTEMD_UNIT=mmdvmhost.service") {
			io.WriteString(w, unitLog)
		}
	})
	os.WriteFile(filepath.Join(f.dir, "DMR_Hosts.txt"), []byte("x\n"), 0o644)
	env := func(e *cliEnv) {
		e.now = time.Now
		e.statfs = func(_ string, s *syscall.Statfs_t) error {
			s.Blocks, s.Bfree, s.Bavail, s.Bsize = 1000, 500, 500, 4096
			return nil
		}
	}
	doctor := func() (map[string]cliCheck, []cliCheck, int) {
		t.Helper()
		r := f.runEnv("", env, "--json", "doctor")
		var out struct{ Checks []cliCheck }
		if err := json.Unmarshal([]byte(r.out), &out); err != nil {
			t.Fatalf("doctor --json: %v\n%s", err, r.out)
		}
		got := map[string]cliCheck{}
		for _, c := range out.Checks {
			if _, seen := got[c.Name]; !seen || c.Status == "fail" {
				got[c.Name] = c
			}
		}
		return got, out.Checks, r.code
	}
	marker := filepath.Join(f.dir, "dstar-radio.mmdvmhost")

	// A new board: skipped, and the hint names Configuration > Apply.
	got, all, _ := doctor()
	for _, name := range []string{"modem", "DMR master"} {
		if c := got[name]; c.Status != "skip" || !strings.Contains(c.Detail, "radio not enabled yet (Configuration > Apply)") {
			t.Errorf("new board: %s = %+v (%v)", name, c, all)
		}
	}
	if c := got["host files"]; c.Status != "fail" || c.Detail != "DMRIds.dat missing (sudo systemctl start gospot-hostfiles.service)" {
		t.Errorf("host files = %+v", c)
	}

	// Host files present: the only failure left was the missing file.
	os.WriteFile(filepath.Join(f.dir, "DMRIds.dat"), []byte("x\n"), 0o644)
	if got, all, code := doctor(); code != 0 || got["modem"].Status != "skip" {
		t.Errorf("new board with host files exits %d: %v", code, all)
	}

	// The unit enabled but MMDVMHost stopped: a fault.
	enabled = "enabled"
	got, all, code := doctor()
	if c := got["modem"]; c.Status != "fail" || !strings.Contains(c.Detail, "mmdvmhost.service is enabled") || code != 1 {
		t.Errorf("enabled: modem = %+v, exit %d (%v)", c, code, all)
	}
	if c := got["DMR master"]; c.Status != "fail" {
		t.Errorf("enabled: DMR master = %+v", c)
	}

	// Issue #30: the unit enabled, MMDVMHost died at start: its last error.
	unitLog = `{"MESSAGE":"MMDVMHost: UARTController.cpp:237: Assertion ` + "`" + `!device.empty()' failed.","__REALTIME_TIMESTAMP":"1795880000000000"}` + "\n"
	got, all, _ = doctor()
	if c := got["modem"]; c.Status != "fail" || !strings.Contains(c.Detail,
		"(mmdvmhost.service is enabled; last error: MMDVMHost: UARTController.cpp:237: Assertion `!device.empty()' failed.; see sudo gospot log mmdvmhost)") {
		t.Errorf("enabled, last error: modem = %+v (%v)", c, all)
	}
	unitLog = ""

	// Configured (marker with a modem) but not enabled: a fault with the command.
	enabled = "disabled"
	os.WriteFile(marker, []byte("[Modem]\nHardware=zumspotusb\n"), 0o644)
	got, all, _ = doctor()
	if c := got["modem"]; c.Status != "fail" || !strings.Contains(c.Detail, "sudo systemctl enable --now mmdvmhost.service") {
		t.Errorf("marker: modem = %+v (%v)", c, all)
	}
	// The seeded marker (no modem chosen, issue #28) with modes on: the
	// Radio/Modem Type is missing (issue #30); with every mode off it is a
	// new board.
	os.WriteFile(marker, []byte("[Modem]\nHardware=\n"), 0o644)
	got, all, _ = doctor()
	if c := got["modem"]; c.Status != "fail" || !strings.Contains(c.Detail, "modes are on but no Radio/Modem Type is chosen "+
		"(Configuration > General Configuration: choose the modem and Apply)") {
		t.Errorf("seeded marker, modes on: modem = %+v (%v)", c, all)
	}
	modes := d.Modes
	d.Modes = nil
	for _, m := range modes {
		d.Modes = append(d.Modes, dashCell{Label: m.Label, State: "off"})
	}
	if got, all, _ := doctor(); got["modem"].Status != "skip" {
		t.Errorf("seeded marker, modes off: modem = %+v (%v)", got["modem"], all)
	}
	d.Modes = modes
	os.Remove(marker)

	// MMDVMHost runs and logged a modem fault: a fault whatever the unit says.
	modem = Signal{State: "down", Detail: "modem not answering", Source: "log: /var/log/gospot/MMDVM-*.log"}
	if got, _, _ := doctor(); got["modem"].Status != "fail" {
		t.Errorf("modem fault: %+v", got["modem"])
	}

	// D-StarRepeater runs the radio: MMDVMHost's state does not matter.
	modem = Signal{State: "down", Detail: "MMDVMHost не запущен.", Source: "process: MMDVMHost"}
	d.Controller = "dstarrepeater"
	if got, _, _ := doctor(); got["modem"].Status != "skip" {
		t.Errorf("D-StarRepeater: modem = %+v", got["modem"])
	}
}

func TestCLIHoseline(t *testing.T) {
	f := newCLIFixture(t)
	f.route("OPERATOR /api/hoseline", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.RawQuery != "tg=91" || r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "bad", 403)
			return
		}
		ws, err := wsUpgrade(w, r, "", 1024)
		if err != nil {
			return
		}
		ws.writeJSON(hoselineEvent{Type: "listening", TG: 91})
		ws.writeFrame(2, []byte{0xff, 0x7f, 0x00})
		ws.writeJSON(hoselineEvent{Type: "error", Message: "upstream closed"})
		ws.close(1000, "")
	})
	r := f.run("", "hoseline", "91").want(t, 1)
	if r.out != "\xff\x7f\x00" || !strings.Contains(r.errOut, "listening to TG 91") || !strings.Contains(r.errOut, "upstream closed") {
		t.Fatalf("hoseline: %q %q", r.out, r.errOut)
	}
	f.runEnv("", func(e *cliEnv) { e.stdoutTTY = true }, "hoseline", "91").want(t, 2)
	f.run("", "hoseline", "12").want(t, 2)
}

// --- writes ----------------------------------------------------------------------

func fixtureConfigure() cfgPage {
	return cfgPage{CSRF: cliTestToken, Revision: "rev-1", Sections: []cfgSection{
		{ID: "general", Title: "General Configuration", Apply: true, Rows: []cfgRow{{Cells: []cfgCell{
			th("Hostname", nil), td(text("confHostname", "gospot", nil))}}, {Cells: []cfgCell{
			th("Password", nil), td(cfgControl{Kind: "password", Name: "confPassword", Value: "ircddb-secret-91"})}}}},
		{ID: "dmr", Title: "DMR Configuration", Apply: true, Rows: []cfgRow{{Cells: []cfgCell{
			th("Color Code", nil), td(selectBox("dmrColorCode", "1", []linkOption{{"1", "1"}, {"7", "7"}}))}}}},
		{ID: "modes", Title: "MMDVMHost", Apply: true, Rows: []cfgRow{{Cells: []cfgCell{
			th("YSF", nil), td(cfgControl{Kind: "toggle", Name: "MMDVMModeFUSION", Value: "OFF", Attrs: map[string]string{"reveal": "1"}}),
			{Controls: []cfgControl{{Kind: "button", Text: "Apply"}, static("x")}}}}}},
		{ID: "adminpass", Title: "Remote Access Password", Form: "adminPassForm", Rows: []cfgRow{{Cells: []cfgCell{
			td(cfgControl{Kind: "password", Name: "adminPassword"}, cfgControl{Kind: "password", Name: "adminPasswordConfirm"})}}}},
	}}
}

func TestCLIConfig(t *testing.T) {
	f := newCLIFixture(t)
	f.secrets = append(f.secrets, "ircddb-secret-91", "new-Admin-Pass-1")
	page := fixtureConfigure()
	f.reply("GET /manage/api/configure", 200, page)
	var applied []map[string]any
	f.route("POST /manage/api/configure", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var in struct {
			Revision string            `json:"revision"`
			Form     map[string]string `json:"form"`
			Preview  bool              `json:"preview"`
		}
		json.Unmarshal(body, &in)
		if in.Revision != "rev-1" {
			t.Errorf("revision %q", in.Revision)
		}
		if in.Preview {
			// YSF on reveals its section.
			p := fixtureConfigure()
			p.Sections = append(p.Sections, cfgSection{ID: "ysf", Rows: []cfgRow{{Cells: []cfgCell{td(text("ysfStartupHost", "YSF00001", nil))}}}})
			writeJSON(w, 200, map[string]any{"revision": "rev-1", "sections": p.Sections})
			return
		}
		applied = append(applied, map[string]any{"form": in.Form})
		writeJSON(w, 200, map[string]any{"ok": true, "changed": []string{"mmdvmhost"}, "restarted": []string{"mmdvmhost.service"}})
	})

	r := f.run("", "config", "show", "--section", "general").want(t, 0)
	if !strings.Contains(r.out, "confHostname") || strings.Contains(r.out, "dmrColorCode") {
		t.Fatalf("config show --section:\n%s", r.out)
	}
	f.run("", "--json", "config", "show").want(t, 0)
	f.run("", "config", "show", "nosuch").want(t, 1)

	// One change posts the whole "config" form, as the page does.
	r = f.run("", "config", "set", "dmrColorCode=7").want(t, 0)
	if !strings.Contains(r.out, "mmdvmhost.service") || len(applied) != 1 {
		t.Fatalf("config set: %s %v", r.out, applied)
	}
	want := map[string]any{"confHostname": "gospot", "confPassword": "ircddb-secret-91", "dmrColorCode": "7", "MMDVMModeFUSION": "OFF"}
	if fmt.Sprint(applied[0]["form"]) != fmt.Sprint(want) {
		t.Fatalf("posted form %v, want %v", applied[0]["form"], want)
	}
	// A password in the arguments is refused before any write.
	before := len(f.posts())
	f.run("", "config", "set", "confPassword=x").want(t, 2)
	f.run("", "config", "set", "nosuch=1").want(t, 1)
	f.run("", "config", "set", "MMDVMModeFUSION=maybe").want(t, 2)
	if len(f.posts()) != before+1 { // only the preview of the unknown name
		t.Fatalf("refused changes posted: %v", f.posts()[before:])
	}
	// A mode switch: preview first, then the revealed control is posted too.
	applied = nil
	f.run("", "config", "set", "MMDVMModeFUSION=on", "ysfStartupHost=YSF00002").want(t, 0)
	if len(applied) != 1 || applied[0]["form"].(map[string]string)["ysfStartupHost"] != "YSF00002" ||
		applied[0]["form"].(map[string]string)["MMDVMModeFUSION"] != "ON" {
		t.Fatalf("reveal: %v", applied)
	}
	// The Remote Access Password: from stdin, its own form, confirmation filled.
	applied = nil
	r = f.run("new-Admin-Pass-1\n", "config", "set", "--secret", "adminPassword").want(t, 0)
	got := applied[0]["form"].(map[string]string)
	if len(got) != 2 || got["adminPassword"] != "new-Admin-Pass-1" || got["adminPasswordConfirm"] != "new-Admin-Pass-1" {
		t.Fatalf("admin password form: %v", got)
	}
	f.run("", "config", "set", "--secret", "confHostname").want(t, 1)
	f.run("", "config", "set", "--secret", "adminPassword").want(t, 1) // empty stdin

	// The CLI's own messages reach the operator whole: the secret masker
	// must not take the words after "password:" for a secret.
	own := map[string][]string{
		"gospot: confPassword is a password: pass it with --secret confPassword (read from stdin), never as an argument\n" +
			"Run 'gospot help' for usage.\n": {"config", "set", "confPassword=x"},
		"gospot: --secret confNoSuchPassword: no password control of that name on the Configuration page\n": {"config", "set", "--secret", "confNoSuchPassword"},
		"gospot: cannot read the adminPassword from stdin\n":                                                {"config", "set", "--secret", "adminPassword"},
	}
	for want, args := range own {
		if r := f.run("", args...); r.errOut != want {
			t.Errorf("gospot %v\n got %q\nwant %q", args, r.errOut, want)
		}
	}
	r = f.runEnv("", func(e *cliEnv) { e.stdinTTY = true }, "config", "set", "--secret", "adminPassword").want(t, 1)
	if want := "adminPassword: \ngospot: cannot read the adminPassword: no terminal\n"; r.errOut != want {
		t.Errorf("hidden prompt failure\n got %q\nwant %q", r.errOut, want)
	}
	r = f.run("", "--json", "config", "set", "confPassword=x").want(t, 2)
	if !strings.Contains(r.out, `"error": "confPassword is a password: pass it with --secret confPassword (read from stdin), never as an argument"`) {
		t.Errorf("usage --json: %s", r.out)
	}
}

// Issue #32: a BrandMeister master chosen in the same command reveals its
// Hotspot Security row; --secret sets it in the same Apply, read from stdin.
func TestCLIConfigSecretOfARevealedRow(t *testing.T) {
	f := newCLIFixture(t)
	f.secrets = append(f.secrets, "Hotspot-Pass-7")
	bm := "44.131.4.1,passw0rd,62031,BM_2341_United_Kingdom"
	masters := []linkOption{{"89.185.97.38,PASSWORD,55555,DMR+_IPSC2-QUADNET", "DMR+_IPSC2-QUADNET"}, {bm, "BM_2341_United_Kingdom"}}
	page := func(withBM bool) cfgPage {
		rows := []cfgRow{{Cells: []cfgCell{th("DMR Master", nil), td(cfgRevealing(selectBox("dmrMasterHost", masters[0].Value, masters)))}}}
		if withBM {
			rows = append(rows, cfgRow{ID: "bmHSSecurity", Cells: []cfgCell{th("Hotspot Security", nil),
				td(cfgControl{Kind: "password", Name: "bmHSSecurity"})}})
		}
		return cfgPage{CSRF: cliTestToken, Revision: "rev-1", Sections: []cfgSection{{ID: "dmr", Title: "DMR Configuration", Apply: true, Rows: rows}}}
	}
	f.reply("GET /manage/api/configure", 200, page(false))
	var applied []map[string]string
	previews := 0
	f.route("POST /manage/api/configure", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var in struct {
			Form    map[string]string `json:"form"`
			Preview bool              `json:"preview"`
		}
		json.Unmarshal(body, &in)
		if in.Preview {
			previews++
			if _, ok := in.Form["bmHSSecurity"]; ok {
				t.Error("the preview carried the secret")
			}
			writeJSON(w, 200, map[string]any{"revision": "rev-1", "sections": page(in.Form["dmrMasterHost"] == bm).Sections})
			return
		}
		applied = append(applied, in.Form)
		writeJSON(w, 200, map[string]any{"ok": true, "changed": []string{"mmdvmhost"}, "restarted": []string{"mmdvmhost.service"}})
	})
	f.run("Hotspot-Pass-7\n", "config", "set", "dmrMasterHost=BM_2341_United_Kingdom", "--secret", "bmHSSecurity").want(t, 0)
	if previews != 1 || len(applied) != 1 || applied[0]["dmrMasterHost"] != bm || applied[0]["bmHSSecurity"] != "Hotspot-Pass-7" {
		t.Fatalf("previews %d, applied %v", previews, applied)
	}
	// Given as an argument it is refused, also when only the preview shows it.
	before := len(applied)
	f.run("", "config", "set", "dmrMasterHost=BM_2341_United_Kingdom", "bmHSSecurity=x").want(t, 2)
	if len(applied) != before {
		t.Fatal("a password from the arguments was applied")
	}
	// Without the master the row is not there.
	f.run("Hotspot-Pass-7\n", "config", "set", "--secret", "bmHSSecurity").want(t, 1)
}

// cliErrorText leaves the CLI's own messages alone and masks the rest:
// server replies, log lines, and own text wrapped with anything else.
func TestCLIErrorTextMasksOnlyForeignText(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{errNeedRoot, "this command uses the management API and needs the admin password: run it with sudo"},
		{ownf("cannot read the %s: %v", "DMR Network Password", errors.New("EOF")), "cannot read the DMR Network Password: EOF"},
		{fmt.Errorf("config: %w", errNeedRoot), "config: this command uses the management API and needs the admin password: <hidden> it with sudo"},
		{&cliHTTPError{"POST", "/manage/api/configure", 400, "Password: hunter2 rejected"}, "POST /manage/api/configure: HTTP 400: Password: <hidden> rejected"},
		{errors.New("BrandMeister: token=abc"), "BrandMeister: token=<hidden>"},
	} {
		if got := cliErrorText(c.err); got != c.want {
			t.Errorf("%v\n got %q\nwant %q", c.err, got, c.want)
		}
	}
}

func TestCLIExpert(t *testing.T) {
	f := newCLIFixture(t)
	f.secrets = append(f.secrets, "dmr-net-pass-55", "new-dmr-pass-66")
	f.reply("GET /manage/api/expert/mmdvmhost", 200, quickReply{CSRF: cliTestToken, Revision: "q1", File: "mmdvmhost", Sections: []quickSection{
		{Name: "General", Keys: [][2]string{{"Callsign", "M1ABC"}, {"Id", "1234567"}}},
		{Name: "DMR Network", Keys: [][2]string{{"Password", "dmr-net-pass-55"}, {"Port", "62031"}}}}})
	var posted []map[string]any
	f.route("POST /manage/api/expert/mmdvmhost", func(w http.ResponseWriter, r *http.Request, body []byte) {
		var v map[string]any
		json.Unmarshal(body, &v)
		posted = append(posted, v)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	r := f.run("", "expert", "get", "mmdvmhost").want(t, 0)
	if !strings.Contains(r.out, "M1ABC") || !strings.Contains(r.out, profileMasked) {
		t.Fatalf("expert get:\n%s", r.out)
	}
	if r := f.run("", "expert", "get", "mmdvmhost", "General", "Id").want(t, 0); r.out != "1234567\n" {
		t.Fatalf("expert get key: %q", r.out)
	}
	f.run("", "--json", "expert", "get", "mmdvmhost").want(t, 0)
	f.run("", "expert", "get", "nosuchfile").want(t, 2)
	f.run("", "expert", "set", "mmdvmhost", "General", "Callsign=M1XYZ").want(t, 0)
	b, _ := json.Marshal(posted[0])
	if string(b) != `{"revision":"q1","values":{"DMR Network":{"Password":"dmr-net-pass-55","Port":"62031"},"General":{"Callsign":"M1XYZ","Id":"1234567"}}}` {
		t.Fatalf("expert set body %s", b)
	}
	f.run("", "expert", "set", "mmdvmhost", "DMR Network", "Password=x").want(t, 2)
	f.run("", "expert", "set", "mmdvmhost", "General", "Nope=1").want(t, 1)
	f.run("", "expert", "set", "mmdvmhost", "Nope", "Id=1").want(t, 1)
	f.run("new-dmr-pass-66\n", "expert", "set", "mmdvmhost", "DMR Network", "--secret", "Password").want(t, 0)
	if posted[1]["values"].(map[string]any)["DMR Network"].(map[string]any)["Password"] != "new-dmr-pass-66" {
		t.Fatalf("secret key: %v", posted[1])
	}
	if len(posted) != 2 {
		t.Fatalf("refused writes posted: %d", len(posted))
	}

	// Full Edit from stdin; unchanged text writes nothing; cron refusals.
	f.reply("GET /manage/api/expert/full/cron", 200, map[string]any{"csrf": cliTestToken, "exists": true, "revision": "c1", "text": "a\n"})
	var text []string
	f.route("POST /manage/api/expert/full/cron", func(w http.ResponseWriter, r *http.Request, body []byte) {
		v := decodeBody(t, fixReq{Body: body})
		if v["revision"] != "c1" {
			t.Errorf("cron revision %v", v["revision"])
		}
		text = append(text, v["text"].(string))
		if strings.Contains(v["text"].(string), "curl") {
			writeJSON(w, 200, map[string]any{"ok": false, "blocked": []string{"curl x | sh"}})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	f.run("a\nb\n", "expert", "edit", "cron", "--from", "-").want(t, 0)
	f.run("a\n", "expert", "edit", "cron", "--from", "-").want(t, 0)
	if r := f.run("curl x | sh\n", "expert", "edit", "cron", "--from", "-").want(t, 1); !strings.Contains(r.errOut, "refused") {
		t.Fatalf("cron refusal: %s", r.errOut)
	}
	if len(text) != 2 || text[0] != "a\nb\n" {
		t.Fatalf("full edit texts %q", text)
	}
	f.run("", "expert", "edit", "cron").want(t, 2) // no terminal for $EDITOR
	// With a terminal the editor's result is posted.
	f.runEnv("", func(e *cliEnv) {
		e.stdinTTY = true
		e.editor = func(_ context.Context, path string) error {
			if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
				t.Errorf("edit file mode %v", fi.Mode())
			}
			return os.WriteFile(path, []byte("edited\n"), 0o600)
		}
	}, "expert", "edit", "cron").want(t, 0)
	if text[len(text)-1] != "edited\n" {
		t.Fatalf("editor text %q", text)
	}
	f.reply("GET /manage/api/expert/full/wpaconfig", 200, map[string]any{"csrf": cliTestToken, "exists": true, "revision": "w", "text": "network={\n\tpsk=0123abcd\n}\n"})
	if r := f.run("", "expert", "get", "--full", "wpaconfig").want(t, 0); strings.Contains(r.out, "0123abcd") {
		t.Fatalf("full get printed a psk: %s", r.out)
	}
}

func TestCLICSSAndKeys(t *testing.T) {
	f := newCLIFixture(t)
	f.secrets = append(f.secrets, "old-bm-key-123", "new-bm-key-456", "dapnet-key-789")
	f.reply("GET /manage/api/expert/css", 200, map[string]any{"csrf": cliTestToken, "revision": "css1", "exists": true,
		"sections": []quickSection{{Name: "Background", Keys: [][2]string{{"Page", "edf0f5"}, {"Content", "ffffff"}}}}})
	var bodies []map[string]any
	f.route("POST /manage/api/expert/css", func(w http.ResponseWriter, r *http.Request, body []byte) {
		bodies = append(bodies, decodeBody(t, fixReq{Body: body}))
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	f.run("", "css", "set", "Background", "Page=000000").want(t, 0)
	f.run("", "css", "reset").want(t, 2) // no --yes, no terminal
	f.runEnv("NO\n", func(e *cliEnv) { e.stdinTTY = true }, "css", "reset").want(t, 1)
	f.run("", "css", "reset", "--yes").want(t, 0)
	b, _ := json.Marshal(bodies)
	if string(b) != `[{"action":"save","revision":"css1","values":{"Background":{"Content":"ffffff","Page":"000000"}}},{"action":"reset","confirm":"RESET","revision":"css1"}]` {
		t.Fatalf("css bodies %s", b)
	}

	f.reply("GET /manage/api/expert/keys", 200, map[string]any{"csrf": cliTestToken, "targets": []any{
		map[string]any{"id": "bm", "title": "BrandMeister API", "sections": []any{[]any{"key", []any{[]any{"apikey", "old-bm-key-123"}}}}},
		map[string]any{"id": "dapnet", "title": "DAPNET API", "sections": []any{[]any{"DAPNETAPI", []any{[]any{"USER", "M1ABC"}, []any{"PASS", "dapnet-key-789"}}}}}}})
	var keys []map[string]any
	f.route("POST /manage/api/expert/keys", func(w http.ResponseWriter, r *http.Request, body []byte) {
		keys = append(keys, decodeBody(t, fixReq{Body: body}))
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	r := f.run("", "keys", "show").want(t, 0)
	if !strings.Contains(r.out, "apikey") || !strings.Contains(r.out, "(set)") {
		t.Fatalf("keys show:\n%s", r.out)
	}
	f.run("", "--json", "keys", "show").want(t, 0)
	f.run("", "api", "/manage/api/expert/keys").want(t, 0) // masked by the generic printer
	f.run("new-bm-key-456\n", "keys", "set", "bm", "key", "apikey").want(t, 0)
	f.run("dapnet-new\n", "keys", "set", "dapnet", "DAPNETAPI", "PASS").want(t, 0)
	f.run("x\n", "keys", "set", "bm", "key", "nosuch").want(t, 1)
	b, _ = json.Marshal(keys)
	if string(b) != `[{"target":"bm","values":{"key":{"apikey":"new-bm-key-456"}}},{"target":"dapnet","values":{"DAPNETAPI":{"PASS":"dapnet-new","USER":"M1ABC"}}}]` {
		t.Fatalf("keys bodies %s", b)
	}
}

func TestCLILinksBMTGIF(t *testing.T) {
	f := newCLIFixture(t)
	f.secrets = append(f.secrets, "bm-api-key-v2")
	f.reply("GET /manage/api/links", 200, linksReply{CSRF: cliTestToken, Managers: []linkManager{
		{Mode: "YSF", Selected: "none", Options: []linkOption{{"none", "None"}, {"YSF00001", "YSF00001 - Parrot"}}}}})
	var links []map[string]any
	f.route("POST /manage/api/links", func(w http.ResponseWriter, r *http.Request, body []byte) {
		links = append(links, decodeBody(t, fixReq{Body: body}))
		writeJSON(w, 200, map[string]string{"output": "linked"})
	})
	if r := f.run("", "link", "ysf", "YSF00001").want(t, 0); r.out != "linked\n" {
		t.Fatalf("link output %q", r.out)
	}
	f.run("", "link", "ysf", "YSF00001 - Parrot").want(t, 0)
	f.run("", "unlink", "YSF").want(t, 0)
	f.run("", "link", "YSF", "YSF99999").want(t, 1)
	f.run("", "link", "P25", "10200").want(t, 1)
	b, _ := json.Marshal(links)
	if string(b) != `[{"action":"link","mode":"YSF","room":"","target":"YSF00001"},{"action":"link","mode":"YSF","room":"","target":"YSF00001"},{"action":"unlink","mode":"YSF","room":"","target":"none"}]` {
		t.Fatalf("link bodies %s", b)
	}
	f.reply("GET /manage/api/links/dstar", 200, map[string]any{"csrf": cliTestToken, "available": true, "modules": []string{"M1ABC  B"}})
	var dstar []map[string]any
	f.route("POST /manage/api/links/dstar", func(w http.ResponseWriter, r *http.Request, body []byte) {
		dstar = append(dstar, decodeBody(t, fixReq{Body: body}))
		writeJSON(w, 200, map[string]string{"output": "ok"})
	})
	f.run("", "link", "dstar", "M1ABC  B", "REF001", "c").want(t, 0)
	f.run("", "unlink", "dstar", "M1ABC  B").want(t, 0)
	b, _ = json.Marshal(dstar)
	if string(b) != `[{"action":"LINK","custom":false,"letter":"C","module":"M1ABC  B","refName":"REF001"},{"action":"UNLINK","custom":false,"letter":"","module":"M1ABC  B","refName":""}]` {
		t.Fatalf("dstar bodies %s", b)
	}

	f.reply("GET /manage/api/bm/peer", 200, map[string]any{"csrf": cliTestToken, "peer": map[string]any{"id": 234123401, "simplex": true, "bm": true}})
	f.reply("GET /manage/api/bm/profile", 200, map[string]any{"id": 234123401, "static": []any{map[string]any{"slot": 0, "talkgroup": 91}}, "dynamic": []any{}})
	var subs []map[string]any
	f.route("POST /manage/api/bm/subscription", func(w http.ResponseWriter, r *http.Request, body []byte) {
		subs = append(subs, decodeBody(t, fixReq{Body: body}))
		w.WriteHeader(204)
	})
	var bmKey []map[string]any
	f.route("POST /manage/api/bm/key", func(w http.ResponseWriter, r *http.Request, body []byte) {
		bmKey = append(bmKey, decodeBody(t, fixReq{Body: body}))
		w.WriteHeader(204)
	})
	f.route("POST /manage/api/links/bm", func(w http.ResponseWriter, r *http.Request, body []byte) {
		subs = append(subs, decodeBody(t, fixReq{Body: body}))
		writeJSON(w, 200, map[string]string{"output": "BrandMeister APIv2: OK"})
	})
	if r := f.run("", "bm", "static").want(t, 0); !regexp.MustCompile(`static\s+0\s+91`).MatchString(r.out) {
		t.Fatalf("bm static list:\n%s", r.out)
	}
	f.run("", "bm", "static", "add", "2341").want(t, 0)
	f.run("", "bm", "static", "delete", "91").want(t, 0)
	f.run("", "bm", "static", "add", "2341", "--slot", "2").want(t, 2) // simplex
	f.run("", "bm", "drop", "dynamic").want(t, 0)
	f.run("bm-api-key-v2\n", "bm", "key").want(t, 0)
	b, _ = json.Marshal(subs)
	if string(b) != `[{"action":"add","group":2341,"peer":234123401,"slot":0},{"action":"delete","group":91,"peer":234123401,"slot":0},{"action":"drop-dynamic","slot":"","tg":""}]` {
		t.Fatalf("bm bodies %s", b)
	}
	if len(bmKey) != 1 || bmKey[0]["key"] != "bm-api-key-v2" {
		t.Fatalf("bm key %v", bmKey)
	}

	var tgif []map[string]any
	f.route("POST /manage/api/links/tgif", func(w http.ResponseWriter, r *http.Request, body []byte) {
		tgif = append(tgif, decodeBody(t, fixReq{Body: body}))
		writeJSON(w, 200, map[string]string{"output": "Static Talkgroup added."})
	})
	f.reply("GET /manage/api/links/tgif", 200, map[string]any{"id": "1234567", "static": []string{"91"}, "dynamic": []string{}, "staticState": "ok", "dynamicState": "ok"})
	f.run("", "tgif", "static").want(t, 0)
	f.run("", "tgif", "static", "add", "91", "--slot", "2").want(t, 0)
	f.run("", "tgif", "static", "add", "91").want(t, 2)
	f.run("", "tgif", "dynamic", "unlink", "--slot", "1").want(t, 0)
	f.run("", "tgif", "legacy", "link", "31665").want(t, 0)
	b, _ = json.Marshal(tgif)
	if string(b) != `[{"action":"ADD","kind":"static","slot":"2","tg":"91"},{"action":"DEL","kind":"dynamic","slot":"1","tg":""},{"action":"LINK","kind":"legacy","slot":"","tg":"31665"}]` {
		t.Fatalf("tgif bodies %s", b)
	}
}

func TestCLICalibrateJitter(t *testing.T) {
	f := newCLIFixture(t)
	running := false
	quit := make(chan struct{}, 1)
	var cmds []string
	f.route("GET /manage/api/calibration", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.RawQuery == "" {
			writeJSON(w, 200, map[string]any{"csrf": cliTestToken, "offset": 0, "data": "", "running": false, "revision": "cal1", "rxFrequency": "435000000", "rxOffset": "0"})
			return
		}
		writeJSON(w, 200, map[string]any{"csrf": cliTestToken, "offset": 5, "data": map[bool]string{true: "", false: "MMDVMCal\n"}[r.URL.RawQuery == "offset=5"], "running": running})
	})
	f.route("POST /manage/api/calibration", func(w http.ResponseWriter, r *http.Request, body []byte) {
		v := decodeBody(t, fixReq{Body: body})
		switch v["action"] {
		case "start":
			running = true
			writeJSON(w, 202, map[string]bool{"started": true})
		case "cmd":
			cmds = append(cmds, fmt.Sprint(v["cmd"], v["param"]))
			if v["cmd"] == "q" {
				running = false
				quit <- struct{}{}
			}
			writeJSON(w, 200, map[string]bool{"ok": true})
		case "saveoffset":
			if v["revision"] != "cal1" || v["param"] != "-150" {
				t.Errorf("saveoffset %v", v)
			}
			writeJSON(w, 200, map[string]any{"ok": true, "revision": "cal2", "rxOffset": "-150"})
		}
	})
	if r := f.run("", "calibrate", "offset", "-150").want(t, 0); !strings.Contains(r.out, "-150") {
		t.Fatalf("offset: %s", r.out)
	}
	r := f.run("k\nz 25\nbogus\nq\n", "calibrate").want(t, 0)
	if strings.Join(cmds, ",") != "k,z25,q" || !strings.Contains(r.out, "MMDVMCal") || !strings.Contains(r.errOut, "unknown key") {
		t.Fatalf("calibrate: %v %q %q", cmds, r.out, r.errOut)
	}
	f.run("", "calibrate", "status").want(t, 0)

	jitterRunning := true
	f.route("GET /manage/api/expert/jitter", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.URL.RawQuery == "" {
			writeJSON(w, 200, map[string]any{"csrf": cliTestToken, "running": false, "offset": 100, "data": ""})
			return
		}
		writeJSON(w, 200, map[string]any{"csrf": cliTestToken, "running": jitterRunning, "offset": 12, "data": map[bool]string{true: "ping 1 ms\n", false: ""}[r.URL.RawQuery == "offset=0"]})
		jitterRunning = false
	})
	var groups []string
	f.route("POST /manage/api/expert/jitter", func(w http.ResponseWriter, r *http.Request, body []byte) {
		groups = append(groups, fmt.Sprint(decodeBody(t, fixReq{Body: body})["group"]))
		writeJSON(w, 202, map[string]string{"target": "BM"})
	})
	f.polls = 5
	if r := f.run("", "jitter", "brandmeister").want(t, 0); !strings.Contains(r.out, "ping 1 ms") {
		t.Fatalf("jitter: %q", r.out)
	}
	f.run("", "jitter", "nope").want(t, 2)
	if strings.Join(groups, ",") != "brandmeister" {
		t.Fatalf("jitter groups %v", groups)
	}
}

func TestCLIMaintenance(t *testing.T) {
	f := newCLIFixture(t)
	zip := []byte("PK\x03\x04fixture-zip")
	f.route("GET /manage/api/backup/classic", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		w.Header().Set("Content-Disposition", `attachment; filename="GoSpot_Config_gospot3_2026-Nov-28.zip"`)
		w.Write(zip)
	})
	var restored [][]byte
	f.route("POST /manage/api/backup/classic", func(w http.ResponseWriter, r *http.Request, body []byte) {
		if r.Header.Get("Content-Type") != "application/zip" {
			t.Errorf("restore type %s", r.Header.Get("Content-Type"))
		}
		restored = append(restored, body)
		writeJSON(w, 200, map[string]any{"ok": true, "output": []string{"Restored"}})
	})
	wd, _ := os.Getwd()
	os.Chdir(f.dir)
	defer os.Chdir(wd)
	f.run("", "backup").want(t, 0)
	fi, err := os.Stat(filepath.Join(f.dir, "GoSpot_Config_gospot3_2026-Nov-28.zip"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup file %v %v", fi, err)
	}
	f.run("", "backup").want(t, 1) // never overwrites
	f.runEnv("", func(e *cliEnv) { e.stdoutTTY = true }, "backup", "-o", "-").want(t, 2)
	f.run("", "restore", "GoSpot_Config_gospot3_2026-Nov-28.zip").want(t, 2)
	f.run("", "restore", "GoSpot_Config_gospot3_2026-Nov-28.zip", "--yes").want(t, 0)
	if len(restored) != 1 || !bytes.Equal(restored[0], zip) {
		t.Fatalf("restored %q", restored)
	}

	var power, update, reset []string
	f.reply("GET /manage/api/update", 200, map[string]any{"csrf": cliTestToken, "offset": 0, "data": "", "running": false})
	f.route("POST /manage/api/update", func(w http.ResponseWriter, r *http.Request, body []byte) {
		update = append(update, string(body))
		writeJSON(w, 202, map[string]bool{"started": true})
	})
	f.route("POST /manage/api/power", func(w http.ResponseWriter, r *http.Request, body []byte) {
		power = append(power, string(body))
		writeJSON(w, 202, map[string]string{"action": "reboot"})
	})
	f.route("POST /manage/api/configure/factory-reset", func(w http.ResponseWriter, r *http.Request, body []byte) {
		reset = append(reset, string(body))
		writeJSON(w, 200, map[string]any{"ok": true, "output": []string{"done"}})
	})
	f.run("", "update").want(t, 2)
	f.run("", "update", "--yes", "--no-follow").want(t, 0)
	f.run("", "power", "reboot").want(t, 2)
	f.runEnv("no\n", func(e *cliEnv) { e.stdinTTY = true }, "power", "reboot").want(t, 1)
	f.runEnv("yes\n", func(e *cliEnv) { e.stdinTTY = true }, "power", "reboot").want(t, 0)
	f.run("", "power", "shutdown", "--yes").want(t, 0)
	f.run("", "factory-reset").want(t, 2)
	f.runEnv("yes\n", func(e *cliEnv) { e.stdinTTY = true }, "factory-reset").want(t, 1) // must type RESET
	f.run("", "factory-reset", "--yes").want(t, 0)
	if fmt.Sprint(update, power, reset) != `[{"confirm":true}] [{"action":"reboot"} {"action":"shutdown"}] [{"confirm":"RESET"}]` {
		t.Fatalf("maintenance bodies %v %v %v", update, power, reset)
	}
}

func TestCLIWifi(t *testing.T) {
	f := newCLIFixture(t)
	f.secrets = append(f.secrets, "wifi-passphrase-1")
	f.reply("GET /manage/api/wifi", 200, wifiState{CSRF: cliTestToken, Revision: "wifi1", Backend: "networkmanager", Interface: "wlan0",
		Country: "GB", Networks: []wifiNetwork{{ID: "n1", SSID: "Home", Secured: true}, {ID: "n2", SSID: "Club", Secured: true}}})
	var saves []string
	f.route("POST /manage/api/wifi", func(w http.ResponseWriter, r *http.Request, body []byte) {
		saves = append(saves, string(body))
		writeJSON(w, 200, map[string]any{"ok": true, "message": "saved"})
	})
	r := f.run("", "wifi").want(t, 0)
	if !strings.Contains(r.out, "Home") || !strings.Contains(r.out, "networkmanager") {
		t.Fatalf("wifi show:\n%s", r.out)
	}
	f.run("wifi-passphrase-1\n", "wifi", "add", "Field").want(t, 0)
	f.run("", "wifi", "add", "Cafe", "--open").want(t, 0)
	f.run("", "wifi", "remove", "Home").want(t, 0)
	f.run("", "wifi", "remove", "Nowhere").want(t, 1)
	f.run("", "wifi", "country", "ua").want(t, 0)
	f.run("", "wifi", "reset").want(t, 2)
	f.run("", "wifi", "up").want(t, 0)
	want := []string{
		`{"action":"save","country":"GB","networks":[{"id":"n1","ssid":"Home","psk":""},{"id":"n2","ssid":"Club","psk":""},{"ssid":"Field","psk":"wifi-passphrase-1"}],"revision":"wifi1"}`,
		`{"action":"save","country":"GB","networks":[{"id":"n1","ssid":"Home","psk":""},{"id":"n2","ssid":"Club","psk":""},{"ssid":"Cafe","psk":""}],"revision":"wifi1"}`,
		`{"action":"save","country":"GB","networks":[{"id":"n2","ssid":"Club","psk":""}],"revision":"wifi1"}`,
		`{"action":"save","country":"UA","networks":[{"id":"n1","ssid":"Home","psk":""},{"id":"n2","ssid":"Club","psk":""}],"revision":"wifi1"}`,
		`{"action":"up"}`,
	}
	if strings.Join(saves, "\n") != strings.Join(want, "\n") {
		t.Fatalf("wifi bodies:\n%s", strings.Join(saves, "\n"))
	}
}

func TestCLIProfiles(t *testing.T) {
	f := newCLIFixture(t)
	now := time.Date(2026, 11, 28, 0, 45, 10, 0, time.UTC)
	f.reply("GET /manage/api/profiles", 200, map[string]any{"csrf": cliTestToken, "limit": 32, "controls": []string{"confFREQ"},
		"active": map[string]any{"id": "3cc428bfe60dfe24", "name": "BM DMR", "modified": true},
		"profiles": []profileSummary{{ID: "3cc428bfe60dfe24", Name: "BM DMR", Created: now, Updated: now, Controls: 21, Modes: []string{"DMR"}, Frequency: "438.800000 MHz"},
			{ID: "0000000000000001", Name: "YSF", Created: now, Updated: now, Controls: 3, Modes: []string{"FUSION"}}}})
	var actions []string
	f.route("POST /manage/api/profiles", func(w http.ResponseWriter, r *http.Request, body []byte) {
		v := decodeBody(t, fixReq{Body: body})
		actions = append(actions, string(body))
		switch v["action"] {
		case "preview":
			writeJSON(w, 200, map[string]any{"revision": "p-rev", "restart": true, "system": []string{}, "skipped": []string{},
				"controls": []any{map[string]string{"control": "confFREQ", "from": "438.800000", "to": "433.450000"}},
				"changes":  []any{map[string]any{"file": "mmdvmhost", "section": "Info", "key": "RXFrequency", "from": "438800000", "to": "433450000"}}})
		case "apply":
			writeJSON(w, 200, map[string]any{"ok": true, "profile": "YSF", "changed": []string{"mmdvmhost"}, "restarted": []string{"mmdvmhost.service"}})
		case "capture":
			writeJSON(w, 200, map[string]any{"revision": "c-rev", "controls": []any{map[string]string{"control": "dmrColorCode", "from": "1", "to": "7"}}})
		default:
			writeJSON(w, 200, map[string]any{"ok": true})
		}
	})
	f.reply("GET /manage/api/profiles/export", 200, map[string]any{"gospotProfile": 1, "name": "YSF", "description": "", "values": map[string]string{"confFREQ": "433.450000"}})
	r := f.run("", "profiles").want(t, 0)
	if !strings.Contains(r.out, "*+") || !strings.Contains(r.out, "438.800000 MHz") {
		t.Fatalf("profiles list:\n%s", r.out)
	}
	f.run("", "profiles", "save", "Club net", "--description", "club").want(t, 0)
	f.run("", "profiles", "preview", "ysf").want(t, 0)
	f.run("", "profiles", "apply", "ysf").want(t, 2)
	r = f.run("", "profiles", "apply", "YSF", "--yes").want(t, 0)
	if !strings.Contains(r.out, "mmdvmhost.service") || !strings.Contains(r.out, "433.450000") {
		t.Fatalf("apply:\n%s", r.out)
	}
	f.run("", "profiles", "apply", "nosuch", "--yes").want(t, 1)
	f.run("", "profiles", "delete", "0000000000000001", "--yes").want(t, 0)
	exp := filepath.Join(f.dir, "p.json")
	f.run("", "profiles", "export", "YSF", "-o", exp).want(t, 0)
	f.run("", "profiles", "import", exp, "--name", "YSF copy").want(t, 0)
	f.run("", "profiles", "pin", "ysf").want(t, 0)
	f.run("", "profiles", "unpin", "BM DMR").want(t, 0)
	f.run("", "profiles", "update", "BM DMR").want(t, 2)
	if r := f.run("", "profiles", "update", "BM DMR", "--yes").want(t, 0); !strings.Contains(r.out, "dmrColorCode") || !strings.Contains(r.out, "updated") {
		t.Fatalf("update:\n%s", r.out)
	}
	want := []string{
		`{"action":"save","description":"club","name":"Club net"}`,
		`{"action":"preview","id":"0000000000000001"}`,
		`{"action":"preview","id":"0000000000000001"}`, // apply without --yes stops after the preview
		`{"action":"preview","id":"0000000000000001"}`,
		`{"action":"apply","id":"0000000000000001","revision":"p-rev"}`,
		`{"action":"delete","id":"0000000000000001"}`,
		`{"action":"import","profile":{"description":"","gospotProfile":1,"name":"YSF copy","values":{"confFREQ":"433.450000"}}}`,
		`{"action":"pin","id":"0000000000000001","pinned":true}`,
		`{"action":"pin","id":"3cc428bfe60dfe24","pinned":false}`,
		`{"action":"capture","id":"3cc428bfe60dfe24"}`, // update without --yes stops after the difference
		`{"action":"capture","id":"3cc428bfe60dfe24"}`,
		`{"action":"update","id":"3cc428bfe60dfe24","revision":"c-rev"}`,
	}
	if strings.Join(actions, "\n") != strings.Join(want, "\n") {
		t.Fatalf("profile bodies:\n%s", strings.Join(actions, "\n"))
	}
}

func TestCLIAPI(t *testing.T) {
	f := newCLIFixture(t)
	f.panelReplies(fixtureDashboard())
	if r := f.run("", "api", "/api/dashboard").want(t, 0); !strings.Contains(r.out, `"Callsign": "M1ABC"`) {
		t.Fatalf("api: %s", r.out)
	}
	f.run("", "api", "https://example.com/x").want(t, 2)
	f.run("", "api", "-X", "POST", "/api/dashboard", "--data", "-").want(t, 2)
	f.route("POST /manage/api/configure", func(w http.ResponseWriter, r *http.Request, body []byte) {
		if string(body) != `{"revision":"r","form":{},"preview":true}` {
			t.Errorf("api body %s", body)
		}
		writeJSON(w, 200, map[string]any{"revision": "r", "sections": []any{}})
	})
	f.run(`{"revision":"r","form":{},"preview":true}`, "api", "-X", "POST", "/manage/api/configure", "--data", "-").want(t, 0)
	f.run(`not json`, "api", "-X", "POST", "/manage/api/configure", "--data", "-").want(t, 2)
	f.reply("GET /manage/api/expert/full/dmrgateway", 409, nil)
	if r := f.run("", "--json", "api", "/manage/api/expert/full/dmrgateway").want(t, 1); !strings.Contains(r.out, `"status": 409`) {
		t.Fatalf("api error json: %s", r.out)
	}
}
