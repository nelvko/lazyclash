package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
)

func TestPackageDependencies(t *testing.T) {
	const internalImport = "github.com/nelvko/lazyclash/internal/"

	files := os.DirFS(".")
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		pkg := path.Dir(name)
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, raw, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			dependency, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			projectPackage, local := strings.CutPrefix(dependency, internalImport)
			switch {
			case businessPackage(pkg):
				if projectPackage == "i18n" || projectPackage == "cli" || projectPackage == "tui" || strings.HasPrefix(projectPackage, "tui/") || presentationFramework(dependency) {
					t.Errorf("%s imports presentation dependency %s", name, dependency)
				}
			case pkg == "tui/components" || pkg == "tui/layout" || pkg == "tui/theme":
				if local && projectPackage != "tui/layout" && projectPackage != "tui/theme" && projectPackage != "i18n" && projectPackage != "termtext" {
					t.Errorf("%s imports %s from outside the shared UI", name, dependency)
				}
			case strings.HasPrefix(pkg, "tui/pages/"):
				owner, _, _ := strings.Cut(strings.TrimPrefix(pkg, "tui/pages/"), "/")
				peer, _, _ := strings.Cut(strings.TrimPrefix(projectPackage, "tui/pages/"), "/")
				if projectPackage == "tui" || strings.HasPrefix(projectPackage, "tui/pages/") && peer != owner {
					t.Errorf("%s reaches across page ownership to %s", name, dependency)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func businessPackage(pkg string) bool {
	root, _, _ := strings.Cut(pkg, "/")
	switch root {
	case ".", "cli", "tui", "i18n", "termtext", "testfixture":
		return false
	default:
		return true
	}
}

func presentationFramework(importPath string) bool {
	switch importPath {
	case "github.com/spf13/cobra", "charm.land/bubbletea/v2", "charm.land/lipgloss/v2":
		return true
	default:
		return strings.HasPrefix(importPath, "charm.land/bubbles/")
	}
}
