package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

type symbol struct {
	Name, Kind, Receiver string
	Line                 int
	Column               int `json:",omitempty"`
}

// A cache miss only costs parsing one file. Neither source nor absolute paths
// are persisted, so different checkouts can share identical declarations.
func (a *app) outline(name string, src []byte) []symbol {
	list := []symbol{}
	if !strings.HasSuffix(name, ".go") {
		return list
	}
	hash := sha256.Sum256(src)
	if a.db != nil {
		var data []byte
		if a.db.QueryRow("select symbols from outlines where digest=?", hash[:]).Scan(&data) == nil && json.Unmarshal(data, &list) == nil {
			// Upgrade older cached outlines on demand as files are opened.
			if len(list) == 0 || list[0].Column > 0 {
				return list
			}
		}
		list = []symbol{}
	}
	f := token.NewFileSet()
	file, _ := parser.ParseFile(f, "", src, parser.SkipObjectResolution)
	if file == nil {
		return []symbol{}
	}
	add := func(id *ast.Ident, kind, recv string) {
		if id != nil && id.Name != "_" {
			pos := f.PositionFor(id.Pos(), false)
			list = append(list, symbol{id.Name, kind, recv, pos.Line, pos.Column})
		}
	}
	for _, d := range file.Decls {
		switch decl := d.(type) {
		case *ast.FuncDecl:
			if decl.Recv != nil && len(decl.Recv.List) > 0 {
				_, recv := typeName(decl.Recv.List[0].Type)
				add(decl.Name, "method", recv)
			} else {
				add(decl.Name, "func", "")
			}
		case *ast.GenDecl:
			for _, s := range decl.Specs {
				switch spec := s.(type) {
				case *ast.TypeSpec:
					switch ty := spec.Type.(type) {
					case *ast.InterfaceType:
						add(spec.Name, "interface", "")
						for _, m := range ty.Methods.List {
							for _, id := range m.Names {
								add(id, "method", spec.Name.Name)
							}
						}
					case *ast.StructType:
						add(spec.Name, "struct", "")
					default:
						add(spec.Name, "type", "")
					}
				case *ast.ValueSpec:
					for _, id := range spec.Names {
						add(id, decl.Tok.String(), "")
					}
				}
			}
		}
	}
	if a.db != nil {
		data, _ := json.Marshal(list)
		a.db.Exec("insert or replace into outlines values (?,?)", hash[:], data)
	}
	return list
}

func openCache(name string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", name)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`pragma journal_mode=wal;
 pragma synchronous=normal;
 pragma cache_size=-2048;
 create table if not exists outlines(digest blob primary key, symbols blob not null) without rowid;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func typeName(expr ast.Expr) (qualifier, name string) {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	case *ast.Ident:
		return "", t.Name
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name, t.Sel.Name
		}
	}
	return "", ""
}

type hint struct{ pkg, receiver string }

// Resolve explicit imports and declared types in the current file. Avoid
// pretending that local syntactic hints are a full Go type checker.
func callHint(src []byte, name string, line, col int) hint {
	f := token.NewFileSet()
	file, _ := parser.ParseFile(f, "", src, parser.SkipObjectResolution)
	if file == nil {
		return hint{}
	}
	imports := map[string]string{}
	for _, imp := range file.Imports {
		pkg, _ := strconv.Unquote(imp.Path.Value)
		alias := path.Base(pkg)
		if imp.Name != nil {
			alias = imp.Name.Name
		} else if strings.HasPrefix(alias, "v") {
			// Major-version suffixes usually keep the previous package name.
			if n, err := strconv.Atoi(alias[1:]); err == nil && n >= 2 {
				imports[path.Base(path.Dir(pkg))] = pkg
			}
		}
		imports[alias] = pkg
	}
	var lhs ast.Expr
	var scope *ast.FuncDecl
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && f.PositionFor(fn.Pos(), false).Line <= line && f.PositionFor(fn.End(), false).Line >= line {
			scope = fn
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		if sel, ok := node.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
			p := f.PositionFor(sel.Sel.Pos(), false)
			if p.Line == line && (col == 0 || col == p.Column) {
				lhs = sel.X
			}
		}
		return true
	})
	vars := map[string]ast.Expr{}
	if scope != nil {
		for _, fields := range []*ast.FieldList{scope.Recv, scope.Type.Params} {
			if fields != nil {
				for _, field := range fields.List {
					for _, id := range field.Names {
						vars[id.Name] = field.Type
					}
				}
			}
		}
	}
	var typ ast.Expr
	switch x := lhs.(type) {
	case *ast.Ident:
		if vars[x.Name] == nil {
			return hint{pkg: imports[x.Name]}
		}
		typ = vars[x.Name]
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		if !ok {
			return hint{}
		}
		_, owner := typeName(vars[id.Name])
		for _, d := range file.Decls {
			if g, ok := d.(*ast.GenDecl); ok {
				for _, s := range g.Specs {
					t, ok := s.(*ast.TypeSpec)
					if !ok || t.Name.Name != owner {
						continue
					}
					if st, ok := t.Type.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							for _, fieldID := range field.Names {
								if fieldID.Name == x.Sel.Name {
									typ = field.Type
								}
							}
						}
					}
				}
			}
		}
	}
	q, recv := typeName(typ)
	return hint{imports[q], recv}
}
