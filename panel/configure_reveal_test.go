package main

import (
	"slices"
	"sort"
	"strings"
	"testing"
)

// CFG-01: a mode switched on in MMDVMHost Configuration reveals its section
// before anything is saved, and one Apply writes the switch and the
// section's fields together; switching it off keeps the section's keys.

func revealIDs(sections []cfgSection) []string {
	var ids []string
	for _, s := range sections {
		ids = append(ids, s.ID)
	}
	return ids
}

func revealChanges(ch configChange) []string {
	var out []string
	for file, sections := range ch.Changes {
		for section, keys := range sections {
			for key, v := range keys {
				val := "<deleted>"
				if v != nil {
					val = *v
				}
				out = append(out, file+"|"+section+"|"+key+"="+val)
			}
		}
	}
	sort.Strings(out)
	return out
}

// revealForm is what Configure.svelte posts for a page: every displayed value.
func revealForm(sections []cfgSection) cfgForm {
	f := cfgForm{}
	for _, s := range sections {
		if s.Form != "" && s.Form != "config" {
			continue
		}
		for _, row := range s.Rows {
			for _, cell := range row.Cells {
				for _, ctl := range cell.Controls {
					switch ctl.Kind {
					case "static", "button", "link":
						continue
					}
					if _, seen := f[ctl.Name]; ctl.Name != "" && !seen {
						f[ctl.Name] = ctl.Value
					}
				}
			}
		}
	}
	return f
}

func TestConfigureRevealsAModeBeforeSaving(t *testing.T) {
	all := cfgSections
	ctlEnv(t)
	cfgSections = all
	t.Cleanup(func() { cfgSections = all })
	c := &cfgContext{St: ctlBase()}
	page := buildCfgPage(c)
	if slices.Contains(revealIDs(page), "ysf") {
		t.Fatal("YSF section shown while YSF is off")
	}
	// The mode switches carry the reveal mark; Configure.svelte previews on change.
	var marked []string
	for _, row := range page[slices.IndexFunc(page, func(s cfgSection) bool { return s.ID == "mmdvmhost" })].Rows {
		for _, cell := range row.Cells {
			for _, ctl := range cell.Controls {
				if ctl.Attrs["reveal"] == "1" {
					marked = append(marked, ctl.Name)
				}
			}
		}
	}
	for _, want := range []string{"MMDVMModeDMR", "MMDVMModeFUSION", "MMDVMModeP25", "MMDVMModeYSF2DMR"} {
		if !slices.Contains(marked, want) {
			t.Errorf("%s not marked for preview: %v", want, marked)
		}
	}

	// Preview: YSF switched on in the form, nothing stored yet.
	form := revealForm(page)
	form["MMDVMModeFUSION"] = "ON"
	preview := buildCfgPage(cfgEffective(c, form))
	if !slices.Contains(revealIDs(preview), "ysf") {
		t.Fatalf("preview does not show YSF: %v", revealIDs(preview))
	}
	if c.get("mmdvmhost", "System Fusion", "Enable") != "0" || c.get("mmdvmhost", "System Fusion Network", "Enable") != "0" {
		t.Fatal("the preview changed the stored state")
	}

	// One Apply: the switch and an edited YSF field (WiresX passthrough).
	for k, v := range revealForm(preview) {
		if _, ok := form[k]; !ok {
			form[k] = v
		}
	}
	form["wiresXCommandPassthrough"] = "ON"
	ch, err := planCfgApply(c, "r1", form)
	if err != nil {
		t.Fatal(err)
	}
	got := revealChanges(ch)
	for _, want := range []string{"mmdvmhost|System Fusion|Enable=1", "mmdvmhost|System Fusion Network|Enable=1",
		"ysfgateway|General|WiresXCommandPassthrough=1"} {
		if !slices.Contains(got, want) {
			t.Errorf("Apply lacks %s:\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, line := range got {
		if strings.HasPrefix(line, "mmdvmhost|DMR") {
			t.Errorf("DMR touched: %s", line)
		}
	}

	// Without the switch the hidden YSF fields are not applied, as before.
	form["MMDVMModeFUSION"] = "OFF"
	ch, err = planCfgApply(c, "r1", form)
	if err != nil {
		t.Fatal(err)
	}
	if got := revealChanges(ch); len(got) != 0 {
		t.Fatalf("hidden section applied: %v", got)
	}
}

func TestConfigureSwitchingAModeOffKeepsItsSettings(t *testing.T) {
	all := cfgSections
	ctlEnv(t)
	cfgSections = all
	t.Cleanup(func() { cfgSections = all })
	files := ctlBaseFiles()
	files["mmdvmhost"] = strings.NewReplacer("[System Fusion]\nEnable=0", "[System Fusion]\nEnable=1",
		"[System Fusion Network]\nEnable=0", "[System Fusion Network]\nEnable=1").Replace(files["mmdvmhost"])
	c := &cfgContext{St: ctlState(files, map[string]*string{"mmdvmhost": ctlMarker("zumspotgpio"), "dstarrepeater": nil})}
	page := buildCfgPage(c)
	if !slices.Contains(revealIDs(page), "ysf") {
		t.Fatal("YSF section hidden while YSF is on")
	}
	form := revealForm(page)
	form["MMDVMModeFUSION"] = "OFF"
	if slices.Contains(revealIDs(buildCfgPage(cfgEffective(c, form))), "ysf") {
		t.Fatal("preview still shows YSF after switching it off")
	}
	ch, err := planCfgApply(c, "r1", form)
	if err != nil {
		t.Fatal(err)
	}
	got := revealChanges(ch)
	want := []string{"mmdvmhost|System Fusion Network|Enable=0", "mmdvmhost|System Fusion|Enable=0"}
	if !slices.Equal(got, want) {
		t.Fatalf("switching YSF off changed:\n%s\nwant only:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
