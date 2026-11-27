package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"time"
)

type diagnosticRule struct {
	pattern, state, detail string
}

var modemRules = []diagnosticRule{
	{`MMDVM protocol version: [0-9]+, description:|The modem is answering again`, "up", "Модем ответил на запрос MMDVMHost."},
	{`Cannot open the modem device|No response from the modem|No reply from the modem|The MMDVM is not responding|Error when reading from the modem|Received a NAK to the SET_[A-Z0-9_]+ command from the modem|MMDVM protocol version: [0-9]+, unsupported|Closing the MMDVM`, "down", "MMDVMHost сообщил об ошибке или закрытии модема."},
	{`Opening the MMDVM`, "unknown", "Модем открывается; ответ ещё не подтверждён."},
}

// Only accept application events at the beginning of a log record, not arbitrary
// text embedded in an ID lookup, MQTT payload, configuration value, etc.
const eventPrefix = `^([A-Z]: [0-9-]+ [0-9:.]+ +)?`

type diagnosticSpec struct {
	matchers []*regexp.Regexp
	rules    []diagnosticRule
}

func diagnosticFor(rules []diagnosticRule) diagnosticSpec {
	s := diagnosticSpec{rules: rules}
	for _, r := range rules {
		s.matchers = append(s.matchers, regexp.MustCompile(eventPrefix+"("+r.pattern+")"))
	}
	return s
}

// The modem events of MMDVMHost's log that /api/status reports.
var modemDiagnostic = diagnosticFor(modemRules)

type diagOutput struct{ buf bytes.Buffer }

func (b *diagOutput) Write(p []byte) (int, error) {
	if len(p) > 64*1024-b.buf.Len() {
		return 0, errors.New("diagnostic output too large")
	}
	return b.buf.Write(p)
}

type diagRun func(context.Context, string, ...string) ([]byte, error)

func runDiagnostic(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 200 * time.Millisecond
	var buf diagOutput
	cmd.Stdout = &buf
	err := cmd.Run()
	return buf.buf.Bytes(), err
}
