package i18n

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

// verbs are a format's directives, in the order they take their arguments.
var verbs = regexp.MustCompile(`%[-+# 0]*[0-9]*(\.[0-9]+)?[a-zA-Z]`)

// A text wrapped in T with no Portuguese is shown in English in the middle
// of a Portuguese screen, and nothing else would say so.
func TestEveryTextTheInterfaceTranslatesIsInTheCatalogue(t *testing.T) {
	root := filepath.Join("..", "..")
	found := 0
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			files := token.NewFileSet()
			f, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fn, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if pkg, ok := fn.X.(*ast.Ident); !ok || pkg.Name != "i18n" || fn.Sel.Name != "T" && fn.Sel.Name != "In" {
					return true
				}
				lit, ok := call.Args[len(call.Args)-1].(*ast.BasicLit)
				if !ok {
					return true
				}
				text, _ := strconv.Unquote(lit.Value)
				found++
				if fn.Sel.Name == "In" {
					if context, ok := call.Args[0].(*ast.BasicLit); ok {
						name, _ := strconv.Unquote(context.Value)
						if _, ok := portuguese[name+"|"+text]; ok {
							return true
						}
					}
				}
				if !Covered(text) {
					t.Errorf("%s: %q has no Portuguese", files.Position(lit.Pos()), text)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if found < 900 {
		t.Fatalf("only %d texts found: the search is not looking where they are", found)
	}
}

// A translation that takes other arguments, or the same in another order,
// puts %!d(string=...) on the screen.
func TestATranslationTakesTheArgumentsTheEnglishTakes(t *testing.T) {
	for english, text := range portuguese {
		if want, got := verbs.FindAllString(english, -1), verbs.FindAllString(text, -1); !slices.Equal(want, got) {
			t.Errorf("%q takes %v, %q takes %v", english, want, text, got)
		}
	}
}
