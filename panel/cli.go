package main

// gospot: the GoSpot command-line interface (CLI-01).
//
// The CLI is a client of the local GoSpot listeners, not a second
// implementation: it reads public data from the status panel
// (http://127.0.0.1:PANEL_PORT, no login) and sends every change through the
// HTTPS management API on the loopback (MANAGEMENT_PORT) with the admin
// password, so validation, revisions, the restart order, rollbacks and the
// root helpers are exactly the dashboard's. Settings come from gospot.conf
// like the other GoSpot programs (-config / --config).
//
// Started as "panel cli <args>" (the /usr/bin/gospot wrapper of the package)
// or through any executable named "gospot".

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
)

// cliEnv is everything the CLI takes from the process, so tests can replace it.
type cliEnv struct {
	ctx            context.Context
	stdin          io.Reader
	stdout, stderr io.Writer
	// stdinTTY / stdoutTTY: whether stdin and stdout are terminals.
	stdinTTY, stdoutTTY bool
	getenv              func(string) string
	now                 func() time.Time
	run                 diagRun
	statfs              func(string, *syscall.Statfs_t) error
	lookupHost          func(context.Context, string) ([]string, error)
	// readHidden reads one line from the terminal without echo.
	readHidden func() (string, error)
	// pause waits between two polls of a follow loop; false stops the loop.
	pause func(time.Duration) bool
	// editor runs $EDITOR on a file (expert edit).
	editor func(ctx context.Context, path string) error
	euid   int
}

func defaultCLIEnv() (cliEnv, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	env := cliEnv{
		ctx: ctx, stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr,
		stdinTTY: isTerminal(os.Stdin), stdoutTTY: isTerminal(os.Stdout),
		getenv: os.Getenv, now: time.Now, run: runDiagnostic, statfs: syscall.Statfs,
		lookupHost: net.DefaultResolver.LookupHost,
		readHidden: func() (string, error) { return readHiddenLine(os.Stdin) },
		euid:       os.Geteuid(),
	}
	env.pause = func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	env.editor = func(ctx context.Context, path string) error { return runEditor(ctx, env.getenv, path) }
	return env, stop
}

// cliMain is the entry point of the gospot command.
func cliMain(args []string) int {
	env, stop := defaultCLIEnv()
	defer stop()
	return runCLI(args, env)
}

type cli struct {
	env        cliEnv
	json       bool
	configPath string
	settings   settings
	mgmt       *cliManagement
}

// cliUsage is an error in the command line: exit code 2.
type cliUsage struct{ msg string }

func (e cliUsage) Error() string { return e.msg }

// errReported: the command already printed why it failed (doctor).
var errReported = errors.New("reported")

// cliOwnError is a message the CLI wrote itself from its own text and local
// facts (paths, ports, names the operator typed, local system errors), never
// from a server reply or a log line. runCLI prints it as is: the secret masker
// would take the word after "password:" in "needs the admin password: run it
// with sudo" for a secret. Server and log text stays masked.
type cliOwnError struct{ msg string }

func (e *cliOwnError) Error() string { return e.msg }

func ownf(format string, a ...any) error { return &cliOwnError{fmt.Sprintf(format, a...)} }

// cliErrorText is the message runCLI prints for err: masked unless the whole
// message is the CLI's own (a cliOwnError not wrapped with other text).
func cliErrorText(err error) string {
	var own *cliOwnError
	if errors.As(err, &own) && own.msg == err.Error() {
		return own.msg
	}
	return maskedText([]byte(err.Error()))
}

func usagef(format string, a ...any) error { return cliUsage{fmt.Sprintf(format, a...)} }

type cliCommand struct {
	name, usage, help string
	sub               []string
	run               func(c *cli, args []string) error
}

var cliCommands []cliCommand

func init() {
	cliCommands = []cliCommand{
		{"status", "status", "Board, modes, networks, modem and DMR master", nil, cliStatus},
		{"heard", "heard [-n N] [-f] [--local]", "Last heard calls (Gateway Activity; --local: Local RF Activity)", nil, cliHeard},
		{"log", "log [SOURCE] [-f] [--day YYYY-MM-DD]", "Live Logs: list the sources, show or follow one (sudo)", nil, cliLog},
		{"links", "links [--managers]", "Link state of every mode; --managers adds the link managers (sudo)", nil, cliLinks},
		{"doctor", "doctor", "One-shot diagnosis: modem, network, DNS, DMR master, host files, disk, clock, log errors", nil, cliDoctor},
		{"config", "config show [--section ID] [NAME...] | config set NAME=VALUE... [--secret NAME]...", "Configuration page controls (sudo)", []string{"show", "set"}, cliConfig},
		{"setup", "setup [--yes]", "Quick Setup in the terminal: station, modem, frequency, modes and password (sudo)", nil, cliSetup},
		{"expert", "expert get [--full] FILE [SECTION [KEY]] | expert set FILE SECTION KEY=VALUE... [--secret KEY] | expert edit FILE [--from PATH|-]", "Expert Quick Edit and Full Edit (sudo)", []string{"get", "set", "edit"}, cliExpert},
		{"css", "css show | css set SECTION KEY=VALUE... | css reset [--yes]", "Expert CSS Tool (sudo)", []string{"show", "set", "reset"}, cliCSS},
		{"keys", "keys show | keys set TARGET SECTION KEY", "Expert API Keys; the key is read from stdin (sudo)", []string{"show", "set"}, cliKeys},
		{"service", "service list | service start|stop|restart UNIT", "Radio and GoSpot services", []string{"list", "start", "stop", "restart"}, cliService},
		{"link", "link MODE TARGET [--room R] | link dstar MODULE REFLECTOR LETTER [--custom]", "Link a gateway (YSF, P25, NXDN, M17, D-Star) (sudo)", nil, cliLink},
		{"unlink", "unlink MODE | unlink dstar MODULE", "Unlink a gateway (sudo)", nil, cliUnlink},
		{"bm", "bm static [list] | bm static add|delete TG [--slot N] | bm drop dynamic|qso [--slot N] | bm key", "BrandMeister static talkgroups and API key (sudo)", []string{"static", "drop", "key"}, cliBM},
		{"tgif", "tgif static [list] | tgif static add|delete TG --slot N | tgif dynamic set TG --slot N | tgif dynamic unlink --slot N | tgif legacy link|unlink [TG] [--slot N]", "TGIF talkgroups (sudo)", []string{"static", "dynamic", "legacy"}, cliTGIF},
		{"calibrate", "calibrate [run] | calibrate status | calibrate offset HZ", "MMDVMCal session (keys from stdin) and RX offset (sudo)", []string{"run", "status", "offset"}, cliCalibrate},
		{"jitter", "jitter [brandmeister|dmrplus|hblink]", "Expert Jitter Test (sudo)", nil, cliJitter},
		{"backup", "backup [-o FILE]", "Download the configuration backup ZIP (sudo)", nil, cliBackup},
		{"restore", "restore FILE [--yes]", "Restore a configuration backup ZIP (sudo)", nil, cliRestore},
		{"update", "update [--yes] [--no-follow]", "Update host files and packages (sudo)", nil, cliUpdate},
		{"power", "power reboot|shutdown [--yes]", "Reboot or shut down the board (sudo)", []string{"reboot", "shutdown"}, cliPower},
		{"wifi", "wifi show | wifi scan | wifi add SSID [--open] | wifi remove SSID | wifi country CC | wifi up | wifi down|reset [--yes]", "Wi-Fi networks; the PSK is read from stdin (sudo)", []string{"show", "scan", "add", "remove", "country", "up", "down", "reset"}, cliWifi},
		{"factory-reset", "factory-reset [--yes]", "Reset every radio configuration to the defaults (sudo)", nil, cliFactoryReset},
		{"profiles", "profiles list | save NAME [--description D] | preview NAME | apply NAME [--yes] | update NAME [--yes] | pin NAME | unpin NAME | export NAME [-o FILE] | import FILE [--name N] | delete NAME [--yes]", "Configuration profiles (sudo)", []string{"list", "save", "preview", "apply", "update", "pin", "unpin", "export", "import", "delete"}, cliProfiles},
		{"hoseline", "hoseline TG", "BrandMeister Hoseline audio of one talkgroup to stdout (8 kHz mu-law)", nil, cliHoseline},
		{"api", "api [-X GET|POST] PATH [--data FILE|-]", "Call one GoSpot API route (/manage/... needs sudo)", nil, cliAPI},
		{"version", "version", "CLI and board versions", nil, cliVersion},
		{"completion", "completion bash|zsh", "Shell completion script", []string{"bash", "zsh"}, cliCompletion},
		{"help", "help [COMMAND]", "Show help", nil, cliHelp},
	}
}

func runCLI(args []string, env cliEnv) int {
	c := &cli{env: env, configPath: settingsPath}
	rest, err := c.globalFlags(args)
	if err == nil && len(rest) == 0 {
		c.printUsage(env.stderr)
		return 2
	}
	if err == nil {
		err = c.dispatch(rest)
	}
	if err == nil {
		return 0
	}
	var u cliUsage
	if errors.Is(err, errReported) {
		return 1
	}
	if errors.As(err, &u) {
		fmt.Fprintln(env.stderr, "gospot: "+u.msg)
		fmt.Fprintln(env.stderr, "Run 'gospot help' for usage.")
		if c.json {
			c.printJSONUnmasked(map[string]any{"error": u.msg}) // the CLI's own text
		}
		return 2
	}
	if errors.Is(err, context.Canceled) {
		err = errors.New("interrupted")
	}
	msg := cliErrorText(err)
	fmt.Fprintln(env.stderr, "gospot: "+msg)
	if c.json {
		out := map[string]any{"error": msg}
		var h *cliHTTPError
		if errors.As(err, &h) {
			out["status"] = h.Status
		}
		c.printJSONUnmasked(out) // msg is masked already where it needs to be
	}
	return 1
}

// globalFlags takes --config before the command and --json anywhere before "--".
func (c *cli) globalFlags(args []string) ([]string, error) {
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return append(rest, args[i:]...), nil
		case a == "--json":
			c.json = true
		case len(rest) == 0 && (a == "--config" || a == "-config"):
			if i+1 >= len(args) {
				return nil, usagef("--config needs a file")
			}
			i++
			c.configPath = args[i]
		case len(rest) == 0 && (strings.HasPrefix(a, "--config=") || strings.HasPrefix(a, "-config=")):
			_, c.configPath, _ = strings.Cut(a, "=")
		case len(rest) == 0 && (a == "-h" || a == "--help"):
			rest = append(rest, "help")
		case len(rest) == 0 && strings.HasPrefix(a, "-"):
			name, _, _ := strings.Cut(a, "=") // never echo a value typed after "="
			return nil, usagef("unknown option %s", name)
		default:
			rest = append(rest, a)
		}
	}
	return rest, nil
}

func (c *cli) dispatch(args []string) error {
	for _, cmd := range cliCommands {
		if cmd.name == args[0] {
			if len(args) > 1 && (args[1] == "-h" || args[1] == "--help") {
				return cliHelp(c, args[:1])
			}
			return cmd.run(c, args[1:])
		}
	}
	return usagef("unknown command %q", args[0])
}

func (c *cli) printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: gospot [--json] [--config FILE] COMMAND [ARGS]")
	fmt.Fprintln(w, "\nCommands:")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, cmd := range cliCommands {
		fmt.Fprintf(tw, "  %s\t%s\n", cmd.name, cmd.help)
	}
	tw.Flush()
	fmt.Fprintln(w, "\nCommands marked (sudo) use the HTTPS management API with the admin password")
	fmt.Fprintln(w, "and must run as root. Secrets are read from stdin or a prompt, never from arguments.")
	fmt.Fprintln(w, "Exit codes: 0 ok, 1 failure, 2 usage.")
}

func cliHelp(c *cli, args []string) error {
	if len(args) == 0 {
		c.printUsage(c.env.stdout)
		return nil
	}
	for _, cmd := range cliCommands {
		if cmd.name == args[0] {
			fmt.Fprintf(c.env.stdout, "Usage: gospot %s\n\n%s\n", cmd.usage, cmd.help)
			return nil
		}
	}
	return usagef("unknown command %q", args[0])
}

// load reads gospot.conf once and validates it like the services do.
func (c *cli) load() error {
	if c.settings != nil {
		return nil
	}
	s, err := readSettings(c.configPath)
	if err != nil {
		return fmt.Errorf("settings %s: %v", c.configPath, err)
	}
	if err := applySettings(s); err != nil {
		return fmt.Errorf("settings %s: %v", c.configPath, err)
	}
	c.settings = s
	return nil
}

// --- Command line parsing ------------------------------------------------------

// cliArgs is a small option parser: options may come before, between or after
// the positional arguments; "--" ends the options.
type cliArgs struct {
	bools  map[string]*bool
	values map[string]*string
	multi  map[string]*[]string
}

func newArgs() *cliArgs {
	return &cliArgs{bools: map[string]*bool{}, values: map[string]*string{}, multi: map[string]*[]string{}}
}

func (a *cliArgs) flag(names ...string) *bool {
	b := new(bool)
	for _, n := range names {
		a.bools[n] = b
	}
	return b
}

func (a *cliArgs) value(names ...string) *string {
	s := new(string)
	for _, n := range names {
		a.values[n] = s
	}
	return s
}

func (a *cliArgs) list(names ...string) *[]string {
	l := new([]string)
	for _, n := range names {
		a.multi[n] = l
	}
	return l
}

func (a *cliArgs) parse(args []string) ([]string, error) {
	var pos []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(pos, args[i+1:]...), nil
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" || isNumber(arg) {
			pos = append(pos, arg)
			continue
		}
		name, val, hasVal := strings.Cut(arg, "=")
		if b, ok := a.bools[name]; ok {
			if hasVal {
				return nil, usagef("%s takes no value", name)
			}
			*b = true
			continue
		}
		s, single := a.values[name]
		l, many := a.multi[name]
		if !single && !many {
			return nil, usagef("unknown option %s", name)
		}
		if !hasVal {
			if i+1 >= len(args) {
				return nil, usagef("%s needs a value", name)
			}
			i++
			val = args[i]
		}
		if single {
			*s = val
		} else {
			*l = append(*l, val)
		}
	}
	return pos, nil
}

func isNumber(s string) bool {
	if len(s) < 2 || s[0] != '-' {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func wantArgs(pos []string, low, high int, usage string) error {
	if len(pos) < low || (high >= 0 && len(pos) > high) {
		return usagef("usage: gospot %s", usage)
	}
	return nil
}

// --- Output ----------------------------------------------------------------------

func (c *cli) printJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintln(c.env.stderr, "gospot: cannot encode the reply")
		return
	}
	var generic any
	if json.Unmarshal(b, &generic) == nil {
		v = cliMask(generic)
	}
	out, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprintln(c.env.stdout, string(out))
}

// printJSONUnmasked prints a document whose strings need no masking (an error
// message cliErrorText already masked, or the CLI's own usage text).
func (c *cli) printJSONUnmasked(v any) {
	out, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprintln(c.env.stdout, string(out))
}

// printJSONLine writes one compact JSON object (follow modes).
func (c *cli) printJSONLine(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	var generic any
	if json.Unmarshal(b, &generic) == nil {
		b, _ = json.Marshal(cliMask(generic))
	}
	fmt.Fprintln(c.env.stdout, string(b))
}

func (c *cli) printf(format string, a ...any) { fmt.Fprintf(c.env.stdout, format, a...) }

// table prints aligned columns; the first row is the header.
func (c *cli) table(rows [][]string) {
	tw := tabwriter.NewWriter(c.env.stdout, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

// pairs prints "label  value" lines aligned.
func (c *cli) pairs(rows [][2]string) {
	tw := tabwriter.NewWriter(c.env.stdout, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\n", r[0], r[1])
	}
	tw.Flush()
}

func (c *cli) note(format string, a ...any) { fmt.Fprintf(c.env.stderr, format+"\n", a...) }

// --- Secrets ---------------------------------------------------------------------

// cliSecretName: keys whose values the CLI never prints (the profile
// preview's pattern, plus "pass" for the DAPNET PASS key).
var cliSecretName = regexp.MustCompile(`(?i)pass|psk|secret|token|key|auth|credential`)

// cliMask replaces secret values in a decoded JSON document: string values of
// secret-looking object keys, the second item of ["<secret key>", "value"]
// pairs (Expert sections), the value of password controls (Configuration
// page) and the CSRF token.
func cliMask(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		password := t["kind"] == "password"
		for k, val := range t {
			s, isString := val.(string)
			switch {
			case isString && s != "" && (k == "csrf" || (cliSecretName.MatchString(k) && !keyName(t, k)) || (password && k == "value")):
				out[k] = profileMasked
			default:
				out[k] = cliMask(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		if len(t) == 2 {
			if k, ok := t[0].(string); ok && cliSecretName.MatchString(k) {
				if s, ok := t[1].(string); ok {
					out[0] = k
					out[1] = maskValue(s)
					return out
				}
			}
		}
		for i, val := range t {
			out[i] = cliMask(val)
		}
		return out
	case string:
		return maskedText([]byte(t))
	}
	return v
}

// keyName: "key" names a file key (profile preview changes), not a secret.
func keyName(obj map[string]any, k string) bool {
	_, section := obj["section"]
	_, file := obj["file"]
	return k == "key" && (section || file)
}

func maskValue(s string) string {
	if s == "" {
		return ""
	}
	return profileMasked
}

// readSecret reads a secret: hidden from a terminal (twice with confirm), else
// the first line of stdin. It never appears in arguments or output.
func (c *cli) readSecret(what string, confirm, allowEmpty bool) (string, error) {
	var v string
	if c.env.stdinTTY {
		fmt.Fprintf(c.env.stderr, "%s: ", what)
		s, err := c.env.readHidden()
		fmt.Fprintln(c.env.stderr)
		if err != nil {
			return "", ownf("cannot read the %s: %v", what, err)
		}
		if confirm {
			fmt.Fprintf(c.env.stderr, "%s again: ", what)
			again, err := c.env.readHidden()
			fmt.Fprintln(c.env.stderr)
			if err != nil {
				return "", ownf("cannot read the %s: %v", what, err)
			}
			if again != s {
				return "", ownf("the two %s entries do not match", what)
			}
		}
		v = s
	} else {
		line, err := readLine(c.env.stdin, 8192)
		if err != nil && !(errors.Is(err, io.EOF) && line != "") {
			if errors.Is(err, io.EOF) && allowEmpty {
				return "", nil
			}
			return "", ownf("cannot read the %s from stdin", what)
		}
		v = line
	}
	if v == "" && !allowEmpty {
		return "", ownf("empty %s", what)
	}
	return v, nil
}

// readLine reads one line (without the line end) of at most limit bytes.
func readLine(r io.Reader, limit int) (string, error) {
	var b strings.Builder
	one := make([]byte, 1)
	for b.Len() <= limit {
		n, err := r.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return strings.TrimSuffix(b.String(), "\r"), nil
			}
			b.WriteByte(one[0])
			continue
		}
		if err != nil {
			return strings.TrimSuffix(b.String(), "\r"), err
		}
	}
	return "", errors.New("line too long")
}

// confirm asks before a destructive action unless --yes was given.
func (c *cli) confirm(yes bool, question, word string) error {
	if yes {
		return nil
	}
	if !c.env.stdinTTY {
		return usagef("%s: add --yes to confirm (stdin is not a terminal)", question)
	}
	fmt.Fprintf(c.env.stderr, "%s Type %s to continue: ", question, word)
	line, err := readLine(c.env.stdin, 256)
	if err != nil && line == "" {
		return errors.New("cancelled")
	}
	if strings.TrimSpace(line) != word {
		return errors.New("cancelled")
	}
	return nil
}

// --- Shell completion ------------------------------------------------------------

func cliCompletion(c *cli, args []string) error {
	if err := wantArgs(args, 1, 1, "completion bash|zsh"); err != nil {
		return err
	}
	var names []string
	subs := map[string][]string{}
	for _, cmd := range cliCommands {
		names = append(names, cmd.name)
		if len(cmd.sub) > 0 {
			subs[cmd.name] = cmd.sub
		}
	}
	keys := make([]string, 0, len(subs))
	for k := range subs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	switch args[0] {
	case "bash":
		c.printf("# bash completion for gospot: source <(gospot completion bash)\n_gospot() {\n")
		c.printf("  local cur=${COMP_WORDS[COMP_CWORD]}\n  if [ \"$COMP_CWORD\" -eq 1 ]; then\n")
		c.printf("    COMPREPLY=($(compgen -W '%s --json --config' -- \"$cur\")); return\n  fi\n", strings.Join(names, " "))
		c.printf("  if [ \"$COMP_CWORD\" -eq 2 ]; then\n    case ${COMP_WORDS[1]} in\n")
		for _, k := range keys {
			c.printf("      %s) COMPREPLY=($(compgen -W '%s' -- \"$cur\")) ;;\n", k, strings.Join(subs[k], " "))
		}
		c.printf("      help) COMPREPLY=($(compgen -W '%s' -- \"$cur\")) ;;\n", strings.Join(names, " "))
		c.printf("    esac\n  fi\n}\ncomplete -F _gospot gospot\n")
	case "zsh":
		c.printf("#compdef gospot\n# zsh completion for gospot: source <(gospot completion zsh)\n_gospot() {\n")
		c.printf("  if (( CURRENT == 2 )); then\n    compadd -- %s --json --config\n", strings.Join(names, " "))
		c.printf("  elif (( CURRENT == 3 )); then\n    case ${words[2]} in\n")
		for _, k := range keys {
			c.printf("      %s) compadd -- %s ;;\n", k, strings.Join(subs[k], " "))
		}
		c.printf("      help) compadd -- %s ;;\n", strings.Join(names, " "))
		c.printf("    esac\n  fi\n}\nif [ \"$funcstack[1]\" = \"_gospot\" ]; then _gospot \"$@\"; else compdef _gospot gospot; fi\n")
	default:
		return usagef("usage: gospot completion bash|zsh")
	}
	return nil
}

// --- Small helpers -----------------------------------------------------------------

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func joinOr(list []string, none string) string {
	if len(list) == 0 {
		return none
	}
	return strings.Join(list, ", ")
}

func fmtNum(p *float64, unit string) string {
	if p == nil {
		return "-"
	}
	return strconv.FormatFloat(math.Round(*p*10)/10, 'f', -1, 64) + unit
}

// cliKeyValue splits KEY=VALUE.
func cliKeyValue(arg string) (string, string, error) {
	k, v, ok := strings.Cut(arg, "=")
	if !ok || k == "" {
		return "", "", usagef("expected KEY=VALUE, got %q", arg)
	}
	return k, v, nil
}

func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, s) })
}
