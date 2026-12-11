package httptimeout

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// connectionLiteralFiles are the only files that may build an azuredevops.Connection
// literal: client.go builds every connection of the provider (newConnection), and the two
// others copy the Timeout of the connection they derive from.
var connectionLiteralFiles = map[string]bool{
	"internal/client/client.go":                true,
	"utils/sdk/oauthauthorizations/client.go":  true,
	"utils/sdk/oauthappregistration/client.go": true,
}

// TestEveryClientTheProviderBuildsIsBounded scans the production code for the two ways to
// build a client with no per-request timeout: an azuredevops.Connection literal outside
// the sites above, and an http.Client with no Timeout (or http.DefaultClient). A new
// client uses client.newConnection or httptimeout.NewHTTPClient.
func TestEveryClientTheProviderBuildsIsBounded(t *testing.T) {
	root := filepath.Join("..", "..", "..") // the azuredevops directory
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "internal/acceptancetests/") {
			return nil // test-only helpers, not the provider
		}
		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.CompositeLit:
				typ, ok := v.Type.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				x, _ := typ.X.(*ast.Ident)
				if x == nil {
					return true
				}
				if x.Name == "azuredevops" && typ.Sel.Name == "Connection" && !connectionLiteralFiles[rel] {
					t.Errorf("%s: builds an azuredevops.Connection with no timeout: use client.newConnection", fset.Position(v.Pos()))
				}
				if x.Name == "http" && typ.Sel.Name == "Client" && !hasKey(v, "Timeout") {
					t.Errorf("%s: builds an http.Client with no Timeout: use httptimeout.NewHTTPClient", fset.Position(v.Pos()))
				}
			case *ast.SelectorExpr:
					x, _ := typ.X.(*ast.Ident)
					if x != nil && x.Name == "azuredevops" && typ.Sel.Name == "Connection" && !connectionLiteralFiles[rel] {
						t.Errorf("%s: builds an azuredevops.Connection with no timeout: use client.newConnection", fset.Position(v.Pos()))
					}
					if x != nil && x.Name == "http" && typ.Sel.Name == "Client" && !hasKey(v, "Timeout") {
						t.Errorf("%s: builds an http.Client with no Timeout: use httptimeout.NewHTTPClient", fset.Position(v.Pos()))
					}
				}
			case *ast.SelectorExpr:
				if x, ok := v.X.(*ast.Ident); ok && x.Name == "http" && v.Sel.Name == "DefaultClient" {
					t.Errorf("%s: uses http.DefaultClient, which has no timeout: use httptimeout.NewHTTPClient", fset.Position(v.Pos()))
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
}

func hasKey(lit *ast.CompositeLit, key string) bool {
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == key {
				return true
			}
		}
	}
	return false
}
