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
	for _, root := range []string{"identity", "catalog", "clients", "appointments", "billing", "campaigns", "messaging", "alerts", "dashboard", "platform/database", "platform/pagination", "platform/web"} {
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

// TestFinancialFormsRequireIdempotencyKey prevents regressions where a billing HTML form drops its idempotency token.
func TestFinancialFormsRequireIdempotencyKey(t *testing.T) {
	checks := []struct {
		file   string
		action string
	}{
		{"platform/web/templates/pages/billing.html", `action="/sales"`},
		{"platform/web/templates/pages/sale_detail.html", `/payments"`},
		{"platform/web/templates/pages/sale_detail.html", `/adjustments"`},
		{"platform/web/templates/pages/sale_detail.html", `/consume"`},
	}
	for _, tc := range checks {
		raw, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		src := string(raw)
		idx := strings.Index(src, tc.action)
		if idx < 0 {
			t.Fatalf("%s missing financial form %s", tc.file, tc.action)
		}
		end := strings.Index(src[idx:], "</form>")
		if end < 0 {
			t.Fatalf("%s unclosed form %s", tc.file, tc.action)
		}
		block := src[idx : idx+end]
		if !strings.Contains(block, `name="idempotency_key"`) {
			t.Errorf("%s form %s must include hidden name=\"idempotency_key\"", tc.file, tc.action)
		}
	}
}
