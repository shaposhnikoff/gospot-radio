package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// File logging of the radio programs GoSpot reads (issue #26). The programs
// of the LOG_SOURCES file sources (MMDVMHost, DMRGateway, YSFGateway, ...)
// write their daily file only with [Log] FileLevel of 1 or more: the MMDVM
// Log.cpp of every g4klx program opens no file at level 0, and a missing key
// is 0 (Conf.cpp). They write into [Log] FilePath; GoSpot reads GOSPOT_LOG_DIR.
//
// Policy: GoSpot never turns an explicit FileLevel=0 back on by itself. The
// shipped defaults (gospot-defaults.zip) and Configuration give a missing
// key FileLevel=1, the one-time package migration (gospot-configure log-levels,
// run once by the gospot postinst) turns the 0s and missing keys of earlier
// boards into 1, and from then on a 0 is the administrator's choice: gospot
// doctor warns and Live Logs says so.

// logLevelIssue describes why the radio configuration at path makes its
// program write no log GoSpot can read, or "" when it logs (or when the file
// cannot be read or has no [Log] section: the D-Star daemons log by their own
// rules). The text names no path: Live Logs shows it in the browser.
func logLevelIssue(path string) (issue string, readable bool) {
	if radioLogSource != "files" {
		return "", true // the programs log to journald (RADIO_LOG_SOURCE=journal)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	d := parseINI(io.LimitReader(f, 1<<20))
	f.Close()
	sec, ok := d["Log"]
	if !ok {
		return "", true
	}
	level, set := sec["FileLevel"]
	n, err := strconv.Atoi(strings.TrimSpace(level))
	switch {
	case !set:
		return "file logging is off (no [Log] FileLevel)", true
	case err != nil || n < 1:
		return "file logging is off ([Log] FileLevel=" + strings.TrimSpace(level) + ")", true
	}
	if p := strings.TrimSpace(sec["FilePath"]); p == "" || filepath.Clean(p) != filepath.Clean(gospotLogDir) {
		return "logs outside the GoSpot log directory ([Log] FilePath)", true
	}
	return "", true
}

// logSourceConf is the radio configuration of a file source: CONF_<ID> of
// gospot.conf (ysfgateway -> CONF_YSFGATEWAY), or "" when there is none.
func logSourceConf(s settings, id string) string {
	p, err := s.abs("CONF_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")))
	if err != nil {
		return ""
	}
	return p
}

type logLevelProblem struct {
	Label, Issue string
}

// radioLogLevelProblems checks the file sources whose service is enabled or
// running (an unused gateway's configuration is not a problem); without an
// answer from systemctl every source with a configuration is checked.
// unreadable counts the configurations this user may not read.
func radioLogLevelProblems(ctx context.Context, run diagRun) (problems []logLevelProblem, checked, unreadable int) {
	var units []string
	for _, src := range logSources {
		if src.Kind == logSourceFile && src.Conf != "" && src.Unit != "" && !slices.Contains(units, src.Unit) {
			units = append(units, src.Unit)
		}
	}
	inUse := map[string]bool{}
	answered := false
	if len(units) > 0 {
		for _, verb := range []string{"is-enabled", "is-active"} {
			sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			out, _ := run(sctx, "systemctl", append([]string{verb}, units...)...)
			cancel()
			lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
			if len(lines) != len(units) {
				continue
			}
			answered = true
			for i, u := range units {
				switch strings.TrimSpace(lines[i]) {
				case "enabled", "enabled-runtime", "active", "activating", "reloading":
					inUse[u] = true
				}
			}
		}
	}
	for _, src := range logSources {
		if src.Kind != logSourceFile || src.Conf == "" {
			continue
		}
		if _, err := os.Stat(src.Conf); err != nil {
			continue
		}
		if answered && src.Unit != "" && !inUse[src.Unit] {
			continue
		}
		issue, readable := logLevelIssue(src.Conf)
		if !readable {
			unreadable++
			continue
		}
		checked++
		if issue != "" {
			problems = append(problems, logLevelProblem{Label: src.Label, Issue: issue})
		}
	}
	return problems, checked, unreadable
}

// Configuration: with RADIO_LOG_SOURCE=files, any Apply that writes radio
// configuration gives each program GoSpot reads [Log] FileLevel=1 when its
// [Log] names a FilePath but no level (the program would write no log). A
// stored value, 0 included, is kept; a file without FilePath (an upstream
// layout logging to journald) is left alone. The section shows nothing; it
// exists for EveryWrite.
func init() {
	registerCfgSection(cfgSectionImpl{ID: "log-levels", Order: 1000,
		Build: func(*cfgContext) *cfgSection { return nil },
		EveryWrite: func(c *cfgContext, p *cfgPlan) {
			for _, src := range logSources {
				if src.Kind != logSourceFile || !c.has(src.ID) {
					continue
				}
				if radioLogSource == "files" && p.value(src.ID, "Log", "FilePath") != "" &&
					dsyMissing(c, p, src.ID, "Log", "FileLevel") {
					p.set(src.ID, "Log", "FileLevel", "1")
				}
			}
		}})
}
