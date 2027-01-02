package demo

import (
	"strconv"
	"strings"
	"testing"

	"prq/internal/core"
)

func TestDemoHasData(t *testing.T) {
	d := NewInstant()
	orgs, _ := d.Orgs()
	if len(orgs) < 2 {
		t.Fatalf("orgs = %v", orgs)
	}
	repos, err := d.Repos("acme")
	if err != nil || len(repos) == 0 {
		t.Fatalf("repos = %v, err = %v", repos, err)
	}
	prs, _, _ := d.OpenPRs("acme", repos)
	total := 0
	for _, l := range prs {
		total += len(l)
	}
	s, _ := d.Stats("acme")
	if total == 0 || s.Open != total || s.Renovate == 0 || s.Queued == 0 {
		t.Errorf("stats %+v do not match %d PRs", s, total)
	}
	for _, l := range prs {
		for _, p := range l {
			if !strings.HasPrefix(p.URL, "https://demo.invalid/") {
				t.Errorf("demo URL points somewhere real: %s", p.URL)
			}
		}
	}
}

func TestDemoActionsChangeState(t *testing.T) {
	d := NewInstant()
	find := func(repo string, n int) core.PR {
		prs, _, _ := d.OpenPRs("acme", []string{repo})
		for _, p := range prs[repo] {
			if p.Number == n {
				return p
			}
		}
		t.Fatalf("PR %s#%d missing", repo, n)
		return core.PR{}
	}

	pr := find("api-gateway", 101)
	if _, err := d.Approve("acme", pr); err != nil {
		t.Fatal(err)
	}
	if find("api-gateway", 101).ReviewDecision != "APPROVED" {
		t.Error("approve did not stick")
	}
	if _, err := d.Queue("acme", "squash", pr); err != nil {
		t.Fatal(err)
	}
	if q := find("api-gateway", 101).Queue; !strings.HasPrefix(q, "IN QUEUE") {
		t.Errorf("api-gateway has a merge queue, got %q", q)
	}
	if _, err := d.Queue("acme", "squash", find("docs-site", 29)); err == nil {
		t.Error("a PR with conflicts must not be queued")
	}
	if _, err := d.MarkReady("acme", find("api-gateway", 91)); err != nil || find("api-gateway", 91).IsDraft {
		t.Error("mark ready did not stick")
	}
}

func TestDemoRenovateTick(t *testing.T) {
	d := NewInstant()
	boards := d.RenovateDashboards("acme", []string{"api-gateway"})
	if len(boards) != 1 || len(boards[0].Items) == 0 {
		t.Fatalf("no dashboard items: %+v", boards)
	}
	it := boards[0].Items[0]
	before, _, _ := d.OpenPRs("acme", []string{"api-gateway"})
	lines := d.TickRenovate("acme", []core.RenovateItem{it})
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "✓") {
		t.Fatalf("lines = %v", lines)
	}
	after, _, _ := d.OpenPRs("acme", []string{"api-gateway"})
	if len(after["api-gateway"]) != len(before["api-gateway"])+1 {
		t.Error("ticking an unlimit box should make Renovate open a PR")
	}
	if again := d.TickRenovate("acme", []core.RenovateItem{it}); !strings.HasPrefix(again[0], "✗") {
		t.Error("an already ticked box must not be ticked twice")
	}
}

// The sweep rule applied to the demo data must find exactly the green Renovate PRs that are free to queue.
func TestDemoDataSweepTargets(t *testing.T) {
	d := NewInstant()
	repos, _ := d.Repos("acme")
	prs, _, _ := d.OpenPRs("acme", repos)

	want := map[string]bool{
		"api-gateway#101": true, "api-gateway#102": true, "billing-service#55": true,
		"docs-site#31": true, "docs-site#32": true, "web-app#140": true,
	}
	for _, p := range core.SweepTargets(prs, repos) {
		k := p.Repo + "#" + strconv.Itoa(p.Number)
		if !want[k] {
			t.Errorf("%s must not be swept", k)
		}
		delete(want, k)
	}
	for k := range want {
		t.Errorf("%s should have been swept", k)
	}
}
