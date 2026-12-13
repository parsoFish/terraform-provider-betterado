package testutils

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// TestSerialTestsLockSharedObjects holds every function of the acceptance tests that calls
// resource.Test to LockSharedObjects as its first statement, and every one that calls
// resource.ParallelTest to never calling it (it would hold the lock while paused).
func TestSerialTestsLockSharedObjects(t *testing.T) {
	files, err := filepath.Glob("../*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	serial := 0
	for _, file := range files {
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if callsSelector(fn.Body, "resource", "Test") {
				serial++
			}
			if problem := sharedObjectsLockProblem(fn); problem != "" {
				t.Errorf("%s: %s %s", fset.Position(fn.Pos()), fn.Name.Name, problem)
			}
		}
	}
	if serial == 0 {
		t.Fatal("no acceptance test calls resource.Test: the check is looking in the wrong place")
	}
}

func TestSharedObjectsLockProblem(t *testing.T) {
	const lock = "testutils.LockSharedObjects(t)\n"
	for name, tc := range map[string]struct {
		body string
		ok   bool
	}{
		"serial, locked first":     {lock + "prior()\nresource.Test(t, c)", true},
		"serial, not locked":       {"resource.Test(t, c)", false},
		"serial, locked too late":  {"prior()\n" + lock + "resource.Test(t, c)", false},
		"parallel, not locked":     {"resource.ParallelTest(t, c)", true},
		"parallel, locked":         {lock + "resource.ParallelTest(t, c)", false},
		"neither, nothing to lock": {"prior()", true},
	} {
		t.Run(name, func(t *testing.T) {
			src := fmt.Sprintf("package p\nfunc f() {\n%s\n}", tc.body)
			parsed, err := parser.ParseFile(token.NewFileSet(), "f.go", src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			problem := sharedObjectsLockProblem(parsed.Decls[0].(*ast.FuncDecl))
			if (problem == "") != tc.ok {
				t.Errorf("problem = %q, want none: %v", problem, tc.ok)
			}
		})
	}
}

// sharedObjectsLockProblem says what is wrong with how fn takes the lock, or "".
func sharedObjectsLockProblem(fn *ast.FuncDecl) string {
	locks := callsSelector(fn.Body, "testutils", "LockSharedObjects")
	switch {
	case callsSelector(fn.Body, "resource", "ParallelTest") && locks:
		return "calls resource.ParallelTest and testutils.LockSharedObjects: a test that needs the lock uses resource.Test"
	case callsSelector(fn.Body, "resource", "Test") && !callsSelector(fn.Body.List[0], "testutils", "LockSharedObjects"):
		return "calls resource.Test, so its first statement must be testutils.LockSharedObjects(t); a test that shares nothing uses resource.ParallelTest"
	}
	return ""
}

// callsSelector reports whether node contains a call of pkg.name.
func callsSelector(node ast.Node, pkg, name string) bool {
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		found = found || ok && id.Name == pkg && sel.Sel.Name == name
		return !found
	})
	return found
}
