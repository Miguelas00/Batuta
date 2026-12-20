package app

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanCommitLine(t *testing.T) {
	cases := map[string]string{
		"Corrige el redondeo de Suma\n":     "Corrige el redondeo de Suma",
		"```\n«Añade test de Resta»\n```":   "Añade test de Resta",
		"  \n":                              "respaldo",
		"**Sube el límite a 25 archivos** ": "Sube el límite a 25 archivos",
	}
	for in, want := range cases {
		if got := CleanCommitLine(in, "respaldo"); got != want {
			t.Errorf("%q → %q, quería %q", in, got, want)
		}
	}
	long := CleanCommitLine(string(make([]rune, 0))+"Esta es una línea de mensaje de commit muy larga que pasa claramente de setenta y dos caracteres", "x")
	if r := []rune(long); len(r) != 72 {
		t.Errorf("recorte: %d", len(r))
	}
}

func TestCommitDiffCutUTF8(t *testing.T) {
	diff := strings.Repeat("ñ", commitDiffMax) // 2 bytes cada una: el corte cae a mitad
	if cut := cutUTF8(diff, commitDiffMax+1); !utf8.ValidString(cut) {
		t.Fatal("recorte no válido")
	}
}
