// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Every goroutine gasho-hub starts logs its panic: it is started with Go, or what it runs (of a sync.WaitGroup, or a
// time.AfterFunc) defers Crash first. context.AfterFunc is not looked at: what gasho-hub gives it only ends a context.
func TestEveryGoroutineLogsItsPanic(t *testing.T) {
	root := filepath.Join("..", "..")
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || filepath.Base(filepath.Dir(path)) == "hublog" {
			return err
		}
		files++
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.GoStmt:
				t.Errorf("%s: a goroutine without hublog.Go", set.Position(n.Pos()))
			case *ast.CallExpr:
				if of, name := called(n.Fun); (name == "Go" && of != "hublog" || of == "time" && name == "AfterFunc") && !defersCrash(n) {
					t.Errorf("%s: a goroutine that does not defer hublog.Crash first", set.Position(n.Pos()))
				}
			}
			return true
		})
		return nil
	})
	if err != nil || files < 50 {
		t.Fatalf("%d files, %v", files, err)
	}
}

// called is the last two names of a function called: a.b.C is b and C.
func called(e ast.Expr) (of, name string) {
	switch e := e.(type) {
	case *ast.Ident:
		return "", e.Name
	case *ast.SelectorExpr:
		_, of = called(e.X)
		return of, e.Sel.Name
	}
	return "", ""
}

// defersCrash says whether the last argument of a call is a function that begins so.
func defersCrash(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	f, ok := call.Args[len(call.Args)-1].(*ast.FuncLit)
	if !ok || len(f.Body.List) == 0 {
		return false
	}
	first, ok := f.Body.List[0].(*ast.DeferStmt)
	if !ok {
		return false
	}
	_, name := called(first.Call.Fun)
	return strings.EqualFold(name, "crash")
}
