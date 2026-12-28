package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
)

// Inspect only files containing the identifier. Syntax distinguishes calls
// from declarations, comments and method values, without loading a module.
func callSites(src []byte, name string, base hit, limit int) []hit {
	files := token.NewFileSet()
	file, _ := parser.ParseFile(files, "", src, parser.SkipObjectResolution)
	if file == nil {
		return nil
	}
	var hits []hit
	for _, decl := range file.Decls {
		if len(hits) >= limit {
			break
		}
		caller := "包级初始化"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			caller = fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				if _, recv := typeName(fn.Recv.List[0].Type); recv != "" {
					caller = recv + "." + caller
				}
			}
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			if len(hits) >= limit {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			id := calledIdentifier(call.Fun)
			if id == nil || id.Name != name {
				return true
			}
			pos := files.PositionFor(id.Pos(), false)
			candidate := base
			candidate.symbol = symbol{Name: caller, Kind: "call", Line: pos.Line}
			start, end := max(0, pos.Offset-96), min(len(src), pos.Offset+len(name)+160)
			start += bytes.LastIndexByte(src[start:pos.Offset], '\n') + 1
			if i := bytes.IndexByte(src[pos.Offset:end], '\n'); i >= 0 {
				end = pos.Offset + i
			}
			candidate.Text = strings.TrimSpace(string(src[start:end]))
			hits = append(hits, candidate)
			return true
		})
	}
	return hits
}

func calledIdentifier(expr ast.Expr) *ast.Ident {
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	case *ast.IndexExpr:
		return calledIdentifier(x.X)
	case *ast.IndexListExpr:
		return calledIdentifier(x.X)
	}
	return nil
}
