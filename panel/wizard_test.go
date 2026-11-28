package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func wizardSetup(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	if err := os.WriteFile(filepath.Join(dir, "admin-password"), []byte("admin-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func wizardTestMux(helper wizardHelper, assetDir string) *http.ServeMux {
	mux := http.NewServeMux()
	registerWizardRoutes(mux, helper, assetDir)
	return mux
}

func TestWizardAuthentication(t *testing.T) {
	wizardSetup(t)
	never := func(context.Context, string, []byte) ([]byte, error) {
		t.Fatal("unexpected helper call")
		return nil, nil
	}
	paths := []string{"/", "/manage", "/manage/", "/manage/assets/app.js", "/manage/api/config"}
	assets := t.TempDir()
	mux := wizardTestMux(never, assets)
	for _, path := range paths {
		for _, tc := range []struct {
			base, user, pass string
			status           int
		}{
			{"https://node", "", "", 401},
			{"https://node", wizardUser, "bad", 401},
			{"https://node", "guest", "admin-secret", 401},
			{"http://node", wizardUser, "admin-secret", 503},
		} {
			r := httptest.NewRequest("GET", tc.base+path, nil)
			if tc.user != "" {
				r.SetBasicAuth(tc.user, tc.pass)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != tc.status || (w.Code == 401 && !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ")) {
				t.Errorf("%s%s %q: got %d, want %d", tc.base, path, tc.user, w.Code, tc.status)
			}
		}
	}
	t.Setenv("CREDENTIALS_DIRECTORY", t.TempDir())
	mux = wizardTestMux(never, assets)
	for _, path := range paths {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "https://node"+path, nil)
		r.SetBasicAuth(wizardUser, "")
		mux.ServeHTTP(w, r)
		if w.Code != 503 {
			t.Errorf("%s missing credential: %d", path, w.Code)
		}
	}
}

// The built-in HTML wizard form at / is gone (#19): / sends the browser to
// the admin app and accepts no writes.
func TestWizardRootRedirectsToAdmin(t *testing.T) {
	wizardSetup(t)
	mux := wizardTestMux(func(context.Context, string, []byte) ([]byte, error) {
		t.Fatal("/ called the helper")
		return nil, nil
	}, t.TempDir())
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, wizardRequest(method, "/?action=rollback", nil, "", nil))
		if w.Code != 302 || w.Header().Get("Location") != "/manage/" || len(w.Result().Cookies()) != 0 {
			t.Fatalf("%s /: %d %q", method, w.Code, w.Header().Get("Location"))
		}
	}
	cookie := &http.Cookie{Name: wizardCookie, Value: strings.Repeat("ab", 32)}
	form := url.Values{"csrf": {cookie.Value}, "action": {"rollback"}}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, wizardRequest("POST", "/", form, "https://node", cookie))
	if w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST /: %d", w.Code)
	}
}

func wizardRequest(method, path string, form url.Values, origin string, cookie *http.Cookie) *http.Request {
	r := httptest.NewRequest(method, "https://node"+path, strings.NewReader(form.Encode()))
	r.SetBasicAuth(wizardUser, "admin-secret")
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	return r
}

func stationRequest(body, origin string, cookie *http.Cookie, token string) *http.Request {
	r := httptest.NewRequest("POST", "https://node/manage/api/config", strings.NewReader(body))
	r.SetBasicAuth(wizardUser, "admin-secret")
	r.Header.Set("Content-Type", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if token != "" {
		r.Header.Set("X-GoSpot-CSRF", token)
	}
	return r
}

func TestWizardConfigAPI(t *testing.T) {
	wizardSetup(t)
	var ops []string
	var data []byte
	fail := false
	mux := wizardTestMux(func(_ context.Context, op string, input []byte) ([]byte, error) {
		ops, data = append(ops, op), input
		if fail {
			return input, errors.New("network-secret")
		}
		return []byte(`{"callsign":"R1ABC","radio_id":1234567,"frequency":433500000,"uart":"/dev/ttyAMA0","claim":1234567,"master":"node.local","port":62031,"password":"network-secret","private":{"key":"private-key"}}`), nil
	}, filepath.Join(t.TempDir(), "absent"))
	do := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	w := do(wizardRequest("GET", "/manage/api/config?action=apply", nil, "", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("unexpected config response", w.Code, w.Header())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != wizardCookie || cookies[0].Path != "/" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || len(cookies[0].Value) != 64 {
		t.Fatal("missing protected API cookie")
	}
	cookie := cookies[0]
	want := map[string]any{
		"csrf": cookie.Value,
		"config": map[string]any{
			"callsign": "R1ABC", "radio_id": float64(1234567), "frequency": float64(433500000),
			"uart": "/dev/ttyAMA0", "claim": float64(1234567), "master": "node.local", "port": float64(62031),
		},
	}
	var got map[string]any
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("JSON must contain only the public config and matching CSRF token")
	}
	if w = do(wizardRequest("GET", "/manage/api/config", nil, "", cookie)); w.Code != 200 || len(w.Result().Cookies()) != 0 || !strings.Contains(w.Body.String(), cookie.Value) {
		t.Fatal("config read did not reuse the existing token")
	}
	if w = do(wizardRequest("GET", "/manage/api/config", nil, "", nil)); w.Code != 200 || strings.Contains(w.Body.String(), cookie.Value) {
		t.Fatal("independent request did not get a fresh token")
	}
	apply := `{"action":"apply","callsign":"R1ABC","radio_id":1234567,"frequency":433500000,"uart":"/dev/ttyAMA0","claim":1234567,"master":"node.local","port":62031,"password":""}`
	rollback := `{"action":"rollback"}`
	token := cookie.Value
	reads := len(ops)
	for _, tc := range []struct {
		name, body, origin string
		cookie             bool
		token              string
		code               int
	}{
		{"cross-origin", rollback, "https://other", true, token, 403},
		{"no origin", rollback, "", true, token, 403},
		{"no cookie", rollback, "https://node", false, token, 403},
		{"no header", rollback, "https://node", true, "", 403},
		{"wrong header", rollback, "https://node", true, strings.Repeat("0", 64), 403},
		{"too large", `{"action":"rollback","x":"` + strings.Repeat("a", 8192) + `"}`, "https://node", true, token, 413},
		{"not JSON", "action=rollback", "https://node", true, token, 400},
		{"unknown action", `{"action":"read"}`, "https://node", true, token, 400},
		{"rollback with values", `{"action":"rollback","callsign":"R1ABC"}`, "https://node", true, token, 400},
		{"missing password", strings.Replace(apply, `,"password":""`, "", 1), "https://node", true, token, 400},
		{"extra field", strings.Replace(apply, `"password":""`, `"password":"","private":1`, 1), "https://node", true, token, 400},
		{"empty callsign", strings.Replace(apply, `"R1ABC"`, `""`, 1), "https://node", true, token, 400},
		{"newline", strings.Replace(apply, `"node.local"`, `"node.local\nX=1"`, 1), "https://node", true, token, 400},
		{"zero id", strings.Replace(apply, `1234567,"freq`, `0,"freq`, 1), "https://node", true, token, 400},
		{"port range", strings.Replace(apply, `62031`, `70000`, 1), "https://node", true, token, 400},
		{"string number", strings.Replace(apply, `433500000`, `"433500000"`, 1), "https://node", true, token, 400},
		{"fraction", strings.Replace(apply, `433500000`, `433500000.5`, 1), "https://node", true, token, 400},
	} {
		var c *http.Cookie
		if tc.cookie {
			c = cookie
		}
		if w = do(stationRequest(tc.body, tc.origin, c, tc.token)); w.Code != tc.code || len(ops) != reads {
			t.Errorf("%s: status %d (want %d), helper calls %v", tc.name, w.Code, tc.code, ops[reads:])
		}
	}
	form := stationRequest("csrf="+token+"&action=rollback", "https://node", cookie, token)
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w = do(form); w.Code != 415 || len(ops) != reads {
		t.Fatalf("form-encoded POST: %d", w.Code)
	}
	if w = do(stationRequest(rollback, "https://node", cookie, token)); w.Code != 204 || ops[len(ops)-1] != "rollback" || string(data) != "{}" {
		t.Fatalf("rollback: %d %v %s", w.Code, ops, data)
	}
	w = do(stationRequest(apply, "https://node", cookie, token))
	var m map[string]any
	if w.Code != 204 || ops[len(ops)-1] != "apply" || json.Unmarshal(data, &m) != nil || len(m) != 8 || m["password"] != "" || m["callsign"] != "R1ABC" ||
		m["frequency"] != float64(433500000) || m["port"] != float64(62031) || m["radio_id"] != float64(1234567) || m["claim"] != float64(1234567) {
		t.Fatalf("apply JSON does not match helper contract: %d %s", w.Code, data)
	}
	fail = true
	if w = do(stationRequest(strings.Replace(apply, `"password":""`, `"password":"network-secret"`, 1), "https://node", cookie, token)); w.Code != 502 || strings.Contains(w.Body.String(), "secret") {
		t.Fatal("unsafe helper error response")
	}
	for _, path := range []string{"/manage/", "/manage/index.html", "/manage/assets/app.js"} {
		if w = do(wizardRequest("POST", path, url.Values{"action": {"rollback"}}, "https://node", cookie)); w.Code != 405 {
			t.Fatalf("POST %s: %d", path, w.Code)
		}
	}
	if w = do(wizardRequest("PUT", "/manage/api/config", nil, "", cookie)); w.Code != 405 || w.Header().Get("Allow") != "GET, POST" {
		t.Fatalf("PUT: %d", w.Code)
	}
}

func TestWizardConfigReadFailure(t *testing.T) {
	wizardSetup(t)
	for _, err := range []error{nil, errors.New("helper-secret")} {
		mux := wizardTestMux(func(context.Context, string, []byte) ([]byte, error) {
			return []byte("malformed config-secret"), err
		}, t.TempDir())
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, wizardRequest("GET", "/manage/api/config", nil, "", nil))
		if w.Code != 502 || strings.Contains(w.Body.String(), "secret") || len(w.Result().Cookies()) != 0 {
			t.Fatal("unsafe config read error")
		}
	}
}

func TestWizardNativeAssets(t *testing.T) {
	wizardSetup(t)
	root := t.TempDir()
	dir := filepath.Join(root, "ui")
	bundles := filepath.Join(dir, "assets")
	mux := wizardTestMux(func(context.Context, string, []byte) ([]byte, error) {
		t.Fatal("static route called helper")
		return nil, nil
	}, dir)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, wizardRequest("GET", path, nil, "", nil))
		return w
	}
	if w := get("/manage/"); w.Code != 404 {
		t.Fatalf("missing UI: %d", w.Code)
	}
	if err := os.MkdirAll(bundles, 0700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		filepath.Join(dir, "index.html"):          "<title>Native settings</title>",
		filepath.Join(bundles, "index-Ab_c1.js"):  "export default 42",
		filepath.Join(bundles, "index-Ab_c1.css"): "body{color:blue}",
		filepath.Join(bundles, "index.js.map"):    "secret",
		filepath.Join(dir, "other.html"):          "secret",
		filepath.Join(root, "outside.js"):         "secret",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "outside.js"), filepath.Join(bundles, "link.js")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, mime, content string }{
		{"/manage/?action=rollback", "text/html", "<title>Native settings</title>"},
		{"/manage/index.html", "text/html", "<title>Native settings</title>"},
		{"/manage/assets/index-Ab_c1.js", "text/javascript", "export default 42"},
		{"/manage/assets/index-Ab_c1.css", "text/css", "body{color:blue}"},
	} {
		w := get(tc.path)
		if w.Code != 200 || w.Body.String() != tc.content || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.mime) || len(w.Result().Cookies()) != 0 {
			t.Fatalf("unexpected asset response for %s: %d", tc.path, w.Code)
		}
	}
	for _, path := range []string{
		"/manage/assets", "/manage/assets/", "/manage/assets/index.js.map", "/manage/other.html",
		"/manage/assets/link.js", "/manage/assets/%2e%2e/outside.js", "/manage/assets/%2e%2e%2foutside.js",
		"/manage/assets%2Findex-Ab_c1.js", "/manage/api/config/", "/manage/assets/.hidden.js",
	} {
		w := get(path)
		if w.Code != 404 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), dir) {
			t.Errorf("unsafe asset response for %s: %d", path, w.Code)
		}
	}
	if err := os.Rename(bundles, filepath.Join(root, "saved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, bundles); err != nil {
		t.Fatal(err)
	}
	if w := get("/manage/assets/outside.js"); w.Code != 404 {
		t.Fatal("followed symlinked asset directory")
	}
}

// The classic markup colours table cells with style attributes; a CSP without
// 'unsafe-inline' styles silently drops every status colour on the admin pages.
func TestAdminAssetCSPAllowsClassicStyles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	serveWizardAsset(w, httptest.NewRequest("GET", "https://node/manage/", nil), dir)
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || !strings.Contains(csp, "style-src 'self' 'unsafe-inline'") || !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "img-src 'self'") {
		t.Fatalf("%d %q", w.Code, csp)
	}
}
