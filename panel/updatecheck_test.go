package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDebVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.12.8-1", "0.12.8-1", 0},
		{"0.12.9-1", "0.12.8-1", 1},
		{"0.12.8-1+ci.46", "0.12.8-1", 1}, // a CI build is newer than the release it follows
		{"0.12.8-1", "0.12.8-1+ci.46", -1},
		{"0.12.8-1+ci.46", "0.12.8-1+ci.44", 1},
		{"0.12.8-1+ci.100", "0.12.8-1+ci.99", 1},
		{"0.12.9-1+ci.50", "0.12.8-1+ci.46", 1},
		{"0.12.8-1+ci.44+trixie", "0.12.8-1+ci.44+trixie", 0},
		{"0.12.8-1+ci.45+trixie", "0.12.8-1+ci.44+trixie", 1},
		{"0.12.10-1", "0.12.9-1", 1},
		{"1:0.1-1", "0.12.9-1", 1}, // epoch wins
		{"0.12.9~rc1-1", "0.12.9-1", -1},
		{"0.12.9-1", "0.12.9-1~bpo", 1},
		{"1.0a-1", "1.0-1", 1},
		{"1.0-1", "1.0+x-1", -1},
		{"1.0", "1.0-0", 0},
		{"1.01-1", "1.1-1", 0},
	}
	for _, c := range cases {
		if got := debVersionCompare(c.a, c.b); got != c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := debVersionCompare(c.b, c.a); got != -c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

func TestNewestVersions(t *testing.T) {
	index := []byte("Package: gospot\nVersion: 0.12.8-1+ci.44\nArchitecture: armhf\n\n" +
		"Package: gospot\nVersion: 0.12.9-1+ci.50\nArchitecture: armhf\nDescription: x\n continued\n\n" +
		"Package: gospot\nVersion: 0.13.0-1\nArchitecture: arm64\n\n" +
		"Package: gospot-radio\nVersion: 0.12.9-1+ci.50+trixie\nArchitecture: armhf\n\n" +
		"Package: other\nVersion: 9.9\nArchitecture: armhf\n\n" +
		"Package: gospot-radio\nVersion: bad version\nArchitecture: armhf\n")
	got := newestVersions(index, "armhf")
	if len(got) != 2 || got["gospot"] != "0.12.9-1+ci.50" || got["gospot-radio"] != "0.12.9-1+ci.50+trixie" {
		t.Fatalf("newest = %v", got)
	}
}

func TestUpdateNotice(t *testing.T) {
	inst := map[string]string{"gospot": "0.12.8-1+ci.46", "gospot-radio": "0.12.8-1+ci.46"}
	if d := updateNotice(inst, map[string]string{"gospot": "0.12.8-1+ci.44", "gospot-radio": "0.12.8-1+ci.44"}); d == nil || d.Version != "" || d.Packages[0].Newer {
		t.Fatalf("an older repository must not announce an update: %+v", d)
	}
	d := updateNotice(inst, map[string]string{"gospot": "0.12.8-1+ci.46", "gospot-radio": "0.12.9-1"})
	if d == nil || d.Version != "0.12.9-1" || d.Packages[0].Newer || !d.Packages[1].Newer {
		t.Fatalf("radio update = %+v", d)
	}
	d = updateNotice(inst, map[string]string{"gospot": "0.13.0-1", "gospot-radio": "0.12.9-1"})
	if d.Version != "0.13.0-1" {
		t.Fatalf("gospot comes first: %+v", d)
	}
	if updateNotice(inst, nil) != nil || updateNotice(nil, map[string]string{"gospot": "1"}) != nil {
		t.Fatal("no result without both sides")
	}
}

func TestParseUpdateSettings(t *testing.T) {
	base := settings{"UPDATE_CHECK_ENABLE": "1", "APT_REPO_URL": "https://example.invalid/repo",
		"APT_SOURCE_FILE": "/etc/apt/sources.list.d/gospot.sources", "DPKG_STATUS_FILE": "/var/lib/dpkg/status",
		"GPGV_BIN": "/usr/bin/gpgv", "UPDATE_CHECK_INTERVAL": "21600", "UPDATE_CHECK_TIMEOUT": "10"}
	parse := func(s settings) (updateSettings, []string) {
		var errs []string
		path := func(k string) string {
			v, err := s.abs(k)
			if err != nil {
				errs = append(errs, err.Error())
			}
			return v
		}
		seconds := func(k string, lo, hi int) time.Duration {
			v, err := s.seconds(k, lo, hi)
			if err != nil {
				errs = append(errs, err.Error())
			}
			return v
		}
		u, more := parseUpdateSettings(s, path, seconds)
		return u, append(errs, more...)
	}
	u, errs := parse(base)
	if len(errs) > 0 || !u.enable || u.interval != 6*time.Hour || u.timeout != 10*time.Second {
		t.Fatalf("base: %+v %v", u, errs)
	}
	with := func(k, v string) settings {
		c := settings{}
		for a, b := range base {
			c[a] = b
		}
		c[k] = v
		return c
	}
	if u, errs := parse(with("APT_REPO_URL", "")); len(errs) > 0 || u.enable {
		t.Fatalf("an empty APT_REPO_URL turns the check off: %+v %v", u, errs)
	}
	if u, _ := parse(with("UPDATE_CHECK_ENABLE", "0")); u.enable {
		t.Fatal("UPDATE_CHECK_ENABLE=0")
	}
	for k, v := range map[string]string{"UPDATE_CHECK_ENABLE": "yes", "APT_REPO_URL": "ftp://x/repo", "UPDATE_CHECK_INTERVAL": "5",
		"UPDATE_CHECK_TIMEOUT": "0", "GPGV_BIN": "gpgv"} {
		if _, errs := parse(with(k, v)); len(errs) == 0 {
			t.Errorf("%s=%s accepted", k, v)
		}
	}
	if _, errs := parse(with("APT_REPO_URL", "https://example.invalid/repo/")); len(errs) == 0 {
		t.Error("trailing slash accepted")
	}
}

// updateFixture is a repository served by httptest, a deb822 source and a
// dpkg status file; gpgv is replaced by a copy (the signature itself is
// covered by the real-write stand with a real key).
type updateFixture struct {
	srv      *httptest.Server
	dir      string
	packages string
	release  string // overrides the generated Release text when set
	hits     atomic.Int32
	sigFail  bool
}

func newUpdateFixture(t *testing.T) *updateFixture {
	f := &updateFixture{dir: t.TempDir(),
		packages: "Package: gospot\nVersion: 0.12.9-1+ci.50\nArchitecture: armhf\n\nPackage: gospot-radio\nVersion: 0.12.9-1+ci.50\nArchitecture: armhf\n"}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if r.Header.Get("User-Agent") != "GoSpot-update-check" {
			http.Error(w, "agent", 400)
			return
		}
		switch r.URL.Path {
		case "/repo/dists/bookworm/InRelease":
			rel := f.release
			if rel == "" {
				sum := sha256.Sum256([]byte(f.packages))
				rel = fmt.Sprintf("Origin: GoSpot\nCodename: bookworm\nSHA256:\n %s %d main/binary-armhf/Packages\n", hex.EncodeToString(sum[:]), len(f.packages))
			}
			fmt.Fprint(w, rel)
		case "/repo/dists/bookworm/main/binary-armhf/Packages":
			fmt.Fprint(w, f.packages)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	f.writeSource(f.srv.URL + "/repo")
	f.writeStatus("0.12.8-1+ci.46", "0.12.8-1+ci.46")
	return f
}

func (f *updateFixture) writeSource(uri string) {
	src := "# GoSpot apt repository\nTypes: deb\nURIs: " + uri + "\nSuites: bookworm\nComponents: main\nSigned-By: /usr/share/keyrings/gospot.gpg\n"
	_ = os.WriteFile(filepath.Join(f.dir, "gospot.sources"), []byte(src), 0o644)
}

func (f *updateFixture) writeStatus(panel, radio string) {
	st := "Package: bash\nStatus: install ok installed\nVersion: 5.2\nArchitecture: armhf\n\n" +
		"Package: gospot\nStatus: install ok installed\nArchitecture: armhf\nVersion: " + panel + "\n\n" +
		"Package: gospot-radio\nStatus: install ok installed\nArchitecture: armhf\nVersion: " + radio + "\n"
	p := filepath.Join(f.dir, "status")
	_ = os.WriteFile(p, []byte(st), 0o644)
	later := time.Now().Add(time.Duration(len(panel)+len(radio)) * time.Second)
	_ = os.Chtimes(p, later, later)
}

func (f *updateFixture) checker() *updateChecker {
	u := newUpdateChecker(updateSettings{enable: true, repoURL: f.srv.URL + "/repo", sourceFile: filepath.Join(f.dir, "gospot.sources"),
		statusFile: filepath.Join(f.dir, "status"), gpgv: "/usr/bin/gpgv", interval: time.Hour, timeout: 5 * time.Second})
	u.run = func(_ context.Context, name string, args ...string) error {
		if f.sigFail {
			return errors.New("exit status 1 (gpgv: BAD signature)")
		}
		var out, in string
		for i, a := range args {
			if a == "--output" {
				out = args[i+1]
			}
		}
		in = args[len(args)-1]
		b, err := os.ReadFile(in)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o600)
	}
	return u
}

// settle runs notice and waits for the background check it starts.
func settle(t *testing.T, u *updateChecker, now time.Time) *dashUpdate {
	t.Helper()
	u.notice(now)
	for i := 0; i < 200; i++ {
		u.mu.Lock()
		running := u.running
		u.mu.Unlock()
		if !running {
			return u.notice(now)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("check did not finish")
	return nil
}

func TestUpdateCheckAnnouncesNewerPackages(t *testing.T) {
	f := newUpdateFixture(t)
	u := f.checker()
	now := time.Now()
	d := settle(t, u, now)
	if d == nil || d.Version != "0.12.9-1+ci.50" || len(d.Packages) != 2 || !d.Packages[0].Newer || d.Packages[0].Installed != "0.12.8-1+ci.46" {
		t.Fatalf("notice = %+v", d)
	}
	hits := f.hits.Load()
	// Fresh cache: more page loads within the interval fetch nothing.
	for i := 0; i < 5; i++ {
		u.notice(now.Add(time.Duration(i) * time.Minute))
	}
	if f.hits.Load() != hits {
		t.Fatalf("a fresh result was fetched again (%d -> %d)", hits, f.hits.Load())
	}
	// The upgrade is seen from the dpkg status alone.
	f.writeStatus("0.12.9-1+ci.50", "0.12.9-1+ci.50")
	if d := u.notice(now.Add(time.Minute)); d == nil || d.Version != "" {
		t.Fatalf("after the upgrade: %+v", d)
	}
	// Stale cache: the next page load checks again.
	f.packages = strings.ReplaceAll(f.packages, "0.12.9-1+ci.50", "0.13.0-1")
	if d := settle(t, u, now.Add(2*time.Hour)); d == nil || d.Version != "0.13.0-1" {
		t.Fatalf("stale refresh: %+v", d)
	}
}

func TestUpdateCheckOptOutAndFailures(t *testing.T) {
	t.Run("up to date", func(t *testing.T) {
		f := newUpdateFixture(t)
		f.writeStatus("0.12.9-1+ci.50", "0.12.9-1+ci.50")
		if d := settle(t, f.checker(), time.Now()); d == nil || d.Version != "" {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("no source file", func(t *testing.T) {
		f := newUpdateFixture(t)
		_ = os.Remove(filepath.Join(f.dir, "gospot.sources"))
		if d := settle(t, f.checker(), time.Now()); d != nil || f.hits.Load() != 0 {
			t.Fatalf("%+v, %d requests", d, f.hits.Load())
		}
	})
	t.Run("source elsewhere", func(t *testing.T) {
		f := newUpdateFixture(t)
		f.writeSource("https://mirror.invalid/repo")
		if d := settle(t, f.checker(), time.Now()); d != nil || f.hits.Load() != 0 {
			t.Fatalf("%+v, %d requests", d, f.hits.Load())
		}
	})
	t.Run("disabled", func(t *testing.T) {
		f := newUpdateFixture(t)
		u := f.checker()
		u.cfg.enable = false
		if d := u.notice(time.Now()); d != nil || f.hits.Load() != 0 {
			t.Fatal("a disabled check ran")
		}
		var nilChecker *updateChecker
		if nilChecker.notice(time.Now()) != nil {
			t.Fatal("nil checker")
		}
	})
	t.Run("bad signature", func(t *testing.T) {
		f := newUpdateFixture(t)
		f.sigFail = true
		u := f.checker()
		if d := settle(t, u, time.Now()); d != nil || !strings.Contains(u.lastErr, "signature") {
			t.Fatalf("%+v %q", d, u.lastErr)
		}
	})
	t.Run("checksum mismatch", func(t *testing.T) {
		f := newUpdateFixture(t)
		f.release = "SHA256:\n " + strings.Repeat("0", 64) + " 10 main/binary-armhf/Packages\n"
		u := f.checker()
		if d := settle(t, u, time.Now()); d != nil || !strings.Contains(u.lastErr, "SHA256") {
			t.Fatalf("%+v %q", d, u.lastErr)
		}
	})
	t.Run("gospot mid-upgrade", func(t *testing.T) {
		// The postinst restarts the panel while dpkg still lists gospot as
		// half-configured; that read must not hold the check off for the
		// whole interval.
		f := newUpdateFixture(t)
		p := filepath.Join(f.dir, "status")
		b, _ := os.ReadFile(p)
		_ = os.WriteFile(p, []byte(strings.Replace(string(b), "Package: gospot\nStatus: install ok installed", "Package: gospot\nStatus: install ok half-configured", 1)), 0o644)
		u := f.checker()
		now := time.Now()
		if d := settle(t, u, now); d != nil || f.hits.Load() != 0 || u.lastErr != "" {
			t.Fatalf("%+v, %d requests, %q", d, f.hits.Load(), u.lastErr)
		}
		f.writeStatus("0.12.8-1+ci.46", "0.12.8-1+ci.46")
		if d := settle(t, u, now.Add(time.Minute)); d == nil || d.Version != "0.12.9-1+ci.50" {
			t.Fatalf("after dpkg finished: %+v", d)
		}
	})
	t.Run("server down then back", func(t *testing.T) {
		f := newUpdateFixture(t)
		u := f.checker()
		f.srv.Close()
		now := time.Now()
		if d := settle(t, u, now); d != nil || u.lastErr == "" {
			t.Fatalf("%+v %q", d, u.lastErr)
		}
		// The failure counts as an attempt: no retry before the interval.
		u.notice(now.Add(time.Minute))
		u.mu.Lock()
		running := u.running
		u.mu.Unlock()
		if running {
			t.Fatal("retried inside the interval")
		}
	})
}

func TestDeb822Fields(t *testing.T) {
	f := deb822Fields("# c\n\nTypes: deb\nURIs: https://a/repo/\nSuites: trixie\nSigned-By: /k.gpg\n\nTypes: deb-src\n")
	if f["URIs"] != "https://a/repo/" || f["Suites"] != "trixie" || f["Types"] != "deb" {
		t.Fatalf("%v", f)
	}
}
