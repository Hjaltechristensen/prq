package core

import "testing"

func pass() []Check {
	return []Check{{Typename: "CheckRun", Status: "COMPLETED", Conclusion: "SUCCESS"}}
}

func TestSweepSkipsRiskyPRs(t *testing.T) {
	base := PR{Repo: "r", Mergeable: "MERGEABLE", StatusCheckRollup: pass()}
	base.Author.Login = "app/renovate"
	mk := func(f func(*PR)) map[string][]PR { p := base; f(&p); return map[string][]PR{"r": {p}} }

	cases := map[string]map[string][]PR{
		"human author":      mk(func(p *PR) { p.Author.Login = "maria" }),
		"draft":             mk(func(p *PR) { p.IsDraft = true }),
		"conflict":          mk(func(p *PR) { p.Mergeable = "CONFLICTING" }),
		"changes requested": mk(func(p *PR) { p.ReviewDecision = "CHANGES_REQUESTED" }),
		"already queued":    mk(func(p *PR) { p.Queue = "AUTO-MERGE" }),
		"failing checks": mk(func(p *PR) {
			p.StatusCheckRollup = []Check{{Typename: "CheckRun", Status: "COMPLETED", Conclusion: "FAILURE"}}
		}),
		"pending checks": mk(func(p *PR) { p.StatusCheckRollup = []Check{{Typename: "CheckRun", Status: "IN_PROGRESS"}} }),
		"no checks":      mk(func(p *PR) { p.StatusCheckRollup = nil }),
	}
	for name, data := range cases {
		if got := SweepTargets(data, []string{"r"}); len(got) != 0 {
			t.Errorf("%s: swept %v", name, got)
		}
	}
	if got := SweepTargets(mk(func(*PR) {}), []string{"r"}); len(got) != 1 {
		t.Errorf("a plain green Renovate PR must be swept, got %v", got)
	}
	// repos that are not selected are never touched
	if got := SweepTargets(mk(func(*PR) {}), []string{"other"}); len(got) != 0 {
		t.Errorf("unselected repo swept: %v", got)
	}
}

func TestCheckState(t *testing.T) {
	run := func(status, conclusion string) Check {
		return Check{Typename: "CheckRun", Status: status, Conclusion: conclusion}
	}
	cases := []struct {
		name   string
		checks []Check
		want   string
	}{
		{"none", nil, "none"},
		{"all green", []Check{run("COMPLETED", "SUCCESS"), run("COMPLETED", "SKIPPED")}, "pass"},
		{"one pending", []Check{run("COMPLETED", "SUCCESS"), run("IN_PROGRESS", "")}, "pending"},
		{"fail beats pending", []Check{run("IN_PROGRESS", ""), run("COMPLETED", "FAILURE")}, "fail"},
		{"failed status context", []Check{{Typename: "StatusContext", State: "FAILURE"}}, "fail"},
	}
	for _, c := range cases {
		if got := CheckState(PR{StatusCheckRollup: c.checks}); got != c.want {
			t.Errorf("%s: CheckState = %q, want %q", c.name, got, c.want)
		}
	}
}
