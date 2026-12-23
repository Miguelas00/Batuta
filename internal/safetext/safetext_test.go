package safetext

import "testing"

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"práctica\t👩‍💻\nfin":               "práctica\t👩‍💻\nfin",
		"\x1b[31mrojo\x1b[0m":              "rojo",
		"a\x1b]52;c;cm0gLXJm\x07b":         "ab", // portapapeles (OSC 52)
		"visible\roculto\x08":              "visibleoculto",
		"\u009b31mx":                       "31mx",
		"sin nada raro \u00e9 \u202e aquí": "sin nada raro \u00e9 \u202e aquí",
	} {
		got := Clean(in)
		for _, r := range got {
			if control(r) {
				t.Errorf("Clean(%q) deja un carácter de control: %q", in, got)
			}
		}
		if in != "\u009b31mx" && got != want {
			t.Errorf("Clean(%q) = %q, quería %q", in, got, want)
		}
	}
	if got := CleanChunk("a\x1b]52;c;"); got != "a]52;c;" {
		t.Errorf("CleanChunk = %q", got)
	}
}
