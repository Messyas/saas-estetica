package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Persistence can use SQL; transport must use typed queries instead of issuing SQL itself.
func TestDependencyBoundaries(t *testing.T) {
	for _, root := range []string{"care", "identity", "catalog", "clients", "appointments", "billing", "payments", "campaigns", "messaging", "alerts", "dashboard", "platform/database", "platform/pagination", "platform/web"} {
		if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			if root != "platform/web" {
				for _, imp := range f.Imports {
					switch strings.Trim(imp.Path.Value, "\"") {
					case "net/http", "html/template", "estetica/internal/platform/web":
						t.Errorf("%s: persistence/domain must not import %s", path, imp.Path.Value)
					}
				}
			} else {
				ast.Inspect(f, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
							switch sel.Sel.Name {
							case "Exec", "ExecContext", "Query", "QueryContext", "QueryRow", "QueryRowContext":
								// URL.Query and template execution aren't database operations.
								if sel.Sel.Name != "Query" || len(call.Args) != 0 {
									t.Errorf("%s: SQL operation %s belongs in a typed persistence component", path, sel.Sel.Name)
								}
							}
						}
					}
					return true
				})
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestFinancialFormsRequireIdempotencyKey prevents regressions where any billing HTML form drops its idempotency token.
func TestFinancialFormsRequireIdempotencyKey(t *testing.T) {
	found := 0
	if err := filepath.WalkDir("platform/web/templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := string(raw)
		offset := 0
		for {
			idx := strings.Index(src[offset:], "<form ")
			if idx < 0 {
				break
			}
			start := offset + idx
			endRel := strings.Index(src[start:], "</form>")
			if endRel < 0 {
				t.Fatalf("%s unclosed <form> at offset %d", path, start)
			}
			block := src[start : start+endRel]
			offset = start + endRel + len("</form>")
			if !strings.Contains(block, `method="post"`) {
				continue
			}
			isFinancial := !strings.Contains(block, `action="/settings/payments"`) &&
				(strings.Contains(block, `action="/sales"`) ||
					strings.Contains(block, `/payments"`) ||
					strings.Contains(block, `/charges"`) ||
					strings.Contains(block, `/adjustments"`) ||
					strings.Contains(block, `/consume"`))
			if !isFinancial {
				continue
			}
			found++
			if !strings.Contains(block, `name="idempotency_key"`) {
				t.Errorf("%s financial form must include hidden name=\"idempotency_key\"", path)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if found < 4 {
		t.Fatalf("expected at least 4 financial POST forms across templates, found %d", found)
	}
}
