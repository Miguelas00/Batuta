// Package safetext limpia textos que no controla Batuta (respuestas de las IAs,
// salida de los tests, nombres de archivo de un repo ajeno) antes de enseñarlos:
// una secuencia de escape podría cambiar el portapapeles, el título de la
// ventana o lo que se ve en la terminal.
package safetext

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Clean quita las secuencias de escape y los caracteres de control, salvo el
// salto de línea y el tabulador. Los emojis y las tildes no se tocan.
func Clean(s string) string {
	if strings.IndexFunc(s, control) < 0 {
		return s
	}
	return strip(ansi.Strip(s))
}

// CleanChunk es Clean para un trozo de un texto que llega en vivo: una secuencia
// puede venir partida, así que solo se quitan los caracteres de control (sin el
// ESC, lo que quede de ella es texto inofensivo).
func CleanChunk(s string) string { return strip(s) }

func strip(s string) string {
	return strings.Map(func(r rune) rune {
		if control(r) {
			return -1
		}
		return r
	}, s)
}

func control(r rune) bool { return r != '\n' && r != '\t' && unicode.IsControl(r) }
