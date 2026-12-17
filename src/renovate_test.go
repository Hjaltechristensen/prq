package main

import "testing"

const sampleDashboard = `This issue lists Renovate updates and detected dependencies.

## Rate-Limited

The following updates are currently rate-limited. To force their creation now, click on a checkbox below.

 - [ ] <!-- unlimit-branch=renovate/vitest-5.x -->[Update dependency vitest to v5](../pull/30)
 - [ ] <!-- unlimit-branch=renovate/major-angular -->Update angular monorepo to v22 (` + "`@angular/core`" + `)
 - [ ] <!-- create-all-rate-limited-prs -->**Click on this checkbox to create all rate-limited PRs at once**

## Pending Approval

 - [x] <!-- approve-branch=renovate/already-done -->Update already done

## Open

 - [ ] <!-- rebase-branch=renovate/open-one -->[Update dependency foo to v1](../pull/52)
 - [ ] <!-- rebase-all-open-prs -->**Click on this checkbox to rebase all open PRs at once**

## Detected Dependencies

 - [ ] <!-- manual job -->Check this box to trigger a request for Renovate to run again on this repository
`

func TestCleanStripsTerminalControlCodes(t *testing.T) {
	evil := "fix\x1b[2J\x1b]52;c;ZXZpbA==\x07 bug\r\x00"
	if got := cleanLine(evil); got != "fix[2J]52;c;ZXZpbA== bug" {
		t.Errorf("control characters survived: %q", got)
	}
	if got := clean("a\tb\nc"); got != "a b\nc" {
		t.Errorf("clean(tab/newline) = %q", got)
	}
}

func TestIsNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v1.0.0", "v0.9.9", true},
		{"v0.10.0", "v0.9.0", true}, // numeric, not alphabetical
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.2.0", "dev", false}, // development builds never nag
		{"garbage", "v0.1.0", false},
	}
	for _, c := range cases {
		if got := isNewer(c.latest, c.current); got != c.want {
			t.Errorf("isNewer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func TestParseDashboard(t *testing.T) {
	got := parseDashboard("repo", 9, sampleDashboard)
	if got.IssueNo != 9 || len(got.Items) != 5 || got.waiting() != 3 || got.Open != 1 {
		t.Fatalf("want 5 items (3 waiting, 2 rebase boxes, 1 open PR) for issue 9, got %+v", got)
	}
	first := got.Items[0]
	if first.Marker != "unlimit-branch=renovate/vitest-5.x" || first.Title != "Update dependency vitest to v5" ||
		first.PR != 30 || first.Section != "Rate-Limited" {
		t.Errorf("unexpected first item: %+v", first)
	}
	if got.Items[1].PR != 0 || got.Items[1].Title == "" {
		t.Errorf("item without PR link: %+v", got.Items[1])
	}
	if got.Items[2].Marker != "create-all-rate-limited-prs" {
		t.Errorf("bulk item: %+v", got.Items[2])
	}
	rebase := got.Items[3]
	if rebase.Marker != "rebase-branch=renovate/open-one" || rebase.PR != 52 || rebase.waiting() ||
		rvSectionLabel(rebase.Section) != "rebase" {
		t.Errorf("rebase box: %+v", rebase)
	}
	if all := got.Items[4]; all.Marker != "rebase-all-open-prs" || all.Title != "Rebase all open PRs" {
		t.Errorf("rebase-all box: %+v", all)
	}
}
