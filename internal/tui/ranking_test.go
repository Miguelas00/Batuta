package tui

import (
	"testing"
	"time"

	"github.com/Miguelas00/FusionIA/internal/gitsafe"
	"github.com/Miguelas00/FusionIA/internal/usage"
	"github.com/Miguelas00/FusionIA/internal/verify"
)

func TestEditOutcomeIsRecorded(t *testing.T) {
	a := testApp(t)
	st, err := usage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Store = st
	zero := 0
	a.Cfg.AutoFix = &zero // sin autocorrección: un fallo es el resultado final

	report := func(ok bool) editReportMsg {
		return editReportMsg{changes: []gitsafe.Change{{Path: "a.go", Status: 'M'}}, checked: true,
			vres: verify.Result{OK: ok, Ran: 1, Label: "go test", Duration: time.Second}}
	}
	from := editOrigin{target: "agy:gemini-helium-high", rule: "programar-normal", kind: "code"}

	// 1) Pasa a la primera.
	m := newModel(a, "dark", nil, nil)
	m.welcomed, m.editFrom = true, from
	m.handleEditReport(report(true))
	// 2) Pasa tras una autocorrección (se apunta a la IA original, no a la que corrigió).
	m.fix = &fixState{attempt: 1}
	m.handleEditReport(report(true))
	// 3) Falla y no quedan intentos.
	m.fix = nil
	m.handleEditReport(report(false))

	es, err := st.Entries(time.Time{})
	if err != nil || len(es) != 3 {
		t.Fatalf("entradas: %+v %v", es, err)
	}
	want := []struct {
		verified string
		fixes    int
	}{{"ok", 0}, {"ok", 1}, {"fallo", 0}}
	for i, e := range es {
		if e.Event != usage.EventVerify || e.Target != from.target || e.Rule != from.rule ||
			e.Verified != want[i].verified || e.Fixes != want[i].fixes {
			t.Errorf("entrada %d: %+v", i, e)
		}
	}
	rank := usage.Ranking(es)["programar-normal"]
	if len(rank) != 1 || rank[0].Verified != 3 || rank[0].FirstPass != 1 || rank[0].Passed != 2 {
		t.Fatalf("ranking: %+v", rank)
	}
}
