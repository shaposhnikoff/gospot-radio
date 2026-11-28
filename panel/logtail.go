package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Pi-Star layout: MMDVMHost and DMRGateway write daily files named after the
// UTC date (FileRotate=1), e.g. /var/log/gospot/MMDVM-2026-11-27.log.
// One poller per file follows appends and moves to the next day's file.

const (
	tailPoll  = 500 * time.Millisecond
	tailPrime = 512 << 10 // bytes read from the end of a file when attaching
)

// "M: 2026-11-27 06:19:52.211 GoDMRServer, Logged into ..."
var logStamp = regexp.MustCompile(`^[A-Z]: ([0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}) `)

type logFile struct {
	dir, root, unit string
	// file state
	path   string
	offset int64
	rest   []byte
}

func (f *logFile) name(day time.Time) string {
	return filepath.Join(f.dir, f.root+"-"+day.UTC().Format("2006-01-02")+".log")
}

// poll reads whatever was appended since the last call and hands complete
// lines to emit. On a new UTC day it finishes the old file first.
func (f *logFile) poll(now time.Time, emit func(unit, line string, at time.Time)) {
	want := f.name(now)
	if f.path != want {
		if f.path != "" {
			f.read(emit, false) // drain the previous day
		} else if prev := f.name(now.Add(-24 * time.Hour)); fileExists(prev) {
			// First attach: yesterday's tail gives history right after midnight.
			f.path, f.offset, f.rest = prev, -1, nil
			f.read(emit, true)
		}
		f.path, f.offset, f.rest = want, -1, nil
	}
	f.read(emit, f.offset < 0)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func (f *logFile) read(emit func(unit, line string, at time.Time), prime bool) {
	file, err := os.Open(f.path)
	if err != nil {
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return
	}
	size := st.Size()
	if f.offset < 0 || size < f.offset { // first attach or truncated/replaced
		f.offset, f.rest = 0, nil
		if prime && size > tailPrime {
			f.offset = size - tailPrime
		}
	}
	if size == f.offset {
		return
	}
	if _, err := file.Seek(f.offset, io.SeekStart); err != nil {
		return
	}
	chunk, err := io.ReadAll(io.LimitReader(file, size-f.offset))
	if err != nil {
		return
	}
	skipFirst := f.offset > 0 && f.rest == nil && prime
	f.offset += int64(len(chunk))
	data := append(f.rest, chunk...)
	lines := bytes.Split(data, []byte{'\n'})
	f.rest = append([]byte(nil), lines[len(lines)-1]...)
	for i, raw := range lines[:len(lines)-1] {
		if i == 0 && skipFirst {
			continue // started mid-line
		}
		line := string(bytes.TrimRight(raw, "\r"))
		m := logStamp.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		at, err := time.ParseInLocation("2006-01-02 15:04:05.000", m[1], time.UTC)
		if err != nil {
			continue
		}
		emit(f.unit, line, at)
	}
}

// followFiles feeds the same consumers as the journal follower.
func followFiles(ctx context.Context) {
	files := []*logFile{
		{dir: gospotLogDir, root: "MMDVM", unit: modemUnit},
		{dir: gospotLogDir, root: "DMRGateway", unit: masterUnit},
	}
	emit := func(unit, line string, at time.Time) {
		applyRecord(followRecord{Message: line, Unit: unit, Invocation: "file",
			Stamp: strconv.FormatInt(at.UnixMicro(), 10)}, time.Now())
	}
	for _, f := range files {
		primeLogFiles(f, time.Now())
	}
	ticker := time.NewTicker(tailPoll)
	defer ticker.Stop()
	for {
		now := time.Now()
		for _, f := range files {
			f.poll(now, emit)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// primeLogFiles reads yesterday's and today's log of f for the last modem
// banner (like the classic getDVModemFirmware()) and the last DMR master login
// event: both are written once at start-up or on reconnect, usually far before
// the tail the follower begins with. They are applied in file order.
func primeLogFiles(f *logFile, now time.Time) {
	for _, day := range []time.Time{now.Add(-24 * time.Hour), now} {
		file, err := os.Open(f.name(day))
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(file, 64<<20))
		file.Close()
		var starts []int
		if i := bytes.LastIndex(data, []byte("MMDVM protocol version")); i >= 0 {
			starts = append(starts, bytes.LastIndexByte(data[:i], '\n')+1)
		}
		if i := lastLoginLine(data); i >= 0 {
			starts = append(starts, i)
		}
		slices.Sort(starts)
		for _, start := range starts {
			line := lineAt(data, start)
			at := time.Time{}
			if m := logStamp.FindStringSubmatch(line); m != nil {
				at, _ = time.ParseInLocation("2006-01-02 15:04:05.000", m[1], time.UTC)
			}
			journal.observe(f.unit, line, at)
		}
	}
}

// lastLoginLine is the start of the last line of data that is a DMR master
// login event, or -1.
func lastLoginLine(data []byte) int {
	for end := len(data); end > 0; {
		i := bytes.LastIndex(data[:end], []byte("aster")) // master, Master
		if i < 0 {
			return -1
		}
		start := bytes.LastIndexByte(data[:i], '\n') + 1
		if line := lineAt(data, start); loginOK.MatchString(line) || loginFail.MatchString(line) {
			return start
		}
		end = start
	}
	return -1
}

// lineAt is the line of data that starts at start, without its line end.
func lineAt(data []byte, start int) string {
	end := bytes.IndexByte(data[start:], '\n')
	if end < 0 {
		end = len(data) - start
	}
	return string(bytes.TrimRight(data[start:start+end], "\r"))
}

// followRadioLogs picks the configured log source.
func followRadioLogs(ctx context.Context) {
	if radioLogSource == "journal" {
		followJournal(ctx)
		return
	}
	followFiles(ctx)
}
