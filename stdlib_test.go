package configvalidator_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const moduleInternalPrefix = "github.com/bowerbird-si/laravel-go-config-validator/internal/"

// TestCoreUsesStdlibOnly ensures the root configvalidator package and its
// internal helpers have zero third-party or Laravel framework dependencies so
// the core stays framework-free and builds on GOARCH=386.
func TestCoreUsesStdlibOnly(t *testing.T) {
	fset := token.NewFileSet()
	for _, dir := range []string{".", filepath.Join("internal", "redact")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			full := filepath.Join(dir, name)
			file, err := parser.ParseFile(fset, full, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", full, err)
			}
			for _, imp := range file.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if strings.HasPrefix(p, moduleInternalPrefix) {
					continue
				}
				if strings.Contains(p, ".") {
					t.Errorf("%s imports non-stdlib package %q", full, p)
				}
			}
		}
	}
}
