package ui

import (
	"strings"
	"testing"

	"prq/internal/adapter/demo"
	"prq/internal/core"
)

func sweepModel(t *testing.T, readOnly bool) (model, *demo.Backend) {
	t.Helper()
	d := demo.NewInstant()
	repos, _ := d.Repos("acme")
	prs, _ := d.OpenPRs("acme", repos)
	m := newModel(Config{Backend: d, Org: "acme", ReadOnly: readOnly})
	m.loading, m.screen, m.chosen, m.prData = "", screenPRs, repos, prs
	return m, d
}

// The sweep goes through the confirmation dialog (default No) and is refused in read-only mode.
func TestSweepAsksFirstAndRespectsReadOnly(t *testing.T) {
	m, _ := sweepModel(t, false)
	got, _ := m.renovateSweep()
	gm := got.(model)
	if gm.screen != screenConfirm || gm.confirmYes || len(gm.act.lines) != 6 || !gm.act.mutates {
		t.Fatalf("sweep dialog: screen=%v yes=%v lines=%d", gm.screen, gm.confirmYes, len(gm.act.lines))
	}

	ro, _ := sweepModel(t, true)
	if got, _ := ro.renovateSweep(); got.(model).screen == screenConfirm {
		t.Error("sweep reached the confirm dialog in read-only mode")
	}
}

// Running the confirmed action approves (when needed) and queues, in the demo backend.
func TestSweepRunsApproveThenQueue(t *testing.T) {
	m, d := sweepModel(t, false)
	got, _ := m.renovateSweep()
	msg := got.(model).act.run()()
	res, ok := msg.(resultsMsg)
	if !ok || len(res.lines) != 6 {
		t.Fatalf("results: %#v", msg)
	}
	for _, l := range res.lines {
		if !strings.HasPrefix(l, "✓") {
			t.Errorf("failed: %s", l)
		}
	}
	repos, _ := d.Repos("acme")
	after, _ := d.OpenPRs("acme", repos)
	if left := core.SweepTargets(after, repos); len(left) != 0 {
		t.Errorf("still sweepable after the sweep: %v", left)
	}
	for _, p := range after["web-app"] {
		if p.Number == 140 && (p.ReviewDecision != "APPROVED" || p.Queue == "") {
			t.Errorf("web-app#140 not approved+queued: %+v", p)
		}
	}
}
