package usage

import "testing"

func TestMinimalSaved(t *testing.T) {
	es := []Entry{{Target: "claude:sonnet", OK: true, Tokens: 22000, Minimal: true}, {Target: "claude:sonnet", OK: true, Tokens: 34000}}
	if st := Summarize(es, es[0].Time); st.MinimalSaved != MinimalSaving {
		t.Fatalf("ahorro: %d", st.MinimalSaved)
	}
}
