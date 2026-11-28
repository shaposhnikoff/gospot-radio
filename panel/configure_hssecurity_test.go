package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Issue #32: the Hotspot Security rows follow the DMR Master chosen in the
// form, before Apply (the CFG-01 preview), and one Apply writes the master
// and the typed password together; the host file's default is not written
// over it. For a BrandMeister master the field is marked for the page's
// highlight while it is empty or that default.

const (
	hsBMUK    = "44.131.4.1,passw0rd,62031,BM_2341_United_Kingdom"
	hsTGIF    = "tgif.network,passw0rd,62031,TGIF_Network"
	hsGateway = "127.0.0.1,none,62031,DMRGateway"
)

func hsRowIDs(page []cfgSection) []string {
	for _, s := range page {
		if s.ID == "dmr" {
			return dmrRowIDs(&s)
		}
	}
	return nil
}

func hsDMR(t *testing.T, page []cfgSection) *cfgSection {
	t.Helper()
	for i := range page {
		if page[i].ID == "dmr" {
			return &page[i]
		}
	}
	t.Fatal("no DMR section")
	return nil
}

// hsPreview is the form after the page's preview: the edits, plus the values
// the revealed controls show.
func hsPreview(c *cfgContext, edits cfgForm) (cfgForm, []cfgSection) {
	form := revealForm(buildCfgPage(c))
	for k, v := range edits {
		form[k] = v
	}
	preview := buildCfgPage(cfgEffective(c, form))
	for k, v := range revealForm(preview) {
		if _, ok := form[k]; !ok {
			form[k] = v
		}
	}
	return form, preview
}

func TestHotspotSecurityAppearsWithTheChosenBMMaster(t *testing.T) {
	dmrSetup(t)
	// A fresh board: the stored master is not BrandMeister and the marker has
	// no password yet.
	c := dmrMode(t, "dmrplus", nil)
	page := buildCfgPage(c)
	if slices.Contains(hsRowIDs(page), "bmHSSecurity") {
		t.Fatal("Hotspot Security shown for a DMR+ master")
	}
	if dmrControl(t, hsDMR(t, page), "dmrMasterHost").Attrs["reveal"] != "1" {
		t.Fatal("DMR Master not marked for the preview")
	}

	form, preview := hsPreview(c, cfgForm{"dmrMasterHost": hsBMUK})
	ids := hsRowIDs(preview)
	if !slices.Contains(ids, "bmHSSecurity") || !slices.Contains(ids, "bmLinks") || slices.Contains(ids, "dmrNetworkOptions") {
		t.Fatalf("preview rows for a BM master: %v", ids)
	}
	pw := dmrControl(t, hsDMR(t, preview), "bmHSSecurity")
	if pw.Kind != "password" || pw.Value != "" || pw.Attrs["required"] != "1" || pw.Attrs["defaultValue"] != "passw0rd" || pw.Attrs["hint"] == "" {
		t.Fatalf("Hotspot Security control: %+v", pw)
	}
	if c.get("mmdvmhost", "DMR Network", "Address") != "89.185.97.38" {
		t.Fatal("the preview changed the stored state")
	}

	// One Apply: the master and the typed password; the host default is not written.
	form["bmHSSecurity"] = "My-Hotspot-1"
	ch, err := planCfgApply(c, "rev", form)
	if err != nil {
		t.Fatal(err)
	}
	got := dmrFlatten(ch)
	for _, want := range []string{"mmdvmhost|DMR Network|Address=44.131.4.1", "mmdvmhost|DMR Network|Port=62031",
		`mmdvmhost|DMR Network|Password="My-Hotspot-1"`, `modem|BrandMeister|Password="My-Hotspot-1"`} {
		if !slices.Contains(got, want) {
			t.Errorf("Apply lacks %s:\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, line := range got {
		if strings.Contains(line, "passw0rd") {
			t.Errorf("host default written: %s", line)
		}
	}

	// Back to the stored master: the row goes, nothing is planned.
	form["dmrMasterHost"] = dmrControl(t, hsDMR(t, page), "dmrMasterHost").Value
	if slices.Contains(hsRowIDs(buildCfgPage(cfgEffective(c, form))), "bmHSSecurity") {
		t.Fatal("Hotspot Security still shown after choosing the DMR+ master again")
	}
	ch, err = planCfgApply(c, "rev", form)
	if err != nil {
		t.Fatal(err)
	}
	if got := dmrFlatten(ch); len(got) != 0 {
		t.Fatalf("hidden password applied: %v", got)
	}
}

func TestHotspotSecurityForTGIFAndDMRGateway(t *testing.T) {
	dmrSetup(t)
	c := dmrMode(t, "dmrplus", nil)

	// TGIF: its own row, written to [TGIF] of the marker; no BrandMeister mark.
	form, preview := hsPreview(c, cfgForm{"dmrMasterHost": hsTGIF})
	pw := dmrControl(t, hsDMR(t, preview), "tgifHSSecurity")
	if pw.Attrs["required"] != "" || slices.Contains(hsRowIDs(preview), "bmHSSecurity") {
		t.Fatalf("TGIF rows: %v %+v", hsRowIDs(preview), pw)
	}
	form["tgifHSSecurity"] = "tgif-secret"
	ch, err := planCfgApply(c, "rev", form)
	if err != nil {
		t.Fatal(err)
	}
	got := dmrFlatten(ch)
	for _, want := range []string{`modem|TGIF|Password="tgif-secret"`, `mmdvmhost|DMR Network|Password="tgif-secret"`} {
		if !slices.Contains(got, want) {
			t.Errorf("TGIF Apply lacks %s:\n%s", want, strings.Join(got, "\n"))
		}
	}

	// DMRGateway: the gateway rows with BM Hotspot Security, marked while the
	// BrandMeister network is on, against the chosen BrandMeister Master.
	form, preview = hsPreview(c, cfgForm{"dmrMasterHost": hsGateway})
	ids := hsRowIDs(preview)
	for _, want := range []string{"dmrMasterHost1", "bmHSSecurity", "dmrGatewayNet1En", "dmrMasterHost2", "dmrGatewayXlxEn"} {
		if !slices.Contains(ids, want) {
			t.Fatalf("gateway rows lack %s: %v", want, ids)
		}
	}
	s := hsDMR(t, preview)
	if dmrControl(t, s, "dmrMasterHost1").Attrs["reveal"] != "1" || dmrControl(t, s, "dmrGatewayNet1En").Attrs["reveal"] != "1" {
		t.Fatal("BrandMeister Master / Network Enable not marked for the preview")
	}
	if pw := dmrControl(t, s, "bmHSSecurity"); pw.Attrs["required"] != "1" || pw.Attrs["defaultValue"] != "passw0rd" {
		t.Fatalf("BM Hotspot Security with the BrandMeister network on: %+v", pw)
	}
	off := cfgForm{}
	for k, v := range form {
		off[k] = v
	}
	off["dmrGatewayNet1En"] = "OFF"
	if pw := dmrControl(t, hsDMR(t, buildCfgPage(cfgEffective(c, off))), "bmHSSecurity"); pw.Attrs["required"] != "" {
		t.Fatalf("BM Hotspot Security marked with the BrandMeister network off: %+v", pw)
	}
	form["bmHSSecurity"] = "gw-secret"
	ch, err = planCfgApply(c, "rev", form)
	if err != nil {
		t.Fatal(err)
	}
	got = dmrFlatten(ch)
	for _, want := range []string{"mmdvmhost|DMR Network|Address=127.0.0.1", `dmrgateway|DMR Network 1|Password="gw-secret"`} {
		if !slices.Contains(got, want) {
			t.Errorf("gateway Apply lacks %s:\n%s", want, strings.Join(got, "\n"))
		}
	}
}

func TestHotspotSecurityMarkFollowsTheStoredPassword(t *testing.T) {
	dmrSetup(t)
	// A BM master with the default in the marker: still the default.
	c := dmrMode(t, "bm", map[string]string{"marker": "[Modem]\nHardware=zumspotusb\n\n[BrandMeister]\nPassword=\"passw0rd\"\n"})
	pw := dmrControl(t, hsDMR(t, buildCfgPage(c)), "bmHSSecurity")
	if pw.Value != "passw0rd" || pw.Attrs["required"] != "1" || pw.Attrs["defaultValue"] != "passw0rd" {
		t.Fatalf("default password: %+v", pw)
	}
	// An unknown master in the form stages nothing and changes no row.
	form := revealForm(buildCfgPage(c))
	form["dmrMasterHost"] = "6.6.6.6,x,1,BM_Fake"
	if got, want := hsRowIDs(buildCfgPage(cfgEffective(c, form))), hsRowIDs(buildCfgPage(c)); !slices.Equal(got, want) {
		t.Fatalf("unknown host changed the rows: %v, want %v", got, want)
	}
	if _, err := planCfgApply(c, "rev", form); err == nil || !strings.Contains(err.Error(), "unknown host") {
		t.Fatalf("unknown host accepted: %v", err)
	}
}

// The preview answer carries the revealed row but never more than the page
// shows: a typed password is not echoed back.
func TestHotspotSecurityPreviewDoesNotEchoTheTypedPassword(t *testing.T) {
	dmrSetup(t)
	c := dmrMode(t, "dmrplus", nil)
	form := revealForm(buildCfgPage(c))
	form["dmrMasterHost"] = hsBMUK
	form["bmHSSecurity"] = "Typed-Secret-9"
	b, _ := json.Marshal(buildCfgPage(cfgEffective(c, form)))
	if strings.Contains(string(b), "Typed-Secret-9") {
		t.Fatal("preview echoes the typed password")
	}
}
