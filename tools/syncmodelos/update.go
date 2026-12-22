package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strconv"
)

// edit: cambiar src[from:to] por text.
type edit struct {
	from, to int
	text     string
}

// update cambia en src solo los números que llegan de la API y son distintos.
// Trabaja sobre las posiciones del código (go/ast), así que TaskMin, los
// comentarios y los modelos que no llegan ni se tocan. InfoDate solo cambia si
// cambia algún valor. Los modelos nuevos se añaden al final de la tabla.
func update(src []byte, sc scores, version, today string) ([]byte, []string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "modelinfo.go", src, parser.ParseComments)
	if err != nil {
		return nil, nil, err
	}
	pos := func(p token.Pos) int { return fset.Position(p).Offset }
	vals := topLevel(f)

	date, ok1 := vals["InfoDate"].(*ast.BasicLit)
	ver, ok2 := vals["InfoIndexVersion"].(*ast.BasicLit)
	table, ok3 := vals["modelInfo"].(*ast.CompositeLit)
	ranges, ok4 := vals["claudeRange"].(*ast.CompositeLit)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil, nil, fmt.Errorf("no encuentro InfoDate, InfoIndexVersion, modelInfo o claudeRange")
	}
	// Otra versión del índice es otra escala: mezclarla con los modelos que
	// no lleguen daría un orden falso. Eso lo decide una persona.
	if have := unquote(ver); have != version {
		return nil, nil, fmt.Errorf("la API usa el Intelligence Index v%s y modelinfo.go el v%s: revísalo a mano y cambia InfoIndexVersion", version, have)
	}

	var edits []edit
	var changes []string
	set := func(name, field string, e ast.Expr, v int, slug string) error {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.INT {
			return fmt.Errorf("%s: esperaba un número entero en %s", name, field)
		}
		if n := strconv.Itoa(v); v > 0 && n != lit.Value {
			edits = append(edits, edit{pos(lit.Pos()), pos(lit.End()), n})
			changes = append(changes, fmt.Sprintf("%s: %s %s → %s (%s)", name, field, lit.Value, n, slug))
		}
		return nil
	}

	rows, err := rowsOf(table, 3)
	if err != nil {
		return nil, nil, err
	}
	added := ""
	for _, key := range slices.Sorted(maps.Keys(sc.models)) {
		s := sc.models[key]
		row, ok := rows[key]
		if !ok {
			if s.index > 0 {
				added += fmt.Sprintf("%q: {%d, %d, 0},\n", key, s.index, s.tokS)
				changes = append(changes, fmt.Sprintf("%s: nuevo, IA %d, tok/s %d (%s)", key, s.index, s.tokS, s.slug))
			}
			continue
		}
		if err := set(key, "IA", row[0], s.index, s.slug); err != nil {
			return nil, nil, err
		}
		if err := set(key, "tok/s", row[1], s.tokS, s.slug); err != nil {
			return nil, nil, err
		}
	}
	if added != "" {
		edits = append(edits, edit{pos(table.Rbrace), pos(table.Rbrace), added})
	}

	rows, err = rowsOf(ranges, 2)
	if err != nil {
		return nil, nil, err
	}
	for _, alias := range slices.Sorted(maps.Keys(sc.claude)) {
		row, ok := rows[alias]
		if !ok {
			continue
		}
		for i, field := range []string{"IA (low)", "IA (max)"} {
			s := sc.claude[alias][i]
			if err := set(alias, field, row[i], s.index, s.slug); err != nil {
				return nil, nil, err
			}
		}
	}

	if len(changes) == 0 {
		return src, nil, nil
	}
	edits = append(edits, edit{pos(date.Pos()), pos(date.End()), strconv.Quote(today)})
	// De atrás adelante, para que las posiciones sigan valiendo.
	slices.SortFunc(edits, func(a, b edit) int { return cmp.Compare(b.from, a.from) })
	out := slices.Clone(src)
	for _, e := range edits {
		out = slices.Replace(out, e.from, e.to, []byte(e.text)...)
	}
	out, err = format.Source(out)
	return out, changes, err
}

// topLevel: valor de cada const o var del archivo.
func topLevel(f *ast.File) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, s := range g.Specs {
			if v, ok := s.(*ast.ValueSpec); ok && len(v.Names) == len(v.Values) {
				for i, n := range v.Names {
					out[n.Name] = v.Values[i]
				}
			}
		}
	}
	return out
}

// rowsOf: filas de un mapa literal {"clave": {a, b, …}} con n valores cada una.
func rowsOf(m *ast.CompositeLit, n int) (map[string][]ast.Expr, error) {
	out := map[string][]ast.Expr{}
	for _, e := range m.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return nil, fmt.Errorf("fila sin clave")
		}
		k, ok1 := kv.Key.(*ast.BasicLit)
		v, ok2 := kv.Value.(*ast.CompositeLit)
		if !ok1 || !ok2 || len(v.Elts) != n {
			return nil, fmt.Errorf("fila con un formato que no conozco")
		}
		out[unquote(k)] = v.Elts
	}
	return out, nil
}

func unquote(l *ast.BasicLit) string { s, _ := strconv.Unquote(l.Value); return s }
