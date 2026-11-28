package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// Quick Setup (WIZ-01, the admin page #setup): the read-only routes the
// wizard needs besides the Configuration API it writes through. Nothing here
// writes a file or starts a service: every change goes through
// /manage/api/configure (and /manage/api/wifi, /manage/api/profiles) like the
// pages that own those settings.
//
//   - GET /manage/api/setup: whether the board is set up (the admin page opens
//     the wizard while it is not) and whether the admin password is still the
//     factory one (the wizard then requires a new one).
//   - GET /manage/api/setup/modem: what MMDVMHost last reported about the
//     modem (firmware, TCXO), from the status panel; MMDVMHost is never started.
//   - GET /manage/api/setup/radioid?id=N: the name DMRIds.dat lists for a DMR ID.

// setupFactoryCallsigns are the Node Callsigns of the packaged default
// configurations (SETUP_FACTORY_CALLSIGNS): a board with one of them, or none,
// is not set up yet.
var setupFactoryCallsigns []string

var setupCallsignRe = regexp.MustCompile(`^[A-Z0-9]{1,7}$`)

func parseSetupSettings(s settings) ([]string, []string) {
	var out, errs []string
	for _, call := range strings.Split(s["SETUP_FACTORY_CALLSIGNS"], ",") {
		if !setupCallsignRe.MatchString(call) || slices.Contains(out, call) {
			errs = append(errs, "SETUP_FACTORY_CALLSIGNS must be a comma separated list of callsigns (A-Z, 0-9)")
			return nil, errs
		}
		out = append(out, call)
	}
	return out, nil
}

// adminPasswordChanged is set once this process has applied a new Remote
// Access Password; the HTTPS service restarts with it two seconds later and
// reads the new credential then.
var adminPasswordChanged atomic.Bool

// factoryAdminPassword is the classic Pi-Star login password the image and
// the package start with (configure_system.go refuses to set it).
const factoryAdminPassword = "raspberry"

type setupStatus struct {
	// Configured: the Node Callsign is set and not a factory one, and a
	// Radio/Modem Type is chosen.
	Configured bool `json:"configured"`
	// Reasons: why not, in wizard order: "callsign", "modem".
	Reasons  []string `json:"reasons"`
	Callsign string   `json:"callsign"`
	// Modem: [Modem] Hardware of the controller marker ("" when none).
	Modem string `json:"modem"`
	// Controller: mmdvmhost, dstarrepeater or "" (no marker yet).
	Controller string `json:"controller"`
	// FactoryPassword: the admin password is still the factory one.
	FactoryPassword bool `json:"factoryPassword"`
	// FactoryCallsigns: SETUP_FACTORY_CALLSIGNS, for the callsign check.
	FactoryCallsigns []string `json:"factoryCallsigns"`
	// ModemPorts: the serial port each Radio/Modem Type sets ([Modem] Port
	// and UARTPort of MMDVMHost), for the wizard's modem step.
	ModemPorts map[string]string `json:"modemPorts"`
	// Revision of the configuration files, for the next Configuration form
	// (the wizard's password form after its Apply), without re-reading the
	// page and its password fields.
	Revision string `json:"revision"`
}

func setupState(c *cfgContext, factoryPassword bool) setupStatus {
	st := setupStatus{Reasons: []string{}, Callsign: strings.ToUpper(strings.TrimSpace(ctlStoredCallsign(c))),
		Modem: ctlModemHardware(c), FactoryPassword: factoryPassword && !adminPasswordChanged.Load(),
		FactoryCallsigns: append([]string{}, setupFactoryCallsigns...), Revision: c.St.Revision, ModemPorts: map[string]string{}}
	for _, m := range ctlModems {
		if m.port != "" {
			st.ModemPorts[m.value] = m.port
		}
	}
	switch {
	case ctlHasMarker(c, "mmdvmhost"):
		st.Controller = "mmdvmhost"
	case ctlHasMarker(c, "dstarrepeater"):
		st.Controller = "dstarrepeater"
	}
	if st.Callsign == "" || slices.Contains(setupFactoryCallsigns, st.Callsign) {
		st.Reasons = append(st.Reasons, "callsign")
	}
	if st.Modem == "" {
		st.Reasons = append(st.Reasons, "modem")
	}
	st.Configured = len(st.Reasons) == 0
	return st
}

// setupModem is the "Check modem" answer: MMDVMHost's last word about the
// modem, read from the status panel (the same source as gospot doctor).
type setupModem struct {
	// Running: MMDVMHost runs; without it nothing is known about the modem.
	Running bool `json:"running"`
	// State: up, down, unknown (the status panel's modem signal).
	State  string `json:"state"`
	Detail string `json:"detail"`
	// Firmware and TCXO as the modem reported them at MMDVMHost's start.
	Firmware string `json:"firmware"`
	TCXO     string `json:"tcxo"`
	// Controller: the controller the dashboard reports (mmdvmhost, ...).
	Controller string `json:"controller"`
}

// setupPanel reads one JSON route of the status panel.
var setupPanel = func(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, panelURL()+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := dashboardClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("status panel %s: HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

func readSetupModem(ctx context.Context) (setupModem, error) {
	var st Status
	var d struct {
		Controller string
		Firmware   string
		TCXO       string
	}
	if err := setupPanel(ctx, "/api/status", &st); err != nil {
		return setupModem{}, err
	}
	if err := setupPanel(ctx, "/api/dashboard", &d); err != nil {
		return setupModem{}, err
	}
	m := setupModem{State: st.Modem.State, Detail: st.Modem.Detail, Firmware: d.Firmware, TCXO: d.TCXO, Controller: d.Controller}
	// modemSignal: "down" from the process table means MMDVMHost is not running.
	m.Running = !(st.Modem.State == "down" && strings.HasPrefix(st.Modem.Source, "process:"))
	if !m.Running {
		m.Detail = "MMDVMHost is not running."
	}
	return m, nil
}

// setupRadioID looks a DMR ID up in DMRIds.dat (GOSPOT_HOSTS_DIR), parsed
// once per file version in the background like the dashboard's names.
func setupRadioID(id string) (name string, ready bool) {
	path := filepath.Join(gospotHostsDir, userDBFile)
	db := operatorNames.get(path)
	if db == nil {
		operatorNames.wait()
		db = operatorNames.get(path)
	}
	if db == nil {
		return "", false
	}
	return db.name(id), true
}

var setupIDRe = regexp.MustCompile(`^[0-9]{1,10}$`)

func serveSetup(w http.ResponseWriter, r *http.Request, run configHelperFunc, factoryPassword bool) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Метод не поддерживается", 405)
		return
	}
	switch r.URL.EscapedPath() {
	case "/manage/api/setup":
		state, err := readConfigState(r.Context(), run)
		if err != nil {
			http.Error(w, "Не удалось прочитать конфигурацию", 502)
			return
		}
		writeJSON(w, 200, setupState(&cfgContext{St: state, Now: time.Now()}, factoryPassword))
	case "/manage/api/setup/modem":
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		m, err := readSetupModem(ctx)
		if err != nil {
			http.Error(w, "Status unavailable", 502)
			return
		}
		writeJSON(w, 200, m)
	case "/manage/api/setup/radioid":
		id := r.URL.Query().Get("id")
		if !setupIDRe.MatchString(id) || userID([]byte(id)) == 0 {
			http.Error(w, "Expected a DMR ID (digits)", 400)
			return
		}
		name, ready := setupRadioID(id)
		writeJSON(w, 200, map[string]any{"id": id, "name": name, "found": name != "", "ready": ready})
	default:
		http.NotFound(w, r)
	}
}
