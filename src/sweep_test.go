package main

import (
	"strings"
	"testing"
)

func TestSweepTargets(t *testing.T) {
	d := testDemo()
	repos, _ := d.Repos("acme")
	prs, _ := d.OpenPRs("acme", repos)
	got := sweepTargets(prs, repos)

	want := map[string]bool{ // green Renovate PRs that are not queued, draft or conflicting
		"api-gateway#101": true, "api-gateway#102": true, "billing-service#55": true,
		"docs-site#31": true, "docs-site#32": true, "web-app#140": true,
	}
	for _, p := range got {
		k := prKey(p)
		if !want[k] {
			t.Errorf("%s must not be swept", k)
		}
		delete(want, k)
	}
	for k := range want {
		t.Errorf("%s should have been swept", k)
	}
}

func TestSweepSkipsRiskyPRs(t *testing.T) {
	green := checksPass()
	base := PR{Repo: "r", Mergeable: "MERGEABLE", StatusCheckRollup: green}
	base.Author.Login = "app/renovate"
	mk := func(f func(*PR)) map[string][]PR { p := base; f(&p); return map[string][]PR{"r": {p}} }

	cases := map[string]map[string][]PR{
		"human author":      mk(func(p *PR) { p.Author.Login = "maria" }),
		"draft":             mk(func(p *PR) { p.IsDraft = true }),
		"conflict":          mk(func(p *PR) { p.Mergeable = "CONFLICTING" }),
		"changes requested": mk(func(p *PR) { p.ReviewDecision = "CHANGES_REQUESTED" }),
		"already queued":    mk(func(p *PR) { p.Queue = "AUTO-MERGE" }),
		"failing checks":    mk(func(p *PR) { p.StatusCheckRollup = checksFail() }),
		"pending checks":    mk(func(p *PR) { p.StatusCheckRollup = checksWait() }),
		"no checks":         mk(func(p *PR) { p.StatusCheckRollup = nil }),
	}
	for name, data := range cases {
		if got := sweepTargets(data, []string{"r"}); len(got) != 0 {
			t.Errorf("%s: swept %v", name, got)
		}
	}
	if got := sweepTargets(mk(func(*PR) {}), []string{"r"}); len(got) != 1 {
		t.Errorf("a plain green Renovate PR must be swept, got %v", got)
	}
	// repos that are not selected are never touched
	if got := sweepTargets(mk(func(*PR) {}), []string{"other"}); len(got) != 0 {
		t.Errorf("unselected repo swept: %v", got)
	}
}

// The sweep goes through the confirmation dialog (default No) and is refused in read-only mode.
func TestSweepAsksFirstAndRespectsReadOnly(t *testing.T) {
	d := testDemo()
	repos, _ := d.Repos("acme")
	prs, _ := d.OpenPRs("acme", repos)
	m := newModel("acme", d)
	m.loading, m.screen, m.org, m.chosen, m.prData = "", screenPRs, "acme", repos, prs

	got, _ := m.renovateSweep()
	gm := got.(model)
	if gm.screen != screenConfirm || gm.confirmYes || len(gm.act.lines) != 6 || !gm.act.mutates {
		t.Fatalf("sweep dialog: screen=%v yes=%v lines=%d", gm.screen, gm.confirmYes, len(gm.act.lines))
	}

	old := readOnly
	readOnly = true
	defer func() { readOnly = old }()
	if got, _ := m.renovateSweep(); got.(model).screen == screenConfirm {
		t.Error("sweep reached the confirm dialog in read-only mode")
	}
}

// Running the confirmed action approves (when needed) and queues, in the demo backend.
func TestSweepRunsApproveThenQueue(t *testing.T) {
	d := testDemo()
	repos, _ := d.Repos("acme")
	prs, _ := d.OpenPRs("acme", repos)
	m := newModel("acme", d)
	m.loading, m.screen, m.org, m.chosen, m.prData = "", screenPRs, "acme", repos, prs

	got, _ := m.renovateSweep()
	msg := got.(model).act.run()()
	res, ok := msg.(resultsMsg)
	if !ok || len(res.lines) != 6 {
		t.Fatalf("results: %#v", msg)
	}
	after, _ := d.OpenPRs("acme", repos)
	for _, l := range res.lines {
		if !strings.HasPrefix(l, "✓") {
			t.Errorf("failed: %s", l)
		}
	}
	if left := sweepTargets(after, repos); len(left) != 0 {
		t.Errorf("still sweepable after the sweep: %v", left)
	}
	for _, p := range after["web-app"] {
		if p.Number == 140 && (p.ReviewDecision != "APPROVED" || p.Queue == "") {
			t.Errorf("web-app#140 not approved+queued: %+v", p)
		}
	}
}
