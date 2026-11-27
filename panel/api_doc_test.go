package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The API reference (docs/API.md, docs/API.ru.md, API-01) must describe every
// route the binary serves. The routes are read from the source, not from a
// list kept by hand:
//
//   - patterns of mux.Handle / mux.HandleFunc ("GET /api/dashboard", "/{$}");
//   - string values starting with "/" in switch cases, in == / != comparisons
//     and as map keys (the wizard dispatch, the operator switch, the classic
//     redirects), constants included (liveLogPath + "/download");
//   - the Expert editors: quickEditFiles and fullEditFiles keys and the names
//     serveExpert compares, under /manage/api/expert/.
//
// A route counts as documented when an inline code span of the document holds
// its path (`/manage/api/system`, `GET /manage/api/system`,
// `/manage/api/livelog?source=<id>`). Both languages must give the same set of
// route headings, and a heading may not name a route the code does not serve
// (templates such as `/manage/api/expert/{file}` excepted).

var apiDocs = [...]string{"../docs/API.md", "../docs/API.ru.md"}

// apiNotRoutes are slash-prefixed strings in comparisons that are not served paths.
var apiNotRoutes = map[string]bool{
	"/dev/modem": true, // configure_control.go: the Nextion port value
}

var apiRoutePath = regexp.MustCompile(`^/[A-Za-z0-9_.{}$/-]*$`)

// servedRoutes returns every route path found in the package's non-test sources.
func servedRoutes(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}

	// String constants, resolved through identifiers and + concatenation.
	consts := map[string]ast.Expr{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if d, ok := n.(*ast.GenDecl); ok && d.Tok == token.CONST {
				for _, spec := range d.Specs {
					vs := spec.(*ast.ValueSpec)
					for i, id := range vs.Names {
						if i < len(vs.Values) {
							consts[id.Name] = vs.Values[i]
						}
					}
				}
			}
			return true
		})
	}
	var value func(e ast.Expr, depth int) (string, bool)
	value = func(e ast.Expr, depth int) (string, bool) {
		if depth > 8 {
			return "", false
		}
		switch e := e.(type) {
		case *ast.BasicLit:
			if e.Kind != token.STRING {
				return "", false
			}
			s, err := strconv.Unquote(e.Value)
			return s, err == nil
		case *ast.Ident:
			if c, ok := consts[e.Name]; ok {
				return value(c, depth+1)
			}
		case *ast.BinaryExpr:
			if e.Op == token.ADD {
				a, ok1 := value(e.X, depth+1)
				b, ok2 := value(e.Y, depth+1)
				return a + b, ok1 && ok2
			}
		case *ast.ParenExpr:
			return value(e.X, depth+1)
		}
		return "", false
	}

	seen := map[string]bool{}
	add := func(p string) {
		if apiRoutePath.MatchString(p) && !apiNotRoutes[p] {
			seen[p] = true
		}
	}
	addValue := func(e ast.Expr) {
		if s, ok := value(e, 0); ok && strings.HasPrefix(s, "/") {
			add(s)
		}
	}
	mapKeys := func(e ast.Expr) []string {
		lit, ok := e.(*ast.CompositeLit)
		if !ok {
			return nil
		}
		var keys []string
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if s, ok := value(kv.Key, 0); ok {
					keys = append(keys, s)
				}
			}
		}
		return keys
	}
	const expert = "/manage/api/expert/"
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Handle" || sel.Sel.Name == "HandleFunc") && len(n.Args) == 2 {
					if s, ok := value(n.Args[0], 0); ok {
						if _, rest, found := strings.Cut(s, " "); found {
							s = rest // "GET /api/dashboard"
						}
						add(strings.TrimSuffix(s, "{$}"))
					}
				}
			case *ast.CaseClause:
				for _, e := range n.List {
					addValue(e)
				}
			case *ast.BinaryExpr:
				if n.Op == token.EQL || n.Op == token.NEQ {
					addValue(n.X)
					addValue(n.Y)
				}
			case *ast.CompositeLit:
				if _, ok := n.Type.(*ast.MapType); ok {
					for _, k := range mapKeys(n) {
						if strings.HasPrefix(k, "/") {
							add(k)
						}
					}
				}
			case *ast.ValueSpec:
				for i, id := range n.Names {
					if i >= len(n.Values) {
						continue
					}
					switch id.Name {
					case "quickEditFiles":
						for _, k := range mapKeys(n.Values[i]) {
							add(expert + k)
						}
					case "fullEditFiles":
						for _, k := range mapKeys(n.Values[i]) {
							add(expert + "full/" + k)
						}
					}
				}
			case *ast.FuncDecl:
				if n.Name.Name != "serveExpert" {
					return true
				}
				ast.Inspect(n.Body, func(m ast.Node) bool {
					if b, ok := m.(*ast.BinaryExpr); ok && b.Op == token.EQL {
						if id, ok := b.X.(*ast.Ident); ok && id.Name == "name" {
							if s, ok := value(b.Y, 0); ok {
								add(expert + s)
							}
						}
					}
					return true
				})
			}
			return true
		})
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

var (
	mdFence    = regexp.MustCompile("^\\s*(```|~~~)")
	mdHeading  = regexp.MustCompile(`^#{2,6}\s`)
	mdCodeSpan = regexp.MustCompile("`([^`\n]+)`")
)

// docPaths returns the paths named in inline code spans outside fenced code,
// and separately those named in headings.
func docPaths(text string) (all, headings map[string]bool) {
	all, headings = map[string]bool{}, map[string]bool{}
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if mdFence.MatchString(line) {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		heading := mdHeading.MatchString(line)
		for _, m := range mdCodeSpan.FindAllStringSubmatch(line, -1) {
			for _, field := range strings.Fields(m[1]) {
				if i := strings.Index(field, "://"); i >= 0 {
					j := strings.IndexByte(field[i+3:], '/')
					if j < 0 {
						continue
					}
					field = field[i+3+j:]
				}
				if !strings.HasPrefix(field, "/") {
					continue
				}
				if i := strings.IndexAny(field, "?#"); i >= 0 {
					field = field[:i]
				}
				field = strings.TrimRight(field, ",;:)")
				if field == "" {
					continue
				}
				all[field] = true
				if heading {
					headings[field] = true
				}
			}
		}
	}
	return all, headings
}

func TestAPIReferenceComplete(t *testing.T) {
	routes := servedRoutes(t)
	// Guard the extractor itself: these routes exist on every listener.
	for _, must := range []string{"/", "/api/dashboard", "/api/last_heard.php", "/health", "/runtime.json",
		"/manage/", "/manage/api/system", "/manage/api/livelog/download", "/manage/api/log/download",
		"/manage/api/expert/mmdvmhost", "/manage/api/expert/full/cron", "/manage/api/expert/css", "/admin/configure.php"} {
		if !slices.Contains(routes, must) {
			t.Fatalf("route extractor lost %s; found %v", must, routes)
		}
	}
	served := map[string]bool{}
	for _, r := range routes {
		served[r] = true
	}
	var headingSets [len(apiDocs)]map[string]bool
	for i, doc := range apiDocs {
		b, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		all, headings := docPaths(string(b))
		headingSets[i] = headings
		for _, r := range routes {
			if !all[r] {
				t.Errorf("%s does not document %s (name it in a code span, e.g. `GET %s`)", doc, r, r)
			}
		}
		for h := range headings {
			if !served[h] && !strings.Contains(h, "{") {
				t.Errorf("%s has a heading for %s, which the code does not serve", doc, h)
			}
		}
	}
	for h := range headingSets[0] {
		if !headingSets[1][h] {
			t.Errorf("%s has a heading for %s; %s does not", apiDocs[0], h, apiDocs[1])
		}
	}
	for h := range headingSets[1] {
		if !headingSets[0][h] {
			t.Errorf("%s has a heading for %s; %s does not", apiDocs[1], h, apiDocs[0])
		}
	}
}

func TestAPIDocPaths(t *testing.T) {
	all, headings := docPaths("### `GET /manage/api/system`, `/x/y`\n\nSee `https://<board>:8788/manage/api/livelog?source=dmrgateway` and `/a,`.\n" +
		"```sh\ncurl `/not/counted`\n```\n| `POST /manage/api/power` |")
	for _, p := range []string{"/manage/api/system", "/x/y", "/manage/api/livelog", "/a", "/manage/api/power"} {
		if !all[p] {
			t.Errorf("missing %s in %v", p, all)
		}
	}
	if all["/not/counted"] || !headings["/manage/api/system"] || headings["/manage/api/power"] {
		t.Errorf("fenced or heading handling wrong: all=%v headings=%v", all, headings)
	}
}

func TestServedRoutesList(t *testing.T) {
	for _, r := range servedRoutes(t) {
		t.Log(r)
	}
}
