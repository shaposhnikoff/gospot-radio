package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// cliHTTPError is a non-2xx reply of a GoSpot listener.
type cliHTTPError struct {
	Method, Path string
	Status       int
	Text         string
}

func (e *cliHTTPError) Error() string {
	text := strings.TrimSpace(e.Text)
	if len(text) > 500 {
		text = text[:500] + "..."
	}
	if text == "" {
		text = http.StatusText(e.Status)
	}
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.Status, text)
}

const cliReplyLimit = 16 << 20

// --- Status panel (no login) -----------------------------------------------------

// panelURL is the status panel at PANEL_LISTEN_ADDRESS (the loopback when it
// listens on every interface), as the operator and management services reach it.
func (c *cli) panelURL(path string) string {
	return panelURL() + path
}

var cliPanelClient = &http.Client{Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// panelGet reads one route of the status panel.
func (c *cli) panelGet(path string) ([]byte, error) {
	if err := c.load(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(c.env.ctx, http.MethodGet, c.panelURL(path), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gospot-cli/"+dashboardVersion)
	resp, err := cliPanelClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the status panel (gospot-panel) does not answer on port %d", cfgPanelPort)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, cliReplyLimit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, &cliHTTPError{"GET", path, resp.StatusCode, string(body)}
	}
	return body, nil
}

func (c *cli) panelJSON(path string, out any) error {
	body, err := c.panelGet(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GET %s: unexpected reply", path)
	}
	return nil
}

func (c *cli) dashboard() (*dashboard, error) {
	var d dashboard
	return &d, c.panelJSON("/api/dashboard", &d)
}

// --- HTTPS management API (admin password) ---------------------------------------

type cliManagement struct {
	ctx      context.Context
	host     string // 127.0.0.1:MANAGEMENT_PORT, also the Origin
	client   *http.Client
	password string
	token    string // the CSRF cookie / header value
}

// errNeedRoot: the admin password file is readable only by root.
var errNeedRoot error = &cliOwnError{"this command uses the management API and needs the admin password: run it with sudo"}

func (c *cli) management() (*cliManagement, error) {
	if c.mgmt != nil {
		return c.mgmt, nil
	}
	if err := c.load(); err != nil {
		return nil, err
	}
	dir, err := c.settings.abs("WIZARD_CONFIG_DIR")
	if err != nil {
		return nil, err
	}
	password, err := readAdminPassword(filepath.Join(dir, "admin-password"))
	if errors.Is(err, os.ErrPermission) {
		return nil, errNeedRoot
	} else if err != nil {
		return nil, err
	}
	tlsConfig, err := pinnedTLS(filepath.Join(dir, "tls-cert.pem"))
	if errors.Is(err, os.ErrPermission) {
		return nil, errNeedRoot
	} else if err != nil {
		return nil, err
	}
	transport := &http.Transport{TLSClientConfig: tlsConfig, Proxy: nil, ForceAttemptHTTP2: false,
		TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 3 * time.Minute, MaxIdleConns: 2}
	c.mgmt = &cliManagement{
		ctx:  c.env.ctx,
		host: net.JoinHostPort("127.0.0.1", strconv.Itoa(cfgManagementPort)),
		client: &http.Client{Transport: transport, Timeout: 4 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		password: password,
	}
	return c.mgmt, nil
}

// readAdminPassword reads the first line, as the management service does.
func readAdminPassword(path string) (string, error) {
	// The messages are the CLI's own: "open …/admin-password: is a directory"
	// would otherwise lose its reason to the secret masker.
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ownf("no admin password at %s (is the gospot package installed?)", path)
		}
		if errors.Is(err, os.ErrPermission) {
			return "", err // management() reports errNeedRoot
		}
		return "", ownf("%v", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return "", ownf("%v", err)
	}
	b = bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
	if len(b) > 4096 || len(bytes.TrimSpace(b)) == 0 || bytes.ContainsAny(b, "\r\n\x00") {
		return "", ownf("the admin password file %s is not usable", path)
	}
	return string(b), nil
}

// pinnedTLS trusts only the board's own management certificate. The CLI
// connects to 127.0.0.1; the certificate names the host and its addresses,
// so the name checked is one the certificate holds (127.0.0.1 if present).
func pinnedTLS(path string) (*tls.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no management certificate at %s", path)
		}
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("%s is not a PEM certificate", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	name := ""
	for _, ip := range cert.IPAddresses {
		if ip.IsLoopback() && name == "" {
			name = ip.String()
		}
	}
	switch {
	case name != "":
	case len(cert.DNSNames) > 0:
		name = cert.DNSNames[0]
	case len(cert.IPAddresses) > 0:
		name = cert.IPAddresses[0].String()
	}
	if name == "" {
		return nil, fmt.Errorf("%s names no host", path)
	}
	return &tls.Config{RootCAs: pool, ServerName: name, MinVersion: tls.VersionTLS12}, nil
}

func (m *cliManagement) do(method, path, contentType string, body []byte, write bool) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(m.ctx, method, "https://"+m.host+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	if body == nil {
		req.Body, req.ContentLength = http.NoBody, 0
	}
	req.Host = m.host
	req.SetBasicAuth(wizardUser, m.password)
	req.Header.Set("User-Agent", "gospot-cli/"+dashboardVersion)
	if m.token != "" {
		req.AddCookie(&http.Cookie{Name: wizardCookie, Value: m.token})
	}
	if write {
		req.Header.Set("Origin", "https://"+m.host)
		req.Header.Set("X-GoSpot-CSRF", m.token)
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		if m.ctx.Err() != nil {
			return nil, nil, m.ctx.Err()
		}
		var unknown x509.UnknownAuthorityError
		var hostname x509.HostnameError
		if errors.As(err, &unknown) || errors.As(err, &hostname) {
			return nil, nil, errors.New("the management service presented a certificate other than WIZARD_CONFIG_DIR/tls-cert.pem")
		}
		return nil, nil, fmt.Errorf("the management service (gospot-wizard) does not answer on port %d", cfgManagementPort)
	}
	defer resp.Body.Close()
	for _, ck := range resp.Cookies() {
		if ck.Name == wizardCookie && archiveHex(ck.Value) {
			m.token = ck.Value
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, cliReplyLimit))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return resp, data, errors.New("the management service refused the admin password (was it changed? restart gospot-wizard)")
	}
	if resp.StatusCode/100 != 2 {
		return resp, data, &cliHTTPError{method, path, resp.StatusCode, string(data)}
	}
	return resp, data, nil
}

func (m *cliManagement) get(path string) ([]byte, error) {
	_, data, err := m.do(http.MethodGet, path, "", nil, false)
	return data, err
}

func (m *cliManagement) getJSON(path string, out any) error {
	data, err := m.get(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("GET %s: unexpected reply", path)
	}
	return nil
}

// csrf makes sure a CSRF token is held: any GET with a csrf field sets it.
func (m *cliManagement) csrf() error {
	if m.token != "" {
		return nil
	}
	if _, err := m.get("/manage/api/backup/classic?csrf=1"); err != nil {
		return err
	}
	if m.token == "" {
		return errors.New("the management service issued no CSRF token")
	}
	return nil
}

// post sends one write. out (optional) receives the JSON reply.
func (m *cliManagement) post(path, contentType string, body []byte, out any) (int, error) {
	if err := m.csrf(); err != nil {
		return 0, err
	}
	resp, data, err := m.do(http.MethodPost, path, contentType, body, true)
	if err != nil {
		return 0, err
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("POST %s: unexpected reply", path)
		}
	}
	return resp.StatusCode, nil
}

func (m *cliManagement) postJSON(path string, in, out any) (int, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	return m.post(path, "application/json", body, out)
}
