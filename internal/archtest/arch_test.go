// Package archtest checks the hexagon's import rules on every non-test Go file: the domain imports only the
// standard library; ports import the domain; the use cases (app) import the domain and the ports; adapters never
// import the use cases or another adapter. Only cmd/ wires adapters to the use cases.
//
// Inside the ports, the CQRS split: one package per command (ports/in/commands/<use case>) and per query
// (ports/in/queries/<use case>), each importing only the standard library, the domain and the shapes in ports/in,
// never another use case; the outbound ports never import the inbound ones; the REST and MCP adapters never reach
// the outbound ports. Every use case package is in the bundle (ports/in/usecases).
package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const mod = "github.com/brushknight/mergefs/"

func layer(pkg string) string {
	switch {
	case strings.HasPrefix(pkg, mod+"internal/domain"):
		return "domain"
	case strings.HasPrefix(pkg, mod+"internal/ports"):
		return "ports"
	case strings.HasPrefix(pkg, mod+"internal/app"):
		return "app"
	case strings.HasPrefix(pkg, mod+"internal/adapters/"):
		return "adapter"
	case strings.HasPrefix(pkg, mod+"cmd/"):
		return "cmd"
	}
	return ""
}

func stdlib(imp string) bool { return !strings.Contains(strings.SplitN(imp, "/", 2)[0], ".") }

func TestImports(t *testing.T) {
	root, _ := filepath.Abs("../..")
	checked := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == "web" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(p))
		pkg := mod + filepath.ToSlash(rel)
		from := layer(pkg)
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked++
		for _, is := range f.Imports {
			imp, _ := strconv.Unquote(is.Path.Value)
			to := layer(imp)
			bad := ""
			switch from {
			case "domain":
				if !stdlib(imp) {
					bad = "the domain imports only the standard library"
				}
			case "ports":
				if !stdlib(imp) && to != "domain" && to != "ports" {
					bad = "ports import only the domain"
				}
				if bad == "" {
					bad = portRule(pkg, imp)
				}
			case "app":
				if !stdlib(imp) && to != "domain" && to != "ports" {
					bad = "use cases import only the domain and the ports"
				}
			case "adapter":
				if to == "app" || to == "cmd" || (to == "adapter" && !samePkg(imp, pkg)) {
					bad = "adapters never import the use cases or another adapter"
				}
				if driving(pkg) && strings.HasPrefix(imp, mod+"internal/ports/out") {
					bad = "the REST and MCP adapters call use cases only, never the outbound ports"
				}
			}
			if bad != "" {
				t.Errorf("%s imports %s: %s", filepath.ToSlash(rel)+"/"+filepath.Base(p), imp, bad)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 10 {
		t.Fatalf("only %d files checked", checked)
	}
}

func samePkg(imp, pkg string) bool { return imp == pkg || strings.HasPrefix(imp, pkg+"/") }

const (
	portsIn  = mod + "internal/ports/in"
	commands = portsIn + "/commands/"
	queries  = portsIn + "/queries/"
	bundle   = portsIn + "/usecases"
)

func useCase(pkg string) bool {
	return strings.HasPrefix(pkg, commands) || strings.HasPrefix(pkg, queries)
}

func driving(pkg string) bool {
	return pkg == mod+"internal/adapters/http" || pkg == mod+"internal/adapters/mcp"
}

// portRule is the CQRS split inside the ports.
func portRule(pkg, imp string) string {
	switch {
	case strings.HasPrefix(pkg, mod+"internal/ports/out") && strings.HasPrefix(imp, portsIn):
		return "the outbound ports never import the inbound ones"
	case useCase(pkg) && strings.HasPrefix(imp, mod+"internal/ports") && imp != portsIn:
		return "a command or query imports only the domain and the shapes in ports/in, never another use case"
	case pkg == portsIn && strings.HasPrefix(imp, mod+"internal/ports"):
		return "ports/in (the shared shapes) imports no other port"
	}
	return ""
}

// TestEveryUseCaseIsBundled: each command and query package is in ports/in/usecases, so it has a handler field
// (app's own test checks that every field is set).
func TestEveryUseCaseIsBundled(t *testing.T) {
	root, _ := filepath.Abs("../..")
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, "internal/ports/in/usecases/usecases.go"), nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	bundled := map[string]bool{}
	for _, is := range f.Imports {
		imp, _ := strconv.Unquote(is.Path.Value)
		bundled[imp] = true
	}
	n := 0
	for _, kind := range []string{"commands", "queries"} {
		dirs, err := os.ReadDir(filepath.Join(root, "internal/ports/in", kind))
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range dirs {
			if !d.IsDir() {
				continue
			}
			n++
			if p := portsIn + "/" + kind + "/" + d.Name(); !bundled[p] {
				t.Errorf("%s is not in the use case bundle", p)
			}
		}
	}
	if n < 10 {
		t.Fatalf("only %d use cases found", n)
	}
}
