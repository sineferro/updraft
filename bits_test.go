// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/repocheck"
)

// exact are the functions of package math whose results have the same bits on every processor: each gives the exact result, or
// that rounded once, or looks at bits alone.
var exact = []string{"Abs", "Ceil", "Copysign", "Float64bits", "Float64frombits", "Floor", "Frexp", "Inf", "IsInf", "IsNaN",
	"Ldexp", "Max", "Min", "NaN", "Nextafter", "Signbit", "Sqrt", "Trunc"}

// unsteady finds what may give other bits on another processor: a product of floats that is not rounded by itself, which Go may
// fuse with a sum, and a function of package math that is not exact.
func unsteady(set *token.FileSet, info *types.Info, file *ast.File) (found []string) {
	report := func(n ast.Node, what string) {
		found = append(found, fmt.Sprintf("%s: %s", set.Position(n.Pos()), what))
	}
	inexact := func(e ast.Expr) bool {
		v := info.Types[e]
		if v.Value != nil || v.Type == nil { // the compiler works out constants exactly
			return false
		}
		if _, parameter := v.Type.(*types.TypeParam); parameter { // it may stand for a float
			return true
		}
		basic, ok := v.Type.Underlying().(*types.Basic)
		return ok && basic.Info()&(types.IsFloat|types.IsComplex) != 0
	}
	rounded := map[ast.Expr]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if len(n.Args) == 1 && info.Types[n.Fun].IsType() && inexact(n) {
				rounded[ast.Unparen(n.Args[0])] = true
			}
		case *ast.BinaryExpr:
			if n.Op == token.MUL && inexact(n) && !rounded[n] {
				report(n, "a product that is not inside float64()")
			}
		case *ast.AssignStmt:
			if n.Tok == token.MUL_ASSIGN && inexact(n.Lhs[0]) {
				report(n, "a product by *=, which nothing rounds")
			}
		case *ast.Ident:
			if f, ok := info.Uses[n].(*types.Func); ok && f.Pkg() != nil && f.Pkg().Path() == "math" &&
				!slices.Contains(exact, f.Name()) {
				report(n, "math."+f.Name()+", whose bits differ")
			}
		}
		return true
	})
	return found
}

// typed gives the types in the files of one package.
func typed(t *testing.T, set *token.FileSet, name string, files []*ast.File) *types.Info {
	t.Helper()
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
	config := types.Config{Importer: importer.ForCompiler(set, "gc", exported)}
	if _, err := config.Check(name, set, files, info); err != nil {
		t.Fatal(err)
	}
	return info
}

// exported opens what the go command has compiled of a package, which has its types.
func exported(name string) (io.ReadCloser, error) {
	out, err := exec.Command("go", "list", "-export", "-f", "{{.Export}}", name).Output()
	if err != nil {
		return nil, err
	}
	return os.Open(strings.TrimSpace(string(out)))
}

func TestUnsteady(t *testing.T) {
	var text strings.Builder
	text.WriteString("package p\nimport \"math\"\ntype w float64\n")
	cases := []struct {
		text string
		want int
	}{
		{"r = x*y + z", 1},
		{"r = float64(x*y) + z", 0},
		{"r = float64((x * y)) + z", 0},
		{"r = float64(x*y + z)", 1},
		{"t := x * y; r = t + z", 1},
		{"r += x * y", 1},
		{"r *= x", 1},
		{"r = float64(x*y*z)", 1},
		{"r = float64(float64(x*y)*z)", 0},
		{"r = float64(w(x) * w(y))", 0},
		{"r = float64(w(x)*w(y) + w(z))", 1},
		{"r = x/y + z", 0},
		{"r = 2*3.5 + z", 0},
		{"n = n*n + 1; n *= 2", 0},
		{"r = math.Exp(x)", 1},
		{"f := math.Pow; r = f(x, y)", 1},
		{"r = math.FMA(x, y, z)", 1},
		{"r = math.Sqrt(x) + math.Pi", 0},
		{"c := complex(x, y); r = real(c*c)", 1},
	}
	for i, c := range cases {
		fmt.Fprintf(&text, "func f%d(n int, x, y, z, r float64) (int, float64) { %s; return n, r }\n", i, c.text)
	}
	text.WriteString("func generic[T int | float64](x, y, z T) T { return x*y + z }\n")
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "", text.String(), 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, one := range unsteady(set, typed(t, set, "p", []*ast.File{file}), file) {
		line, _, _ := strings.Cut(one, ":")
		got[line]++
	}
	const before = 4 // the line of the first function
	for i, c := range cases {
		if n := got[fmt.Sprint(before+i)]; n != c.want {
			t.Errorf("%s: found %d, want %d", c.text, n, c.want)
		}
	}
	if got[fmt.Sprint(before+len(cases))] != 1 {
		t.Error("the product of a type that may be a float was not found")
	}
}

func TestNothingIsUnsteady(t *testing.T) {
	set := token.NewFileSet()
	packages := map[string][]*ast.File{}
	for _, name := range repocheck.Open(t, ".").Files() {
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(set, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		packages[path.Dir(name)] = append(packages[path.Dir(name)], file)
	}
	if len(packages["internal/num"]) == 0 {
		t.Fatal("no file was looked at")
	}
	for name, files := range packages {
		info := typed(t, set, "github.com/sineferro/updraft/"+name, files)
		for _, file := range files {
			for _, one := range unsteady(set, info, file) {
				t.Error(one)
			}
		}
	}
}
