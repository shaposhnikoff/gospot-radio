package main

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// settingsPath is the installed copy of dashboard/gospot.conf, the
// single source of system paths (see AGENTS.md).
var settingsPath = "/etc/gospot/gospot.conf"

type settings map[string]string

var settingKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

func readSettings(path string) (settings, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s := settings{}
	scan := bufio.NewScanner(f)
	for n := 1; scan.Scan(); n++ {
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !settingKey.MatchString(k) || strings.ContainsAny(v, " \t\"'$`\\") {
			return nil, fmt.Errorf("%s:%d: expected KEY=value without quotes or spaces", path, n)
		}
		if _, dup := s[k]; dup {
			return nil, fmt.Errorf("%s:%d: duplicate %s", path, n, k)
		}
		s[k] = v
	}
	return s, scan.Err()
}

func (s settings) abs(key string) (string, error) {
	v := s[key]
	if v == "" || !filepath.IsAbs(v) || filepath.Clean(v) != v {
		return "", fmt.Errorf("%s must be a clean absolute path", key)
	}
	return v, nil
}

func (s settings) port(key string) (int, error) {
	n, err := strconv.Atoi(s[key])
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("%s must be a TCP port", key)
	}
	return n, nil
}

func (s settings) seconds(key string, low, high int) (time.Duration, error) {
	n, err := strconv.Atoi(s[key])
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("%s must be %d to %d seconds", key, low, high)
	}
	return time.Duration(n) * time.Second, nil
}

func (s settings) unit(key string) (string, error) {
	v := s[key]
	if !regexp.MustCompile(`^[A-Za-z0-9@_.-]+\.service$`).MatchString(v) {
		return "", fmt.Errorf("%s must be a systemd service name", key)
	}
	return v, nil
}

// Paths and ports taken from settings by applySettings.
var (
	modemUnit, masterUnit, watchdogUnit              string
	markerMMDVMHost, markerDStarRepeater             string
	hostnameFile                                     string
	gospotLogDir, radioLogSource, gospotReleaseFile  string
	gospotHostsDir                                   string
	gospotBinDir, gospotSbinDir                      string
	cfgPanelPort, cfgManagementPort, cfgOperatorPort int
	cfgPanelAddress                                  string
)

// applySettings validates every key the panel uses and installs the values.
func applySettings(s settings) error {
	var errs []string
	path := func(key string) string {
		v, err := s.abs(key)
		if err != nil {
			errs = append(errs, err.Error())
		}
		return v
	}
	unit := func(key string) string {
		v, err := s.unit(key)
		if err != nil {
			errs = append(errs, err.Error())
		}
		return v
	}
	seconds := func(key string, low, high int) time.Duration {
		v, err := s.seconds(key, low, high)
		if err != nil {
			errs = append(errs, err.Error())
		}
		return v
	}
	port := func(key string) int {
		v, err := s.port(key)
		if err != nil {
			errs = append(errs, err.Error())
		}
		return v
	}
	conf := map[*iniFile]string{
		mmdvmINI: "CONF_MMDVMHOST", dmrGWINI: "CONF_DMRGATEWAY", dapnetINI: "CONF_DAPNETGATEWAY",
		ircddbINI: "CONF_IRCDDBGATEWAY", dstarRptINI: "CONF_DSTARREPEATER",
		ysfGWINI: "CONF_YSFGATEWAY", p25GWINI: "CONF_P25GATEWAY", nxdnGWINI: "CONF_NXDNGATEWAY", m17GWINI: "CONF_M17GATEWAY",
		ysf2dmrINI: "CONF_YSF2DMR", ysf2nxdnINI: "CONF_YSF2NXDN", ysf2p25INI: "CONF_YSF2P25",
		dmr2ysfINI: "CONF_DMR2YSF", dmr2nxdnINI: "CONF_DMR2NXDN",
	}
	files := map[*iniFile]string{}
	for f, key := range conf {
		files[f] = path(key)
	}
	modem, master, watchdog := unit("UNIT_MMDVMHOST"), unit("UNIT_DMRGATEWAY"), unit("UNIT_GOSPOT_WATCHDOG")
	mm, ds, host := path("MARKER_MMDVMHOST"), path("MARKER_DSTARREPEATER"), path("HOSTNAME_FILE")
	lib, ui := path("DASHBOARD_LIB_DIR"), path("DASHBOARD_UI_DIR")
	path("DASHBOARD_BM_STATE_DIR") // the wizard unit's StateDirectory (scripts/build-deb)
	logDir, release, hosts := path("GOSPOT_LOG_DIR"), path("GOSPOT_RELEASE_FILE"), path("GOSPOT_HOSTS_DIR")
	cssFile := path("GOSPOT_CSS_FILE")
	keeperLog := path("GOSPOT_KEEPER_LOG")
	update := path("GOSPOT_UPDATE_LOG")
	path("MODEM_FLASH_LOG")
	jitter, jitterLimit := path("GOSPOT_JITTER_LOG"), seconds("JITTER_TIMEOUT", 1, 9999)
	calIdle := seconds("CALIBRATION_IDLE_TIMEOUT", 5, 3600)
	path("SHELLINABOX_DEFAULTS")
	path("GOSPOT_CLI") // the CLI wrapper (scripts/build-deb)
	path("WIZARD_CONFIG_DIR")
	bmKey := path("BM_API_KEY_FILE")
	tgifKey := path("TGIF_API_KEY_FILE")
	baseURL := func(key string, schemes ...string) string {
		v := s[key]
		u, err := url.Parse(v)
		if err != nil || !slices.Contains(schemes, u.Scheme) || u.Host == "" || u.User != nil ||
			u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/") {
			errs = append(errs, fmt.Sprintf("%s must be a %s URL ending with /", key, strings.Join(schemes, " or ")))
		}
		return v
	}
	tgifAPI, tgifSession := baseURL("TGIF_API_URL", "https"), baseURL("TGIF_SESSION_URL", "http", "https")
	bmAPI := baseURL("BM_API_URL", "https")
	hosePage, hoseSpotter := baseURL("HOSELINE_PAGE_URL", "https"), baseURL("HOSELINE_SPOTTER_URL", "wss")
	hoseMax, err := strconv.Atoi(s["HOSELINE_MAX_LISTENERS"])
	if err != nil || hoseMax < 1 || hoseMax > 32 {
		errs = append(errs, "HOSELINE_MAX_LISTENERS must be 1 to 32")
	}
	hoseGroups, err := talkgroupList(s["HOSELINE_TALKGROUPS"])
	if err != nil {
		errs = append(errs, "HOSELINE_TALKGROUPS "+err.Error())
	}
	binDir, sbinDir := path("GOSPOT_BIN_DIR"), path("GOSPOT_SBIN_DIR")
	sources, err := parseLogSources(s)
	if err != nil {
		errs = append(errs, err.Error())
	}
	source := s["RADIO_LOG_SOURCE"]
	if source != "files" && source != "journal" {
		errs = append(errs, "RADIO_LOG_SOURCE must be files or journal")
	}
	// The Wi-Fi page's helper reads these; refuse a file it would reject.
	if b := s["WIFI_BACKEND"]; b != "networkmanager" && b != "wpa_supplicant" {
		errs = append(errs, "WIFI_BACKEND must be networkmanager or wpa_supplicant")
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`).MatchString(s["WIFI_INTERFACE"]) {
		errs = append(errs, "WIFI_INTERFACE must be an interface name")
	}
	for _, key := range []string{"WPA_SUPPLICANT_CONF", "SYSFS_NET_DIR", "WPA_CTRL_DIR", "WIFI_REGDOM_CONF", "NMCLI_BIN", "WPA_CLI_BIN", "IP_BIN", "IW_BIN"} {
		path(key)
	}
	pp, mp, op := port("PANEL_PORT"), port("MANAGEMENT_PORT"), port("OPERATOR_PORT")
	panelAddr := s["PANEL_LISTEN_ADDRESS"]
	if net.ParseIP(panelAddr) == nil {
		errs = append(errs, "PANEL_LISTEN_ADDRESS must be an IP address (127.0.0.1, 0.0.0.0, :: or one of the board's)")
	}
	met := metricsSettings{enable: s["METRICS_ENABLE"] == "1", listen: s["METRICS_LISTEN"]}
	if v := s["METRICS_ENABLE"]; v != "0" && v != "1" {
		errs = append(errs, "METRICS_ENABLE must be 0 or 1")
	}
	if err := checkMetricsListen(met.listen, pp, mp, op); err != nil {
		errs = append(errs, err.Error())
	}
	if met.enable {
		// Only read with metrics on: the watchdog lists are otherwise its own.
		units, err := radioUnits(s)
		if err != nil {
			errs = append(errs, err.Error())
		}
		met.units = units
	}
	mon := monitorSettings{enable: s["MONITOR_ENABLE"] == "1", action: s["MONITOR_ACTION"],
		interval: seconds("MONITOR_INTERVAL", 2, 3600), grace: seconds("MONITOR_START_GRACE", 0, 3600),
		window: seconds("MONITOR_RESTART_WINDOW", 60, 86400), stateFile: path("MONITOR_STATE_FILE"),
		helper: filepath.Join(lib, "gospot-monitor"), units: processUnits(s)}
	if v := s["MONITOR_ENABLE"]; v != "0" && v != "1" {
		errs = append(errs, "MONITOR_ENABLE must be 0 or 1")
	}
	if mon.action != "restart" && mon.action != "notify" {
		errs = append(errs, "MONITOR_ACTION must be restart or notify")
	}
	if n, err := strconv.Atoi(s["MONITOR_FAIL_AFTER"]); err != nil || n < 1 || n > 100 {
		errs = append(errs, "MONITOR_FAIL_AFTER must be 1 to 100")
	} else {
		mon.failAfter = n
	}
	if n, err := strconv.Atoi(s["MONITOR_RESTART_LIMIT"]); err != nil || n < 0 || n > 100 {
		errs = append(errs, "MONITOR_RESTART_LIMIT must be 0 to 100")
	} else {
		mon.restartLimit = n
	}
	if v := s["MONITOR_MODES"]; v != "all" {
		for _, m := range strings.Split(v, ",") {
			if !slices.Contains(monitorModeNames(), m) || slices.Contains(mon.modes, m) {
				errs = append(errs, "MONITOR_MODES must be all or a list of "+strings.Join(monitorModeNames(), ","))
				break
			}
			mon.modes = append(mon.modes, m)
		}
	}
	upd, updErrs := parseUpdateSettings(s, path, seconds)
	errs = append(errs, updErrs...)
	prof, profErrs := parseProfileSettings(s)
	errs = append(errs, profErrs...)
	setupCalls, setupErrs := parseSetupSettings(s)
	errs = append(errs, setupErrs...)
	if len(errs) > 0 {
		return fmt.Errorf("invalid settings: %s", strings.Join(errs, "; "))
	}
	if err := setCfgSystemPaths(s); err != nil {
		return err
	}
	for f, p := range files {
		f.setPath(p)
	}
	modemUnit, masterUnit, watchdogUnit = modem, master, watchdog
	markerMMDVMHost, markerDStarRepeater, hostnameFile = mm, ds, host
	adminAssets, operatorAssets = ui, ui
	configHelper = filepath.Join(lib, "gospot-config")
	powerHelper, updateHelper, updateLog = filepath.Join(lib, "gospot-power"), filepath.Join(lib, "gospot-native-update"), update
	setConfigHelper(lib, s)
	setToolPaths(lib, s)
	setCalibrationPaths(lib, calIdle, jitter, jitterLimit)
	gospotLogDir, radioLogSource, gospotReleaseFile, gospotHostsDir = logDir, source, release, hosts
	gospotBinDir, gospotSbinDir = binDir, sbinDir
	logSources = sources
	bmKeyFile, bmAPIURL = bmKey, bmAPI
	tgifKeyFile, tgifAPIURL, tgifSessionURL = tgifKey, tgifAPI, tgifSession
	hoselinePageURL, hoselineSpotterURL, hoselineMaxListeners, hoselineTalkgroups = hosePage, hoseSpotter, hoseMax, hoseGroups
	gospotCSSFile = cssFile
	gospotKeeperLog = keeperLog
	cfgPanelPort, cfgManagementPort, cfgOperatorPort = pp, mp, op
	cfgPanelAddress = panelAddr
	monitorCfg = mon
	profileCfg = prof
	setupFactoryCallsigns = setupCalls
	metricsCfg = met
	updateCfg = upd
	return nil
}

// panelListenAddress is the status panel's listener: PANEL_LISTEN_ADDRESS
// (127.0.0.1 by default: the panel has no login) and PANEL_PORT. The
// metrics follow it with METRICS_LISTEN=panel.
func panelListenAddress() string {
	return net.JoinHostPort(cfgPanelAddress, strconv.Itoa(cfgPanelPort))
}

// panelURL is where the operator page and the management service reach the
// status panel on this board: its own address, or the loopback when it
// listens on every interface.
func panelURL() string {
	host := cfgPanelAddress
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
		if ip.To4() == nil {
			host = "::1"
		}
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(cfgPanelPort))
}

// checkMetricsListen accepts "panel" (the status panel's own listener) or an
// [IP]:port that no other GoSpot listener uses.
func checkMetricsListen(v string, ports ...int) error {
	if v == "panel" {
		return nil
	}
	bad := fmt.Errorf("METRICS_LISTEN must be panel or [IP]:port on a port other than PANEL_PORT, MANAGEMENT_PORT and OPERATOR_PORT")
	host, p, err := net.SplitHostPort(v)
	n, perr := strconv.Atoi(p)
	if err != nil || perr != nil || n < 1 || n > 65535 || slices.Contains(ports, n) || (host != "" && net.ParseIP(host) == nil) {
		return bad
	}
	return nil
}

// radioUnits lists the systemd units of WATCHDOG_*_PROCESSES ("comm:unit"
// pairs), each once, for gospot_unit_active and gospot_unit_restarts_total.
func radioUnits(s settings) ([]string, error) {
	unitName := regexp.MustCompile(`^[A-Za-z0-9@_.-]+\.service$`)
	var units []string
	for _, key := range []string{"WATCHDOG_MMDVMHOST_PROCESSES", "WATCHDOG_DSTARREPEATER_PROCESSES", "WATCHDOG_COMMON_PROCESSES"} {
		if s[key] == "" {
			continue
		}
		for _, pair := range strings.Split(s[key], ",") {
			comm, unit, ok := strings.Cut(pair, ":")
			if !ok || comm == "" || !unitName.MatchString(unit) {
				return nil, fmt.Errorf("%s must list comm:unit.service pairs (METRICS_ENABLE=1 reads the radio units from it)", key)
			}
			if !slices.Contains(units, unit) {
				units = append(units, unit)
			}
		}
	}
	return units, nil
}

// processUnits maps each process of WATCHDOG_*_PROCESSES to its unit (the
// first pair for a process wins, as in the gospot-monitor helper); malformed
// pairs are skipped (radioUnits reports them when metrics are on).
func processUnits(s settings) map[string]string {
	unitName := regexp.MustCompile(`^[A-Za-z0-9@_.-]+\.service$`)
	out := map[string]string{}
	for _, key := range []string{"WATCHDOG_MMDVMHOST_PROCESSES", "WATCHDOG_COMMON_PROCESSES", "WATCHDOG_DSTARREPEATER_PROCESSES"} {
		for _, pair := range strings.Split(s[key], ",") {
			comm, unit, ok := strings.Cut(pair, ":")
			if _, seen := out[comm]; ok && comm != "" && unitName.MatchString(unit) && !seen {
				out[comm] = unit
			}
		}
	}
	return out
}

// talkgroupList parses a comma separated list of BrandMeister talkgroups.
func talkgroupList(v string) ([]int, error) {
	parts := strings.Split(v, ",")
	if v == "" || len(parts) > 64 {
		return nil, fmt.Errorf("must list 1 to 64 talkgroups")
	}
	var out []int
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || !hoselineTGPattern.MatchString(p) || n < hoselineMinTG || n > hoselineMaxTG {
			return nil, fmt.Errorf("must be comma separated talkgroups %d to %d", hoselineMinTG, hoselineMaxTG)
		}
		out = append(out, n)
	}
	return out, nil
}

func loadSettings(path string) error {
	s, err := readSettings(path)
	if err != nil {
		return err
	}
	return applySettings(s)
}
