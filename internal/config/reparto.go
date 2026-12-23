package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/Miguelas00/Batuta/internal/atomicfile"
)

// RepartoRow describe una fila editable en la pantalla /reparto.
type RepartoRow struct {
	Key   string
	Label string
	Kind  string
	Level string // solo para Kind == "code": small, normal, hard, huge o "" (pasos de un plan)
}

// RepartoRows define las filas de /reparto en el orden en que se muestran y guardan.
var RepartoRows = []RepartoRow{
	{Key: "universidad", Label: "Universidad", Kind: "academic"},
	{Key: "planificar", Label: "Planificar", Kind: "plan"},
	{Key: "programar-pequeno", Label: "Programar (pequeño)", Kind: "code", Level: "small"},
	{Key: "programar-normal", Label: "Programar (normal)", Kind: "code", Level: "normal"},
	{Key: "programar-dificil", Label: "Programar (difícil)", Kind: "code", Level: "hard"},
	{Key: "programar-enorme", Label: "Programar (enorme)", Kind: "code", Level: "huge"},
	{Key: "programar-planes", Label: "Programar (pasos de un plan)", Kind: "code", Level: ""},
	{Key: "redactar", Label: "Redactar", Kind: "write"},
	{Key: "leer", Label: "Leer / resumir", Kind: "read"},
	{Key: "revisar", Label: "Revisar", Kind: "review"},
	{Key: "simple", Label: "Tarea simple", Kind: "simple"},
	{Key: "general", Label: "General", Kind: "general"},
}

const repartoHeader = "# Reparto de IAs elegido con /reparto.\n# Cada línea cambia solo la IA principal; los planes B siguen.\n"

// RepartoPath devuelve la ruta de reparto.yaml (junto al config.yaml global).
func RepartoPath() string {
	global, _ := Paths("")
	if global == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(global), "reparto.yaml")
}

// FindRepartoRow busca una fila por clave.
func FindRepartoRow(key string) (RepartoRow, bool) {
	for _, row := range RepartoRows {
		if row.Key == key {
			return row, true
		}
	}
	return RepartoRow{}, false
}

// LoadReparto lee reparto.yaml. Si no existe devuelve un mapa vacío.
// Las claves desconocidas se ignoran; si el YAML está roto o algún destino
// es ilegible devuelve un error con la ruta del archivo.
func LoadReparto(path string) (map[string]Target, error) {
	out := map[string]Target{}
	if path == "" {
		return out, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var raw map[string]string
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for k, v := range raw {
		if _, ok := FindRepartoRow(k); !ok {
			continue
		}
		t, err := ParseTarget(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, k, err)
		}
		out[k] = t
	}
	return out, nil
}

// SaveReparto crea la carpeta padre (0700) si falta y escribe reparto.yaml
// de forma atómica (0600), en el orden de RepartoRows.
func SaveReparto(path string, m map[string]Target) error {
	if path == "" {
		return errors.New("no se conoce la carpeta de configuración para guardar reparto.yaml")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	var buf bytes.Buffer
	buf.WriteString(repartoHeader)

	mapping := &yaml.Node{Kind: yaml.MappingNode}
	for _, row := range RepartoRows {
		t, ok := m[row.Key]
		if !ok || t.Provider == "" {
			continue
		}
		mapping.Content = append(mapping.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: row.Key},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: t.String()},
		)
	}
	if len(mapping.Content) > 0 {
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(mapping); err != nil {
			_ = enc.Close()
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := enc.Close(); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := atomicfile.Write(path, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// SetReparto sustituye el reparto del usuario y recalcula Rules manteniendo
// las reglas del proyecto delante de las base con el reparto aplicado.
func (c *Config) SetReparto(m map[string]Target) {
	cp := make(map[string]Target, len(m))
	for _, row := range RepartoRows {
		if t, ok := m[row.Key]; ok && t.Provider != "" {
			cp[row.Key] = t
		}
	}
	c.Reparto = cp
	applied := applyReparto(c.BaseRules, c.Default, cp)
	rules := make([]Rule, 0, len(c.ProjectRules)+len(applied))
	rules = append(rules, c.ProjectRules...)
	rules = append(rules, applied...)
	c.Rules = rules
}

// DefaultRepartoTarget devuelve el destino principal de serie de una fila (sin reparto).
func (c *Config) DefaultRepartoTarget(row RepartoRow) Target {
	if r, _, ok := matchRepartoRule(c.BaseRules, row); ok && len(r.Use) > 0 {
		return r.Use[0]
	}
	if len(c.Default) > 0 {
		return c.Default[0]
	}
	return Target{}
}

// ProjectOverridesRow indica si alguna regla del proyecto aprobado manda en esa fila.
func (c *Config) ProjectOverridesRow(row RepartoRow) bool {
	_, _, ok := matchRepartoRule(c.ProjectRules, row)
	return ok
}

// matchRepartoRule busca la primera regla que encaja con la fila.
// Ignora reglas con MinInputTokens > 0 (como "entrada-enorme").
// Para level == "" solo valen reglas con Levels vacío.
func matchRepartoRule(rules []Rule, row RepartoRow) (Rule, int, bool) {
	for i, r := range rules {
		if r.When.MinInputTokens != 0 {
			continue
		}
		if len(r.When.Kinds) > 0 && !slices.Contains(r.When.Kinds, row.Kind) {
			continue
		}
		if len(r.When.Levels) > 0 {
			if row.Level == "" || !slices.Contains(r.When.Levels, row.Level) {
				continue
			}
		}
		return r, i, true
	}
	return Rule{}, -1, false
}

// applyReparto inserta las reglas "(tu reparto)" justo antes de la primera
// regla coincidente en base (o al final si ninguna encaja), sin modificar los
// slices originales.
func applyReparto(base []Rule, def []Target, reparto map[string]Target) []Rule {
	if len(reparto) == 0 {
		return slices.Clone(base)
	}
	before := make([][]Rule, len(base))
	var after []Rule
	for _, row := range RepartoRows {
		chosen, ok := reparto[row.Key]
		if !ok || chosen.Provider == "" {
			continue
		}
		when := Match{Kinds: []string{row.Kind}}
		if row.Kind == "code" {
			when.Levels = []string{row.Level}
		}
		if orig, idx, matched := matchRepartoRule(base, row); matched {
			before[idx] = append(before[idx], Rule{
				Name: orig.Name + " (tu reparto)",
				When: when,
				Use:  prependTarget(orig.Use, chosen),
			})
		} else {
			after = append(after, Rule{
				Name: row.Key + " (tu reparto)",
				When: when,
				Use:  prependTarget(def, chosen),
			})
		}
	}
	out := make([]Rule, 0, len(base)+len(reparto))
	for i, r := range base {
		out = append(out, before[i]...)
		out = append(out, r)
	}
	out = append(out, after...)
	return out
}

func prependTarget(base []Target, chosen Target) []Target {
	out := make([]Target, 0, len(base)+1)
	out = append(out, chosen)
	for _, t := range base {
		if t != chosen {
			out = append(out, t)
		}
	}
	return out
}
