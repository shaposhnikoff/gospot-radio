package main

// Update notice (issue: "show when a newer GoSpot package is out"). The
// status panel reads the signed index of the GoSpot apt repository the board
// already uses and compares it with the installed packages:
//
//   - Only with UPDATE_CHECK_ENABLE=1, a non-empty APT_REPO_URL and the source
//     file APT_SOURCE_FILE present (deleting it opts the board out of GoSpot
//     updates, OPERATION.md section 11) whose URIs is APT_REPO_URL. Suite,
//     component and keyring come from that source, the architecture from the
//     installed gospot package.
//   - InRelease is verified with GPGV_BIN against the source's Signed-By
//     keyring, and the Packages index must match its SHA256 line, as apt does.
//     No apt-get update, no root: it only reads what apt would read.
//   - At most one check per UPDATE_CHECK_INTERVAL, started by a dashboard
//     request (an open page) once the last attempt is that old; requests never
//     wait for it. A failed check is logged once per distinct error and shows
//     no notice.
//   - The installed versions come from DPKG_STATUS_FILE, re-read when it
//     changes, so an upgrade clears the notice without a new download.
//   - Requests carry a generic User-Agent and nothing about the board.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// updatePackages are the GoSpot packages the notice follows.
var updatePackages = []string{"gospot", "gospot-radio"}

type updateSettings struct {
	enable     bool
	repoURL    string // APT_REPO_URL without the trailing slash
	sourceFile string
	statusFile string
	gpgv       string
	interval   time.Duration
	timeout    time.Duration
}

// updateCheck is set by main for the status panel; nil elsewhere (tests,
// operator and management processes), which shows no notice.
var updateCheck *updateChecker

var updateCfg updateSettings

// dashUpdate is the result of the last successful check in /api/dashboard
// (absent before one, after a failure, or with the check off). Version is set
// only when a followed package is older than the repository: the pages show
// the notice then.
type dashUpdate struct {
	Version  string `json:",omitempty"` // the available version to show (gospot first)
	Packages []dashUpdatePackage
}

type dashUpdatePackage struct {
	Name      string
	Installed string
	Available string
	Newer     bool
}

type updateChecker struct {
	cfg    updateSettings
	client *http.Client
	run    func(ctx context.Context, name string, args ...string) error // gpgv, replaceable in tests

	mu        sync.Mutex
	available map[string]string // package -> newest version in the repository
	attempted time.Time
	running   bool
	lastErr   string

	instMod  time.Time
	instSize int64
	inst     map[string]string
	instArch string
}

func newUpdateChecker(cfg updateSettings) *updateChecker {
	return &updateChecker{cfg: cfg, client: &http.Client{Timeout: cfg.timeout}, run: runGpgv}
}

// notice returns the update notice for a dashboard built at now, starting a
// background check when the last attempt is older than the interval.
func (u *updateChecker) notice(now time.Time) *dashUpdate {
	if u == nil || !u.cfg.enable {
		return nil
	}
	inst, _ := u.installed()
	u.mu.Lock()
	if !u.running && (u.attempted.IsZero() || now.Sub(u.attempted) >= u.cfg.interval) {
		u.running, u.attempted = true, now
		go u.refresh()
	}
	avail := u.available
	u.mu.Unlock()
	return updateNotice(inst, avail)
}

// updateNotice compares installed with available versions; nil when no
// followed package is both installed and in the repository.
func updateNotice(inst, avail map[string]string) *dashUpdate {
	var d dashUpdate
	for _, name := range updatePackages {
		have, ok := inst[name]
		latest, found := avail[name]
		if !ok || !found {
			continue
		}
		newer := debVersionCompare(latest, have) > 0
		d.Packages = append(d.Packages, dashUpdatePackage{Name: name, Installed: have, Available: latest, Newer: newer})
		if newer && d.Version == "" {
			d.Version = latest
		}
	}
	if len(d.Packages) == 0 {
		return nil
	}
	return &d
}

func (u *updateChecker) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*u.cfg.timeout)
	defer cancel()
	avail, err := u.check(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.running = false
	if errors.Is(err, errUpdateNotReady) {
		// dpkg is mid-upgrade (the gospot postinst restarts this panel
		// before gospot is "install ok installed"): not an attempt, so
		// the next page load checks instead of waiting the interval.
		u.attempted = time.Time{}
		return
	}
	if err != nil {
		// The administrator removed the GoSpot source: nothing to report.
		if msg := err.Error(); msg != u.lastErr && !errors.Is(err, errUpdateOptOut) {
			log.Printf("update check: %s", msg)
		}
		u.lastErr, u.available = err.Error(), nil
		return
	}
	u.lastErr, u.available = "", avail
}

// aptSource is the part of the deb822 source the check needs.
type aptSource struct {
	uri, suite, component, keyring string
}

var errUpdateOptOut = errors.New("no GoSpot apt source")

// errUpdateNotReady: the dpkg status does not show gospot installed yet.
var errUpdateNotReady = errors.New("the installed gospot package has no architecture")

func (u *updateChecker) source() (aptSource, error) {
	b, err := os.ReadFile(u.cfg.sourceFile)
	if errors.Is(err, os.ErrNotExist) {
		return aptSource{}, errUpdateOptOut
	}
	if err != nil {
		return aptSource{}, err
	}
	f := deb822Fields(string(b))
	s := aptSource{uri: strings.TrimSuffix(firstField(f["URIs"]), "/"), suite: firstField(f["Suites"]),
		component: firstField(f["Components"]), keyring: strings.TrimSpace(f["Signed-By"])}
	switch {
	case s.uri != u.cfg.repoURL:
		return aptSource{}, fmt.Errorf("%s does not point at APT_REPO_URL; not checking", u.cfg.sourceFile)
	case !aptToken.MatchString(s.suite) || !aptToken.MatchString(s.component):
		return aptSource{}, fmt.Errorf("%s has no usable Suites/Components", u.cfg.sourceFile)
	case !filepath.IsAbs(s.keyring) || filepath.Clean(s.keyring) != s.keyring:
		return aptSource{}, fmt.Errorf("%s has no Signed-By keyring file", u.cfg.sourceFile)
	}
	return s, nil
}

var aptToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

func firstField(v string) string {
	if f := strings.Fields(v); len(f) > 0 {
		return f[0]
	}
	return ""
}

// deb822Fields reads the first stanza of a deb822 file (comments skipped,
// continuation lines joined).
func deb822Fields(text string) map[string]string {
	out := map[string]string{}
	last := ""
	started := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "#"):
		case strings.TrimSpace(line) == "":
			if started {
				return out
			}
		case line[0] == ' ' || line[0] == '\t':
			if last != "" {
				out[last] += "\n" + strings.TrimSpace(line)
			}
		default:
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			last, started = strings.TrimSpace(k), true
			out[last] = strings.TrimSpace(v)
		}
	}
	return out
}

func (u *updateChecker) check(ctx context.Context) (map[string]string, error) {
	src, err := u.source()
	if err != nil {
		return nil, err
	}
	_, arch := u.installed()
	if !aptToken.MatchString(arch) {
		return nil, errUpdateNotReady
	}
	base := src.uri + "/dists/" + url.PathEscape(src.suite) + "/"
	inRelease, err := u.fetch(ctx, base+"InRelease", 1<<20)
	if err != nil {
		return nil, err
	}
	signed, err := u.verify(ctx, src.keyring, inRelease)
	if err != nil {
		return nil, err
	}
	member := src.component + "/binary-" + arch + "/Packages"
	sum := releaseSHA256(signed, member)
	if sum == "" {
		return nil, fmt.Errorf("InRelease of %s lists no SHA256 for %s", src.suite, member)
	}
	packages, err := u.fetch(ctx, base+member, 8<<20)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(packages); hex.EncodeToString(got[:]) != sum {
		return nil, fmt.Errorf("%s does not match the SHA256 in InRelease", member)
	}
	return newestVersions(packages, arch), nil
}

func (u *updateChecker) fetch(ctx context.Context, target string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GoSpot-update-check")
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", target, errors.Unwrap(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: HTTP %d", target, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %v", target, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("fetch %s: larger than %d bytes", target, limit)
	}
	return b, nil
}

// verify checks the clearsigned InRelease with gpgv and returns only the
// signed text, as gpgv wrote it.
func (u *updateChecker) verify(ctx context.Context, keyring string, inRelease []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "gospot-update-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "InRelease"), filepath.Join(dir, "Release")
	if err := os.WriteFile(in, inRelease, 0o600); err != nil {
		return nil, err
	}
	if err := u.run(ctx, u.cfg.gpgv, "--homedir", dir, "--keyring", keyring, "--output", out, in); err != nil {
		return nil, fmt.Errorf("InRelease signature not verified with %s: %v", keyring, err)
	}
	return os.ReadFile(out)
}

func runGpgv(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		line := strings.TrimSpace(stderr.String())
		if i := strings.LastIndexByte(line, '\n'); i >= 0 {
			line = line[i+1:]
		}
		return fmt.Errorf("%v (%s)", err, line)
	}
	return nil
}

// releaseSHA256 is the SHA256 of member in a Release file.
func releaseSHA256(release []byte, member string) string {
	in := false
	for _, line := range strings.Split(string(release), "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, " ") {
			in = strings.HasPrefix(line, "SHA256:")
			continue
		}
		if f := strings.Fields(line); in && len(f) == 3 && f[2] == member && len(f[0]) == 64 {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// newestVersions is the newest version of each followed package for arch (or
// all) in a Packages index.
func newestVersions(index []byte, arch string) map[string]string {
	out := map[string]string{}
	for _, st := range debStanzas(index) {
		name, v := st["Package"], st["Version"]
		if !slices.Contains(updatePackages, name) || !validDebVersion(v) || (st["Architecture"] != arch && st["Architecture"] != "all") {
			continue
		}
		if cur, ok := out[name]; !ok || debVersionCompare(v, cur) > 0 {
			out[name] = v
		}
	}
	return out
}

func debStanzas(b []byte) []map[string]string {
	var out []map[string]string
	cur := map[string]string{}
	scan := bufio.NewScanner(bytes.NewReader(b))
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		line := scan.Text()
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				out = append(out, cur)
				cur = map[string]string{}
			}
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			cur[k] = strings.TrimSpace(v)
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// installed returns the installed versions of the followed packages and the
// architecture of gospot, from DPKG_STATUS_FILE (re-read only when it changes).
func (u *updateChecker) installed() (map[string]string, string) {
	st, err := os.Stat(u.cfg.statusFile)
	if err != nil {
		return nil, ""
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.inst != nil && st.ModTime().Equal(u.instMod) && st.Size() == u.instSize {
		return u.inst, u.instArch
	}
	b, err := os.ReadFile(u.cfg.statusFile)
	if err != nil {
		return nil, ""
	}
	inst, arch := map[string]string{}, ""
	for _, s := range debStanzas(b) {
		name := s["Package"]
		if !slices.Contains(updatePackages, name) || s["Status"] != "install ok installed" || !validDebVersion(s["Version"]) {
			continue
		}
		inst[name] = s["Version"]
		if name == "gospot" {
			arch = s["Architecture"]
		}
	}
	u.inst, u.instArch, u.instMod, u.instSize = inst, arch, st.ModTime(), st.Size()
	return inst, arch
}

var debVersionPattern = regexp.MustCompile(`^([0-9]+:)?[0-9][A-Za-z0-9.+~:-]*$`)

func validDebVersion(v string) bool { return len(v) <= 128 && debVersionPattern.MatchString(v) }

// debVersionCompare orders Debian versions as dpkg --compare-versions does:
// epoch, then upstream version, then Debian revision, each compared with
// dpkg's verrevcmp (~ sorts before everything, letters before other
// characters, digit runs numerically).
func debVersionCompare(a, b string) int {
	ea, ua, ra := splitDebVersion(a)
	eb, ub, rb := splitDebVersion(b)
	if ea != eb {
		if ea < eb {
			return -1
		}
		return 1
	}
	if c := verrevcmp(ua, ub); c != 0 {
		return c
	}
	return verrevcmp(ra, rb)
}

func splitDebVersion(v string) (int, string, string) {
	epoch := 0
	if e, rest, ok := strings.Cut(v, ":"); ok {
		if n, err := strconv.Atoi(e); err == nil {
			epoch, v = n, rest
		}
	}
	if i := strings.LastIndexByte(v, '-'); i >= 0 {
		return epoch, v[:i], v[i+1:]
	}
	return epoch, v, ""
}

func verOrder(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return 0
	case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
		return int(c)
	case c == '~':
		return -1
	case c == 0:
		return 0
	}
	return int(c) + 256
}

func verrevcmp(a, b string) int {
	at := func(s string, i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		firstDiff := 0
		for (i < len(a) && !isDigit(a[i])) || (j < len(b) && !isDigit(b[j])) {
			ac, bc := verOrder(at(a, i)), verOrder(at(b, j))
			if i < len(a) && isDigit(a[i]) {
				ac = 0
			}
			if j < len(b) && isDigit(b[j]) {
				bc = 0
			}
			if ac != bc {
				if ac < bc {
					return -1
				}
				return 1
			}
			i++
			j++
		}
		for i < len(a) && a[i] == '0' {
			i++
		}
		for j < len(b) && b[j] == '0' {
			j++
		}
		for i < len(a) && isDigit(a[i]) && j < len(b) && isDigit(b[j]) {
			if firstDiff == 0 {
				firstDiff = int(a[i]) - int(b[j])
			}
			i++
			j++
		}
		if i < len(a) && isDigit(a[i]) {
			return 1
		}
		if j < len(b) && isDigit(b[j]) {
			return -1
		}
		if firstDiff != 0 {
			if firstDiff < 0 {
				return -1
			}
			return 1
		}
	}
	return 0
}

// parseUpdateSettings reads the UPDATE_CHECK_* keys. The check is off when
// UPDATE_CHECK_ENABLE=0 or APT_REPO_URL is empty (no GoSpot repository).
func parseUpdateSettings(s settings, path func(string) string, seconds func(string, int, int) time.Duration) (updateSettings, []string) {
	var errs []string
	u := updateSettings{enable: s["UPDATE_CHECK_ENABLE"] == "1", repoURL: s["APT_REPO_URL"],
		sourceFile: path("APT_SOURCE_FILE"), statusFile: path("DPKG_STATUS_FILE"), gpgv: path("GPGV_BIN"),
		interval: seconds("UPDATE_CHECK_INTERVAL", 600, 604800), timeout: seconds("UPDATE_CHECK_TIMEOUT", 1, 60)}
	if v := s["UPDATE_CHECK_ENABLE"]; v != "0" && v != "1" {
		errs = append(errs, "UPDATE_CHECK_ENABLE must be 0 or 1")
	}
	if u.repoURL != "" {
		p, err := url.Parse(u.repoURL)
		if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" || p.User != nil ||
			p.RawQuery != "" || p.Fragment != "" || strings.HasSuffix(u.repoURL, "/") {
			errs = append(errs, "APT_REPO_URL must be empty or an http(s) URL without a trailing /")
		}
	} else {
		u.enable = false
	}
	return u, errs
}
