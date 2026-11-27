package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BrandMeister page of the HTTPS admin (#brandmeister): the hotspot peer, its
// master and its talkgroup subscriptions.
//
//   - The peer ID, simplex/duplex, the current master and the master list come
//     from the Configuration state (gospot-configure read) and DMR_Hosts.txt,
//     exactly as the Configuration page's DMR section shows them; the page
//     saves a master through POST /manage/api/configure.
//   - Talkgroup names come from TGList_BM.txt of GOSPOT_HOSTS_DIR.
//   - The device profile and the static subscription changes go to the
//     BrandMeister API at BM_API_URL. The only key is the one of
//     BM_API_KEY_FILE (readBMKey, the file Expert > API Keys edits); it is
//     sent as a Bearer header on changes only and never returned or logged.
//
// Dispatch only after wizardHandler's TLS and Basic Auth checks.

// bmAPIURL is BM_API_URL from gospot.conf (https, ending with '/').
var bmAPIURL string

// bmNumber reads a BrandMeister API number sent either as a JSON number or
// as a string ("talkgroup":"91","slot":"1" in device profiles).
type bmNumber int

func (n *bmNumber) UnmarshalJSON(b []byte) error {
	v, err := strconv.Atoi(strings.Trim(string(b), `"`))
	if err != nil {
		return err
	}
	*n = bmNumber(v)
	return nil
}

type bmManager struct {
	configure configHelperFunc // gospot-configure: read, keys-read, keys-write
	client    *http.Client
	base      string
	write     chan struct{}
}

func newBMManager(configure configHelperFunc) *bmManager {
	return &bmManager{configure: configure, client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		base: bmAPIURL, write: make(chan struct{}, 1)}
}

// request calls the BrandMeister API; the key, when given, is sent as a
// Bearer header to this one request (redirects are not followed).
func (b *bmManager) request(ctx context.Context, method, path, key string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, b.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, resp.StatusCode, errors.New("upstream status")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if len(data) > 1<<20 {
		return nil, 0, errors.New("response too large")
	}
	return data, resp.StatusCode, err
}

// bmError reports a failed BrandMeister API call to the browser.
func bmError(w http.ResponseWriter, status int) {
	msg := "BrandMeister API is unreachable."
	switch {
	case status == 401 || status == 403:
		msg = fmt.Sprintf("BrandMeister API refused the API key (HTTP %d). Check or renew the key.", status)
	case status > 0:
		msg = fmt.Sprintf("BrandMeister API: HTTP %d.", status)
	}
	http.Error(w, msg, 502)
}

var bmKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

// validBMKey accepts BrandMeister API v2 keys only (JWTs; bm_manager.php
// required at least 200 characters).
func validBMKey(key string) bool {
	return len(key) >= 200 && len(key) <= 4096 && bmKeyPattern.MatchString(key)
}

type bmMaster struct {
	Value   string `json:"value"` // the Configuration option value
	Name    string `json:"name"`
	Address string `json:"address"`
}

// bmPeer is the hotspot as BrandMeister sees it.
type bmPeer struct {
	ID      uint32 `json:"id"`
	Simplex bool   `json:"simplex"`
	// BM: the active master is a BrandMeister master of DMR_Hosts.txt.
	BM     bool   `json:"bm"`
	Master string `json:"master"` // current master name ("BM 2341 United Kingdom") or address
	// Field is the Configuration control that holds the BrandMeister master:
	// dmrMasterHost1 (DMRGateway [DMR Network 1]) when MMDVMHost talks to
	// DMRGateway, else dmrMasterHost (MMDVMHost [DMR Network]).
	Field    string     `json:"field"`
	Selected string     `json:"selected"`
	Masters  []bmMaster `json:"masters"`
}

var errBMNoDMR = errors.New("DMR is not enabled on this hotspot; enable it on the Configuration page.")

// bmPeerOf resolves the peer the way the Configuration DMR section shows it
// (its "BrandMeister Network" row links to the same device ID).
func bmPeerOf(c *cfgContext) (bmPeer, error) {
	v := newDMRView(c)
	if v == nil {
		return bmPeer{}, errBMNoDMR
	}
	p := bmPeer{Simplex: c.get("mmdvmhost", "DMR Network", "Slot1") == "0", Masters: []bmMaster{}}
	opts, byValue := v.hostOptions(dmrBMHost)
	for _, o := range opts {
		h := byValue[o.Value]
		p.Masters = append(p.Masters, bmMaster{Value: o.Value, Name: h.Name, Address: h.Addr})
	}
	id := c.get("mmdvmhost", "General", "Id")
	if v.gateway {
		p.Field = "dmrMasterHost1"
		if dmrPresent(c, "dmrgateway", "DMR Network 1", "Id") {
			id = c.get("dmrgateway", "DMR Network 1", "Id")
		}
		addr := c.get("dmrgateway", "DMR Network 1", "Address")
		p.Selected, p.Master = dmrSelectedHost(opts, byValue, addr, c.get("dmrgateway", "DMR Network 1", "Port")), addr
	} else {
		p.Field = "dmrMasterHost"
		if dmrPresent(c, "mmdvmhost", "DMR", "Id") {
			id = c.get("mmdvmhost", "DMR", "Id")
		}
		p.Master = c.get("mmdvmhost", "DMR Network", "Address")
		if v.bm {
			p.Selected = v.nowHost
		}
	}
	if p.Selected != "" {
		p.BM, p.Master = true, strings.ReplaceAll(byValue[p.Selected].Name, "_", " ")
	}
	n, err := strconv.ParseUint(strings.TrimSpace(id), 10, 32)
	if err != nil || n == 0 {
		return bmPeer{}, errors.New("No DMR ID is configured for the BrandMeister peer.")
	}
	p.ID = uint32(n)
	return p, nil
}

// bmTalkgroups is TGList_BM.txt as [id, name] pairs in numeric order.
func bmTalkgroups(low, high int) [][2]any {
	names, _ := cachedHostFile("tglist", filepath.Join(gospotHostsDir, tgListByMode["DMR"]), parseTGList)
	out := make([][2]any, 0, len(names))
	for id, name := range names {
		if int(id) >= low && int(id) <= high {
			out = append(out, [2]any{int(id), name})
		}
	}
	slices.SortFunc(out, func(a, b [2]any) int { return a[0].(int) - b[0].(int) })
	return out
}

const bmMaxTG = 16777215 // 24-bit DMR group address

type bmSub struct {
	Slot  bmNumber `json:"slot"`
	Group bmNumber `json:"talkgroup"`
}

func (b *bmManager) serve(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/manage/api/bm/")
	mut := path == "key" || path == "subscription"
	if !mut && path != "peer" && path != "profile" && path != "talkgroup" {
		http.NotFound(w, r)
		return
	}
	if (mut && r.Method != http.MethodPost) || (!mut && r.Method != http.MethodGet) {
		allow := "GET"
		if mut {
			allow = "POST"
		}
		w.Header().Set("Allow", allow)
		http.Error(w, "Метод не поддерживается", 405)
		return
	}
	if path == "talkgroup" {
		writeJSON(w, 200, bmTalkgroups(1, bmMaxTG))
		return
	}
	if mut {
		if !archiveCSRF(r) {
			http.Error(w, "Перечитайте страницу", 403)
			return
		}
		if archiveHeader(r, "Content-Type") != "application/json" {
			http.Error(w, "Ожидается JSON", 415)
			return
		}
		select {
		case b.write <- struct{}{}:
			defer func() { <-b.write }()
		default:
			http.Error(w, "Another BrandMeister change is in progress; try again.", 409)
			return
		}
	}
	if path == "key" {
		b.saveKey(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	state, err := readConfigState(ctx, b.configure)
	if err != nil {
		http.Error(w, "Could not read the DMR configuration.", 502)
		return
	}
	peer, err := bmPeerOf(&cfgContext{St: state, Now: time.Now()})
	if path == "peer" {
		// The key form works even when there is no peer to show.
		csrf := editorToken(w, r)
		if csrf == "" {
			return
		}
		reply := map[string]any{"csrf": csrf, "revision": state.Revision, "peer": nil, "hasKey": readBMKey() != ""}
		if err != nil {
			reply["error"] = err.Error()
		} else {
			reply["peer"] = peer
		}
		writeJSON(w, 200, reply)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	device := fmt.Sprintf("device/%d/", peer.ID)
	switch path {
	case "profile":
		if !peer.BM {
			http.Error(w, "The DMR master is not a BrandMeister master; choose one first.", 409)
			return
		}
		data, status, err := b.request(ctx, "GET", device+"profile", "", nil)
		if err != nil {
			bmError(w, status)
			return
		}
		var profile struct {
			Static  []bmSub `json:"staticSubscriptions"`
			Dynamic []bmSub `json:"dynamicSubscriptions"`
		}
		if json.Unmarshal(data, &profile) != nil {
			http.Error(w, "BrandMeister API: invalid reply.", 502)
			return
		}
		if profile.Static == nil {
			profile.Static = []bmSub{}
		}
		if profile.Dynamic == nil {
			profile.Dynamic = []bmSub{}
		}
		writeJSON(w, 200, map[string]any{"id": peer.ID, "static": profile.Static, "dynamic": profile.Dynamic})
	case "subscription":
		var in struct {
			Peer   uint32 `json:"peer"`
			Slot   *int   `json:"slot"`
			Group  int    `json:"group"`
			Action string `json:"action"`
		}
		if !bmDecode(w, r, &in) || in.Slot == nil || in.Group < 1 || in.Group > bmMaxTG || (in.Action != "add" && in.Action != "delete") {
			http.Error(w, "Enter a valid talkgroup and slot.", 400)
			return
		}
		if in.Peer != peer.ID {
			http.Error(w, "The peer ID has changed; reload the page.", 409)
			return
		}
		if !peer.BM {
			http.Error(w, "The DMR master is not a BrandMeister master; choose one first.", 409)
			return
		}
		slot := *in.Slot
		if (peer.Simplex && slot != 0) || (!peer.Simplex && slot != 1 && slot != 2) {
			http.Error(w, "This slot is not available for this peer.", 409)
			return
		}
		key := readBMKey()
		if key == "" {
			http.Error(w, "Save a BrandMeister API key first.", 422)
			return
		}
		method, url := "POST", device+"talkgroup/"
		body, _ := json.Marshal(map[string]string{"slot": strconv.Itoa(slot), "group": strconv.Itoa(in.Group)})
		if in.Action == "delete" {
			method = "DELETE"
			url += fmt.Sprintf("%d/%d", slot, in.Group)
			body = nil
		}
		if _, status, err := b.request(ctx, method, url, key, body); err != nil {
			bmError(w, status)
			return
		}
		w.WriteHeader(204)
	}
}

// saveKey stores the key in BM_API_KEY_FILE through the Expert > API Keys
// helper commands: the file's other values are kept, only [key] apikey
// changes. The key is never echoed back.
func (b *bmManager) saveKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if !bmDecode(w, r, &in) || !validBMKey(in.Key) {
		http.Error(w, "This is not a BrandMeister API v2 key (a long token of letters, digits and . _ ~ -).", 400)
		return
	}
	out, err := b.configure(r.Context(), "keys-read", nil)
	var keys struct {
		Targets []struct {
			ID       string              `json:"id"`
			Sections []bmKeySectionEntry `json:"sections"`
		} `json:"targets"`
	}
	if err != nil || json.Unmarshal(out, &keys) != nil {
		http.Error(w, "Could not read the API key file.", 502)
		return
	}
	var sections []bmKeySectionEntry
	found := false
	for _, t := range keys.Targets {
		if t.ID == "bm" {
			sections, found = t.Sections, true
		}
	}
	if !found {
		http.Error(w, "Could not read the API key file.", 502)
		return
	}
	set := false
	for i := range sections {
		for j := range sections[i].Keys {
			if sections[i].Name == "key" && sections[i].Keys[j][0] == "apikey" {
				sections[i].Keys[j][1], set = in.Key, true
			}
		}
	}
	if !set {
		sections = append(sections, bmKeySectionEntry{Name: "key", Keys: [][2]string{{"apikey", in.Key}}})
	}
	body := bmKeysWriteRequest(sections)
	if out, err := b.configure(r.Context(), "keys-write", body); err != nil {
		var e struct{ Error string }
		_ = json.Unmarshal(out, &e)
		if e.Error == "" {
			e.Error = "save failed"
		}
		http.Error(w, "The API key could not be saved ("+e.Error+").", 422)
		return
	}
	w.WriteHeader(204)
}

// bmKeysWriteRequest is the keys-write request for the bm target, sections
// and keys in file order (a Go map would sort them).
func bmKeysWriteRequest(sections []bmKeySectionEntry) []byte {
	var b bytes.Buffer
	str := func(s string) { v, _ := json.Marshal(s); b.Write(v) }
	b.WriteString(`{"target":"bm","values":{`)
	for i, s := range sections {
		if i > 0 {
			b.WriteByte(',')
		}
		str(s.Name)
		b.WriteString(":{")
		for j, kv := range s.Keys {
			if j > 0 {
				b.WriteByte(',')
			}
			str(kv[0])
			b.WriteByte(':')
			str(kv[1])
		}
		b.WriteByte('}')
	}
	b.WriteString("}}")
	return b.Bytes()
}

// bmKeySectionEntry is one [section, [[key, value], ...]] of keys-read.
type bmKeySectionEntry struct {
	Name string
	Keys [][2]string
}

func (e *bmKeySectionEntry) UnmarshalJSON(b []byte) error {
	var raw [2]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw[0], &e.Name); err != nil {
		return err
	}
	return json.Unmarshal(raw[1], &e.Keys)
}

func bmDecode(w http.ResponseWriter, r *http.Request, out any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	return dec.Decode(out) == nil && dec.Decode(&struct{}{}) == io.EOF
}
