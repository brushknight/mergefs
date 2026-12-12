// Package archtest checks the hexagon's import rules on every non-test Go file: the domain imports only the
// standard library; ports import the domain; the use cases (app) import the domain and the ports; adapters never
// import the use cases or another adapter. Only cmd/ wires adapters to the use cases.
package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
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
			case "app":
				if !stdlib(imp) && to != "domain" && to != "ports" {
					bad = "use cases import only the domain and the ports"
				}
			case "adapter":
				if to == "app" || to == "cmd" || (to == "adapter" && !samePkg(imp, pkg)) {
					bad = "adapters never import the use cases or another adapter"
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
