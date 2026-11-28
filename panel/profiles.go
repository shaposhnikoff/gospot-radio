package main

// Configuration profiles (PROF-01): named sets of Configuration page values,
// as in openSPOT, switched in one action. A profile holds only the controls
// listed in PROFILE_CONTROLS (modes, frequencies, masters, reflectors); the
// station settings stay shared. Applying a profile posts the Configuration
// form the page would post after the operator typed the profile's values, so
// planCfgApply keeps only what the profile changes and gospot-configure
// writes, restarts and rolls back exactly as for Apply Changes.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

type profileSettings struct {
	controls  []string // PROFILE_CONTROLS, in order
	dir       string   // PROFILES_DIR: one <id>.json per profile, 0600
	stateFile string   // PROFILE_STATE_FILE: the active profile for the dashboard
}

var profileCfg profileSettings

const (
	profileLimit     = 32
	profileFileLimit = 64 << 10
	profileNameMax   = 40
	profileDescMax   = 200
	profileValueMax  = 512
	profileMasked    = "••••"
	profileActive    = "active.state" // the active profile record, next to the profiles
)

var (
	profileControlName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
	// Control names that hold secrets never enter a profile.
	profileSecretControl = regexp.MustCompile(`(?i)password|passphrase|psk|secret|token|security|key`)
	// INI keys whose values the preview masks.
	profileSecretKey = regexp.MustCompile(`(?i)password|passphrase|psk|secret|token|key`)
	profileID        = regexp.MustCompile(`^[0-9a-f]{16}$`)
	profileFile      = regexp.MustCompile(`^[0-9a-f]{16}\.json$`)
	profileMu        sync.Mutex // serialises every profile write and apply
)

func parseProfileSettings(s settings) (profileSettings, []string) {
	var errs []string
	p := profileSettings{}
	for _, name := range strings.Split(s["PROFILE_CONTROLS"], ",") {
		if !profileControlName.MatchString(name) || slices.Contains(p.controls, name) || profileSecretControl.MatchString(name) {
			errs = append(errs, "PROFILE_CONTROLS must be comma separated Configuration control names, none of them a password or key")
			break
		}
		p.controls = append(p.controls, name)
	}
	var err error
	if p.dir, err = s.abs("PROFILES_DIR"); err != nil {
		errs = append(errs, err.Error())
	}
	if p.stateFile, err = s.abs("PROFILE_STATE_FILE"); err != nil {
		errs = append(errs, err.Error())
	} else if filepath.Dir(p.stateFile) != filepath.Dir(s["MONITOR_STATE_FILE"]) {
		errs = append(errs, "PROFILE_STATE_FILE must be in the directory of MONITOR_STATE_FILE")
	}
	return p, errs
}

type profile struct {
	ID          string            `json:"-"`
	Version     int               `json:"version"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Created     time.Time         `json:"created"`
	Updated     time.Time         `json:"updated"`
	Pinned      bool              `json:"pinned,omitempty"` // shown first, in the admin header menu and on /kiosk
	Values      map[string]string `json:"values"`
}

// profileExport is the downloaded and imported form of a profile.
type profileExport struct {
	GoSpotProfile int               `json:"gospotProfile"`
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	Values        map[string]string `json:"values"`
}

type profileSummary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
	Controls    int       `json:"controls"`
	Modes       []string  `json:"modes"`
	Frequency   string    `json:"frequency,omitempty"`
	RX          string    `json:"rx,omitempty"` // MHz as stored; RX = TX on a simplex profile
	TX          string    `json:"tx,omitempty"`
	Pinned      bool      `json:"pinned"`
}

// profileState is the active profile: PROFILES_DIR/active.state (private,
// with the id and the profile active before it) and PROFILE_STATE_FILE
// (readable by the status panel: no ids, plus the names of the pinned
// profiles for /kiosk; the name is empty when no profile was applied yet).
type profileState struct {
	ID        string    `json:"id,omitempty"`
	PrevID    string    `json:"prevId,omitempty"`
	Name      string    `json:"name"`
	AppliedAt time.Time `json:"appliedAt"`
	Stamp     string    `json:"stamp"`
	Pinned    []string  `json:"pinned,omitempty"`
}

func profileText(s string, low, high int) bool {
	if !utf8.ValidString(s) || s != strings.TrimSpace(s) {
		return false
	}
	n := utf8.RuneCountInString(s)
	if n < low || n > high {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func validProfileName(s string) bool { return profileText(s, 1, profileNameMax) }

func validProfileDescription(s string) bool { return profileText(s, 0, profileDescMax) }

func validProfileValues(values map[string]string) error {
	if len(values) == 0 {
		return cfgError("The profile has no settings")
	}
	for k, v := range values {
		if !slices.Contains(profileCfg.controls, k) {
			return cfgError(fmt.Sprintf("%s is not a profile setting (PROFILE_CONTROLS)", k))
		}
		if len(v) > profileValueMax || !utf8.ValidString(v) || strings.ContainsAny(v, "\r\n\x00") {
			return cfgError(fmt.Sprintf("%s: invalid value", k))
		}
		if strings.HasPrefix(k, "MMDVMMode") && v != "ON" && v != "OFF" {
			return cfgError(fmt.Sprintf("%s: expected ON or OFF", k))
		}
	}
	return nil
}

func (p *profile) summary() profileSummary {
	s := profileSummary{ID: p.ID, Name: p.Name, Description: p.Description, Created: p.Created, Updated: p.Updated,
		Controls: len(p.Values), Modes: []string{}, Pinned: p.Pinned}
	for _, k := range profileCfg.controls {
		if strings.HasPrefix(k, "MMDVMMode") && p.Values[k] == "ON" {
			s.Modes = append(s.Modes, strings.TrimPrefix(k, "MMDVMMode"))
		}
	}
	switch {
	case p.Values["confFREQ"] != "":
		s.Frequency = p.Values["confFREQ"] + " MHz"
		s.RX, s.TX = p.Values["confFREQ"], p.Values["confFREQ"]
	case p.Values["confFREQrx"] != "" && p.Values["confFREQtx"] != "":
		s.Frequency = "RX " + p.Values["confFREQrx"] + " / TX " + p.Values["confFREQtx"] + " MHz"
		s.RX, s.TX = p.Values["confFREQrx"], p.Values["confFREQtx"]
	}
	return s
}

var errProfileMissing = errors.New("profile not found")

func profilePath(id string) string { return filepath.Join(profileCfg.dir, id+".json") }

func readPrivate(path string) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, profileFileLimit+1))
	if err == nil && len(data) > profileFileLimit {
		err = errors.New("file too large")
	}
	return data, err
}

func loadProfile(id string) (*profile, error) {
	if !profileID.MatchString(id) {
		return nil, errProfileMissing
	}
	data, err := readPrivate(profilePath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errProfileMissing
	} else if err != nil {
		return nil, err
	}
	var p profile
	if err := json.Unmarshal(data, &p); err != nil || p.Version != 1 || !validProfileName(p.Name) {
		return nil, fmt.Errorf("profile %s is damaged", id)
	}
	p.ID = id
	if p.Values == nil {
		p.Values = map[string]string{}
	}
	return &p, nil
}

func listProfiles() ([]*profile, error) {
	entries, err := os.ReadDir(profileCfg.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out []*profile
	for _, e := range entries {
		if !profileFile.MatchString(e.Name()) {
			continue
		}
		p, err := loadProfile(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			continue // a damaged file is skipped, not shown
		}
		out = append(out, p)
	}
	// Pinned profiles first (they also get the low quick keys), then by name.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		if a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name); a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// writeFileMode writes path atomically with the given mode.
func writeFileMode(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".profile-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(mode); err == nil {
		if _, err = tmp.Write(data); err == nil {
			err = tmp.Sync()
		}
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func storeProfile(p *profile) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeFileMode(profilePath(p.ID), append(data, '\n'), 0o600)
}

func newProfileID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// createProfile stores a new profile; the name must be unused.
func createProfile(name, description string, values map[string]string, now time.Time) (*profile, error) {
	if !validProfileName(name) {
		return nil, cfgError("Name: use 1 to 40 printable characters")
	}
	if !validProfileDescription(description) {
		return nil, cfgError("Description: use up to 200 printable characters")
	}
	if err := validProfileValues(values); err != nil {
		return nil, err
	}
	all, err := listProfiles()
	if err != nil {
		return nil, err
	}
	if len(all) >= profileLimit {
		return nil, cfgError(fmt.Sprintf("At most %d profiles; delete one first", profileLimit))
	}
	for _, p := range all {
		if strings.EqualFold(p.Name, name) {
			return nil, cfgError("A profile named " + name + " already exists")
		}
	}
	id, err := newProfileID()
	if err != nil {
		return nil, err
	}
	p := &profile{ID: id, Version: 1, Name: name, Description: description, Created: now.UTC(), Updated: now.UTC(), Values: values}
	return p, storeProfile(p)
}

func renameProfile(id, name, description string, now time.Time) (*profile, error) {
	if !validProfileName(name) {
		return nil, cfgError("Name: use 1 to 40 printable characters")
	}
	if !validProfileDescription(description) {
		return nil, cfgError("Description: use up to 200 printable characters")
	}
	p, err := loadProfile(id)
	if err != nil {
		return nil, err
	}
	all, err := listProfiles()
	if err != nil {
		return nil, err
	}
	for _, o := range all {
		if o.ID != id && strings.EqualFold(o.Name, name) {
			return nil, cfgError("A profile named " + name + " already exists")
		}
	}
	p.Name, p.Description, p.Updated = name, description, now.UTC()
	if err := storeProfile(p); err != nil {
		return nil, err
	}
	if st := readActiveProfile(); st != nil && st.ID == id {
		st.Name = name
		_ = writeActiveProfile(*st)
	} else {
		_ = publishProfileState()
	}
	return p, nil
}

func deleteProfile(id string) error {
	if _, err := loadProfile(id); err != nil {
		return err
	}
	if err := os.Remove(profilePath(id)); err != nil {
		return err
	}
	if st := readActiveProfile(); st != nil && st.ID == id {
		_ = os.Remove(filepath.Join(profileCfg.dir, profileActive))
	} else if st != nil && st.PrevID == id {
		st.PrevID = ""
		_ = writeActiveProfile(*st)
	}
	return publishProfileState()
}

// pinProfile sets or clears the pinned flag; the stored values and the
// update time are not changed.
func pinProfile(id string, pinned bool) (*profile, error) {
	p, err := loadProfile(id)
	if err != nil {
		return nil, err
	}
	if p.Pinned != pinned {
		p.Pinned = pinned
		if err := storeProfile(p); err != nil {
			return nil, err
		}
	}
	return p, publishProfileState()
}

// updateProfile replaces a profile's values with the ones the Configuration
// page shows now (as "save" takes them). When it is the active profile, the
// active record takes the current stamp: the board matches it again.
func updateProfile(id string, values map[string]string, now time.Time) (*profile, error) {
	p, err := loadProfile(id)
	if err != nil {
		return nil, err
	}
	if err := validProfileValues(values); err != nil {
		return nil, err
	}
	p.Values, p.Updated = values, now.UTC()
	if err := storeProfile(p); err != nil {
		return nil, err
	}
	if st := readActiveProfile(); st != nil && st.ID == id {
		st.Stamp = radioConfigStamp()
		return p, writeActiveProfile(*st)
	}
	return p, nil
}

func readActiveProfile() *profileState {
	data, err := readPrivate(filepath.Join(profileCfg.dir, profileActive))
	if err != nil {
		return nil
	}
	var st profileState
	if json.Unmarshal(data, &st) != nil || !profileID.MatchString(st.ID) || !validProfileName(st.Name) ||
		(st.PrevID != "" && !profileID.MatchString(st.PrevID)) {
		return nil
	}
	st.Pinned = nil
	return &st
}

// writeActiveProfile records the applied profile privately and publishes
// name, time and stamp (no id) for the status panel.
func writeActiveProfile(st profileState) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := writeFileMode(filepath.Join(profileCfg.dir, profileActive), data, 0o600); err != nil {
		return err
	}
	return publishProfileState()
}

// publishProfileState writes PROFILE_STATE_FILE for the status panel: the
// active profile's name, time and stamp and the names of the pinned
// profiles, without ids. With neither, the file is removed.
func publishProfileState() error {
	st := profileState{}
	if a := readActiveProfile(); a != nil {
		st = *a
	}
	st.ID, st.PrevID = "", ""
	all, err := listProfiles()
	if err != nil {
		return err
	}
	for _, p := range all {
		if p.Pinned {
			st.Pinned = append(st.Pinned, p.Name)
		}
	}
	if st.Name == "" && len(st.Pinned) == 0 {
		if err := os.Remove(profileCfg.stateFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Dir(profileCfg.stateFile), 0o755)
	return writeFileMode(profileCfg.stateFile, data, 0o644) // the status panel runs as another user
}

// restoreProfileState republishes the active and pinned profiles after the
// management service starts (its runtime directory is new then).
func restoreProfileState() { _ = publishProfileState() }

// readProfileState is the status panel's view of PROFILE_STATE_FILE.
func readProfileState(path string) *profileState {
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 4096 {
		return nil
	}
	var st profileState
	if json.Unmarshal(data, &st) != nil || (st.Name != "" && !validProfileName(st.Name)) || len(st.Pinned) > profileLimit {
		return nil
	}
	for _, n := range st.Pinned {
		if !validProfileName(n) {
			return nil
		}
	}
	if st.Name == "" && len(st.Pinned) == 0 {
		return nil
	}
	return &st
}

type dashProfile struct {
	Name      string
	AppliedAt time.Time
	Modified  bool // a radio configuration file changed after the apply
}

func dashboardProfile(st *profileState, stamp string) *dashProfile {
	if st == nil || st.Name == "" {
		return nil
	}
	return &dashProfile{Name: st.Name, AppliedAt: st.AppliedAt, Modified: st.Stamp != stamp}
}

// cfgConfigValues lists the values of the main Configuration form ("config"),
// as the page shows them.
func cfgConfigValues(page []cfgSection) map[string]string {
	var keep []cfgSection
	for _, s := range page {
		if s.Form == "" || s.Form == "config" {
			keep = append(keep, s)
		}
	}
	return cfgDisplayedIn(keep)
}

// captureProfile takes the listed controls the Configuration page shows now.
func captureProfile(c *cfgContext) map[string]string {
	shown := cfgConfigValues(buildCfgPage(c))
	out := map[string]string{}
	for _, k := range profileCfg.controls {
		if v, ok := shown[k]; ok {
			out[k] = v
		}
	}
	return out
}

// captureProfileForm is what "save" stores for a form the Configuration page
// would post, without applying it (Quick Setup's new profile): the listed
// controls the page shows for that form, its mode switches revealing their
// sections, with the posted values. A form the page's Apply would refuse is
// refused the same way.
func captureProfileForm(c *cfgContext, form cfgForm) (map[string]string, error) {
	if _, err := planCfgApply(c, c.St.Revision, form); err != nil {
		return nil, err
	}
	shown := cfgConfigValues(buildCfgPage(cfgEffective(c, form)))
	out := map[string]string{}
	for _, k := range profileCfg.controls {
		v, ok := shown[k]
		if !ok {
			continue
		}
		if fv, posted := form[k]; posted {
			v = fv
			// A typed frequency is stored as the page shows it after the
			// Apply ("433.45" -> "433.450000"), as a plain save would.
			if k == "confFREQ" || k == "confFREQrx" || k == "confFREQtx" {
				if hz, err := ctlParseFreq(k, fv); err == nil {
					v = ctlMHz(strconv.FormatInt(hz, 10))
				}
			}
		}
		out[k] = v
	}
	return out, nil
}

// profileForm is the form the Configuration page posts after the operator
// types the profile's values: every shown control, the profile's values over
// them, and the controls its mode switches reveal (as the page's preview
// adds them). Profile controls the page would not show are skipped.
func profileForm(c *cfgContext, values map[string]string) (cfgForm, []string) {
	form := cfgForm(cfgConfigValues(buildCfgPage(c)))
	for k, v := range values {
		form[k] = v
	}
	shown := cfgConfigValues(buildCfgPage(cfgEffective(c, form)))
	out := cfgForm{}
	for k, v := range shown {
		out[k] = v
		if fv, ok := form[k]; ok {
			out[k] = fv
		}
	}
	skipped := []string{}
	for k := range values {
		if _, ok := shown[k]; !ok {
			skipped = append(skipped, k)
		}
	}
	sort.Strings(skipped)
	return out, skipped
}

type profileKeyChange struct {
	File    string  `json:"file"`
	Section string  `json:"section"`
	Key     string  `json:"key"`
	From    *string `json:"from"` // nil: the key is not in the file
	To      *string `json:"to"`   // nil: the key is removed
	Masked  bool    `json:"masked,omitempty"`
}

type profileControlChange struct {
	Control string `json:"control"`
	From    string `json:"from"`
	To      string `json:"to"`
}

type profilePreview struct {
	Revision string                 `json:"revision"`
	Controls []profileControlChange `json:"controls"`
	Changes  []profileKeyChange     `json:"changes"`
	System   []string               `json:"system"`
	Skipped  []string               `json:"skipped"`
	Restart  bool                   `json:"restart"`
}

func controlLabels(page []cfgSection) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, s := range page {
		for _, row := range s.Rows {
			for _, cell := range row.Cells {
				for _, ctl := range cell.Controls {
					if ctl.Name == "" || len(ctl.Options) == 0 || out[ctl.Name] != nil {
						continue
					}
					out[ctl.Name] = map[string]string{}
					for _, o := range ctl.Options {
						out[ctl.Name][o.Value] = o.Label
					}
				}
			}
		}
	}
	return out
}

// planProfile plans applying values on c: the Configuration change and the
// "was -> will be" preview with secret values masked.
func planProfile(c *cfgContext, revision string, values map[string]string) (configChange, profilePreview, error) {
	form, skipped := profileForm(c, values)
	ch, err := planCfgApply(c, revision, form)
	if err != nil {
		return configChange{}, profilePreview{}, err
	}
	pv := profilePreview{Revision: revision, Controls: []profileControlChange{}, Changes: []profileKeyChange{},
		System: []string{}, Skipped: skipped, Restart: len(ch.Restart) > 0}
	before, after := buildCfgPage(c), buildCfgPage(cfgEffective(c, form))
	shown := cfgConfigValues(before)
	was, will := controlLabels(before), controlLabels(after)
	label := func(labels map[string]map[string]string, name, v string) string {
		if l, ok := labels[name][v]; ok && l != "" {
			return l
		}
		return v
	}
	for _, k := range profileCfg.controls {
		v, ok := values[k]
		if !ok || slices.Contains(skipped, k) {
			continue
		}
		cur, present := shown[k]
		if present && cur == v {
			continue
		}
		from := "(not shown)"
		if present {
			from = label(was, k, cur)
		}
		pv.Controls = append(pv.Controls, profileControlChange{Control: k, From: from, To: label(will, k, v)})
	}
	pv.Changes = profileKeyChanges(c, ch)
	for op := range ch.System {
		pv.System = append(pv.System, op)
	}
	sort.Strings(pv.System)
	return ch, pv, nil
}

// profileKeyChanges lists a plan's key changes, "was -> will be", with the
// values of password-like keys masked.
func profileKeyChanges(c *cfgContext, ch configChange) []profileKeyChange {
	out := []profileKeyChange{}
	for file, sections := range ch.Changes {
		for section, keys := range sections {
			for key, v := range keys {
				kc := profileKeyChange{File: file, Section: section, Key: key, To: v}
				if old, ok := c.St.Files[file][section][key]; ok {
					kc.From = &old
				}
				if profileSecretKey.MatchString(key) {
					kc.Masked = true
					m := profileMasked
					if kc.From != nil {
						kc.From = &m
					}
					if kc.To != nil {
						kc.To = &m
					}
				}
				out = append(out, kc)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.File+"\x00"+a.Section+"\x00"+a.Key < b.File+"\x00"+b.Section+"\x00"+b.Key
	})
	return out
}

func profileDecode(w http.ResponseWriter, r *http.Request, out any) bool {
	if !archiveCSRF(r) {
		http.Error(w, "Перечитайте страницу", 403)
		return false
	}
	if archiveHeader(r, "Content-Type") != "application/json" {
		http.Error(w, "Ожидается JSON", 415)
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, profileFileLimit))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "Некорректный запрос", 400)
		return false
	}
	return true
}

func profileFailure(w http.ResponseWriter, err error) {
	var ce cfgError
	switch {
	case errors.As(err, &ce):
		http.Error(w, ce.Error(), 422)
	case errors.Is(err, errProfileMissing):
		http.Error(w, "The profile does not exist; reload the page", 404)
	default:
		http.Error(w, "Profile storage failed", 500)
	}
}

func profileFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || r == '-' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	base := strings.Trim(b.String(), "_.")
	if base == "" {
		base = "profile"
	}
	return "GoSpot_Profile_" + base + ".json"
}

func activeView(stamp string) any {
	st := readActiveProfile()
	if st == nil {
		return nil
	}
	view := map[string]any{"id": st.ID, "name": st.Name, "appliedAt": st.AppliedAt, "modified": st.Stamp != stamp}
	// The profile active before this one, for "Back to": only while it exists.
	if st.PrevID != "" && st.PrevID != st.ID {
		if prev, err := loadProfile(st.PrevID); err == nil {
			view["previous"] = map[string]string{"id": prev.ID, "name": prev.Name}
		}
	}
	return view
}

// profileCapture is what "update" would store: the profile's values and the
// ones the Configuration page shows now, control by control, with the page's
// option labels.
type profileCapture struct {
	Revision string                 `json:"revision"`
	Controls []profileControlChange `json:"controls"`
}

func captureView(c *cfgContext, p *profile, values map[string]string) profileCapture {
	labels := controlLabels(buildCfgPage(c))
	label := func(name, v string) string {
		if l, ok := labels[name][v]; ok && l != "" {
			return l
		}
		return v
	}
	out := profileCapture{Revision: c.St.Revision, Controls: []profileControlChange{}}
	for _, k := range profileCfg.controls {
		old, had := p.Values[k]
		cur, has := values[k]
		if had == has && old == cur {
			continue
		}
		from, to := "(not stored)", "(not stored)"
		if had {
			from = label(k, old)
		}
		if has {
			to = label(k, cur)
		}
		out.Controls = append(out.Controls, profileControlChange{Control: k, From: from, To: to})
	}
	return out
}

// serveProfiles: /manage/api/profiles (GET list, POST actions) and
// /manage/api/profiles/export?id= (GET, a JSON download).
func serveProfiles(w http.ResponseWriter, r *http.Request, run configHelperFunc, now func() time.Time) {
	if r.URL.EscapedPath() == "/manage/api/profiles/export" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "Метод не поддерживается", 405)
			return
		}
		p, err := loadProfile(r.URL.Query().Get("id"))
		if err != nil {
			profileFailure(w, err)
			return
		}
		data, _ := json.MarshalIndent(profileExport{GoSpotProfile: 1, Name: p.Name, Description: p.Description, Values: p.Values}, "", "  ")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", profileFilename(p.Name)))
		_, _ = w.Write(append(data, '\n'))
		return
	}
	switch r.Method {
	case http.MethodGet:
		csrf := editorToken(w, r)
		if csrf == "" {
			return
		}
		all, err := listProfiles()
		if err != nil {
			http.Error(w, "Profile storage failed", 500)
			return
		}
		list := []profileSummary{}
		for _, p := range all {
			list = append(list, p.summary())
		}
		writeJSON(w, 200, map[string]any{"csrf": csrf, "profiles": list, "active": activeView(radioConfigStamp()),
			"controls": profileCfg.controls, "limit": profileLimit})
	case http.MethodPost:
		var in struct {
			Action      string         `json:"action"`
			ID          string         `json:"id"`
			Name        string         `json:"name"`
			Description string         `json:"description"`
			Revision    string         `json:"revision"`
			Pinned      *bool          `json:"pinned"`
			Profile     *profileExport `json:"profile"`
			// Form: "save" stores what this Configuration form would set
			// instead of the current settings (Quick Setup, WIZ-01).
			Form cfgForm `json:"form"`
		}
		if !profileDecode(w, r, &in) {
			return
		}
		profileMu.Lock()
		defer profileMu.Unlock()
		switch in.Action {
		case "save":
			state, err := readConfigState(r.Context(), run)
			if err != nil {
				http.Error(w, "Не удалось прочитать конфигурацию", 502)
				return
			}
			c := &cfgContext{St: state, Now: now()}
			values := captureProfile(c)
			if in.Form != nil {
				if values, err = captureProfileForm(c, in.Form); err != nil {
					profileFailure(w, err)
					return
				}
			}
			p, err := createProfile(in.Name, in.Description, values, now())
			if err != nil {
				profileFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "profile": p.summary()})
		case "import":
			if in.Profile == nil || in.Profile.GoSpotProfile != 1 {
				http.Error(w, "Not a GoSpot profile file", 422)
				return
			}
			p, err := createProfile(in.Profile.Name, in.Profile.Description, in.Profile.Values, now())
			if err != nil {
				profileFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "profile": p.summary()})
		case "rename":
			p, err := renameProfile(in.ID, in.Name, in.Description, now())
			if err != nil {
				profileFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "profile": p.summary()})
		case "delete":
			if err := deleteProfile(in.ID); err != nil {
				profileFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true})
		case "pin":
			if in.Pinned == nil {
				http.Error(w, "Некорректный запрос", 400)
				return
			}
			p, err := pinProfile(in.ID, *in.Pinned)
			if err != nil {
				profileFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "profile": p.summary()})
		case "duplicate":
			src, err := loadProfile(in.ID)
			if err != nil {
				profileFailure(w, err)
				return
			}
			p, err := createProfile(in.Name, src.Description, src.Values, now())
			if err != nil {
				profileFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "profile": p.summary()})
		case "capture", "update":
			p, err := loadProfile(in.ID)
			if err != nil {
				profileFailure(w, err)
				return
			}
			state, err := readConfigState(r.Context(), run)
			if err != nil {
				http.Error(w, "Не удалось прочитать конфигурацию", 502)
				return
			}
			c := &cfgContext{St: state, Now: now()}
			values := captureProfile(c)
			if in.Action == "capture" {
				writeJSON(w, 200, captureView(c, p, values))
				return
			}
			if in.Revision != state.Revision {
				http.Error(w, "The configuration changed since the difference was shown; review it again", 409)
				return
			}
			changed := len(captureView(c, p, values).Controls)
			if p, err = updateProfile(p.ID, values, now()); err != nil {
				profileFailure(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "profile": p.summary(), "changed": changed})
		case "preview", "apply":
			p, err := loadProfile(in.ID)
			if err != nil {
				profileFailure(w, err)
				return
			}
			state, err := readConfigState(r.Context(), run)
			if err != nil {
				http.Error(w, "Не удалось прочитать конфигурацию", 502)
				return
			}
			if in.Action == "apply" && in.Revision != state.Revision {
				http.Error(w, "The configuration changed since the difference was shown; review it again", 409)
				return
			}
			ch, pv, err := planProfile(&cfgContext{St: state, Now: now()}, state.Revision, p.Values)
			if err != nil {
				profileFailure(w, err)
				return
			}
			if in.Action == "preview" {
				writeJSON(w, 200, pv)
				return
			}
			// The masked key changes and system setting names, as the
			// Configuration Apply answers (issue #33).
			reply := map[string]any{"ok": true, "changed": []string{}, "restarted": []string{}, "changes": pv.Changes, "system": pv.System}
			if ch.Changes != nil || ch.System != nil {
				body, _ := json.Marshal(ch)
				out, err := run(r.Context(), "apply", body)
				switch {
				case errors.Is(err, errConfigStale):
					http.Error(w, "The configuration changed since the difference was shown; review it again", 409)
					return
				case err != nil:
					var e struct{ Error string }
					_ = json.Unmarshal(out, &e)
					if e.Error == "" {
						e.Error = "Apply failed"
					}
					http.Error(w, e.Error, 422)
					return
				}
				var done struct {
					Changed   []string `json:"changed"`
					Restarted []string `json:"restarted"`
					Enabled   []string `json:"enabled"`
				}
				if json.Unmarshal(out, &done) == nil {
					if done.Changed != nil {
						reply["changed"] = done.Changed
					}
					if done.Restarted != nil {
						reply["restarted"] = done.Restarted
					}
					if done.Enabled != nil {
						reply["enabled"] = done.Enabled
					}
				}
			}
			st := profileState{ID: p.ID, Name: p.Name, AppliedAt: now().UTC(), Stamp: radioConfigStamp()}
			// Remember the profile switched away from, for "Back to"; a re-apply keeps it.
			if old := readActiveProfile(); old != nil {
				st.PrevID = old.ID
				if old.ID == p.ID {
					st.PrevID = old.PrevID
				}
			}
			if err := writeActiveProfile(st); err != nil {
				reply["warning"] = "The settings were applied, but the active profile could not be recorded"
			}
			reply["profile"] = p.Name
			writeJSON(w, 200, reply)
		default:
			http.Error(w, "Unknown action", 400)
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Метод не поддерживается", 405)
	}
}
