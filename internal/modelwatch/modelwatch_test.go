package modelwatch

import (
	"slices"
	"testing"
	"time"
)

func TestUpdateDetectsNewModels(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	// Primera vez: nada es "nuevo".
	s := State{}.Update(t0, []string{"gemini-helium-low", "gemini-4-neon-high"})
	if len(s.Fresh(t0)) != 0 || s.Due(t0.Add(time.Hour)) || !s.Due(t0.Add(Interval)) {
		t.Fatalf("primera vez: %+v", s)
	}
	// Al día siguiente aparece uno nuevo y desaparece otro.
	t1 := t0.Add(Interval)
	s = s.Update(t1, []string{"gemini-helium-low", "gemini-5-argon-high"})
	if got := s.Fresh(t1); !slices.Equal(got, []string{"gemini-5-argon-high"}) {
		t.Fatalf("nuevo: %v", got)
	}
	// Se sigue avisando unos días, aunque se vuelva a comprobar, y luego deja de avisar.
	t2 := t1.Add(2 * Interval)
	s = s.Update(t2, []string{"gemini-helium-low", "gemini-5-argon-high"})
	if len(s.Fresh(t2)) != 1 || len(s.New) != 1 {
		t.Fatalf("el aviso debe mantenerse sin duplicarse: %+v", s)
	}
	if len(s.Fresh(t1.Add(NewFor))) != 0 {
		t.Fatal("pasada una semana ya no es nuevo")
	}
}

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	if s, err := Load(dir, "agy"); err != nil || !s.Checked.IsZero() {
		t.Fatalf("sin estado: %+v %v", s, err)
	}
	now := time.Now().Truncate(time.Second)
	want := State{}.Update(now, []string{"b", "a"})
	if err := Save(dir, "agy", want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir, "agy")
	if err != nil || !got.Checked.Equal(now) || !slices.Equal(got.Models, []string{"a", "b"}) {
		t.Fatalf("Load: %+v %v", got, err)
	}
}
