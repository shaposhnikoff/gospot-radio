package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The repository copy is the shipped default; every test runs against it.
const shippedSettings = "../dashboard/gospot.conf"

func TestMain(m *testing.M) {
	if err := loadSettings(shippedSettings); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestShippedSettings(t *testing.T) {
	s, err := readSettings(shippedSettings)
	if err != nil {
		t.Fatal(err)
	}
	if mmdvmINI.location() != "/etc/mmdvmhost" || modemUnit != "mmdvmhost.service" || configHelper != "/usr/lib/gospot/gospot-config" {
		t.Fatalf("unexpected defaults: %s %s %s", mmdvmINI.location(), modemUnit, configHelper)
	}
	for k, v := range s {
		if strings.HasPrefix(k, "CONF_") && !filepath.IsAbs(v) {
			t.Errorf("%s is not absolute", k)
		}
	}
}

func TestSettingsRejectUnsafeValues(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"quoted":    "CONF_MMDVMHOST=\"/etc/mmdvmhost\"\n",
		"spaces":    "CONF_MMDVMHOST=/etc/mmdvm host\n",
		"expansion": "CONF_MMDVMHOST=$HOME/x\n",
		"duplicate": "A=1\nA=2\n",
		"lowercase": "conf=/x\n",
	} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(body), 0o600)
		if _, err := readSettings(p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	s, _ := readSettings(shippedSettings)
	s["CONF_MMDVMHOST"] = "etc/mmdvmhost"
	s["OPERATOR_PORT"] = "70000"
	err := applySettings(s)
	if err == nil || !strings.Contains(err.Error(), "CONF_MMDVMHOST") || !strings.Contains(err.Error(), "OPERATOR_PORT") {
		t.Fatalf("relative path / bad port accepted: %v", err)
	}
	if mmdvmINI.location() != "/etc/mmdvmhost" {
		t.Fatal("a rejected settings file must not change the active paths")
	}
}

func TestBMAPIURLSetting(t *testing.T) {
	if bmAPIURL != "https://api.brandmeister.network/v2/" || newBMManager(nil).base != bmAPIURL {
		t.Fatalf("BM_API_URL default: %q", bmAPIURL)
	}
	for _, bad := range []string{"http://api.brandmeister.network/v2/", "https://api.brandmeister.network/v2", "https://user@api.brandmeister.network/v2/",
		"https://api.brandmeister.network/v2/?x=1", "", "api.brandmeister.network/v2/"} {
		s, _ := readSettings(shippedSettings)
		s["BM_API_URL"] = bad
		if err := applySettings(s); err == nil || !strings.Contains(err.Error(), "BM_API_URL") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
	s, _ := readSettings(shippedSettings)
	s["BM_API_URL"] = "https://127.0.0.1:8604/v2/"
	if err := applySettings(s); err != nil || bmAPIURL != "https://127.0.0.1:8604/v2/" {
		t.Fatalf("stand URL: %v %q", err, bmAPIURL)
	}
	if err := loadSettings(shippedSettings); err != nil {
		t.Fatal(err)
	}
}

// The status panel has no login: it listens on the loopback unless
// PANEL_LISTEN_ADDRESS opens it, and the other two listeners follow it.
func TestPanelListenAddress(t *testing.T) {
	if cfgPanelAddress != "127.0.0.1" || panelListenAddress() != "127.0.0.1:8787" || panelURL() != "http://127.0.0.1:8787" {
		t.Fatalf("shipped default: %q %q %q", cfgPanelAddress, panelListenAddress(), panelURL())
	}
	defer func() {
		if err := loadSettings(shippedSettings); err != nil {
			t.Fatal(err)
		}
	}()
	for addr, want := range map[string][2]string{
		"0.0.0.0":        {"0.0.0.0:8787", "http://127.0.0.1:8787"},
		"::":             {"[::]:8787", "http://[::1]:8787"},
		"192.168.1.50":   {"192.168.1.50:8787", "http://192.168.1.50:8787"},
		"::1":            {"[::1]:8787", "http://[::1]:8787"},
		"127.0.0.1":      {"127.0.0.1:8787", "http://127.0.0.1:8787"},
		"fd00::12:34:56": {"[fd00::12:34:56]:8787", "http://[fd00::12:34:56]:8787"},
	} {
		s, _ := readSettings(shippedSettings)
		s["PANEL_LISTEN_ADDRESS"] = addr
		if err := applySettings(s); err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
		if panelListenAddress() != want[0] || panelURL() != want[1] {
			t.Errorf("%s: listen %q, upstream %q; want %v", addr, panelListenAddress(), panelURL(), want)
		}
	}
	for _, bad := range []string{"", "localhost", "0.0.0.0:8787", "*", "192.168.1", "fe80::1%eth0", "[::1]"} {
		s, _ := readSettings(shippedSettings)
		s["PANEL_LISTEN_ADDRESS"] = bad
		if err := applySettings(s); err == nil || !strings.Contains(err.Error(), "PANEL_LISTEN_ADDRESS") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
	// A settings file from before the key (never on a board: postinst merges
	// the packaged default in) is refused rather than opened.
	s, _ := readSettings(shippedSettings)
	delete(s, "PANEL_LISTEN_ADDRESS")
	if err := applySettings(s); err == nil || !strings.Contains(err.Error(), "PANEL_LISTEN_ADDRESS") {
		t.Errorf("missing PANEL_LISTEN_ADDRESS accepted: %v", err)
	}
}
