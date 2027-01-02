package core

import (
	"regexp"
	"strconv"
	"strings"
)

// Renovate keeps a "Dependency Dashboard" issue per repo. Updates that are waiting (rate-limited,
// pending approval, scheduled, blocked) are checkboxes in the issue body; ticking one makes Renovate
// create the PR. The boxes of PRs that already exist ask Renovate to rebase them.

// RenovateItem is one unticked box in a dashboard.
type RenovateItem struct {
	Repo    string
	IssueNo int
	Marker  string // text inside <!-- ... -->, e.g. "unlimit-branch=renovate/foo"
	Section string
	Title   string
	PR      int
}

// RenovateRepo is the parsed dashboard of one repo.
type RenovateRepo struct {
	Repo    string
	IssueNo int // 0: the repo has no dashboard
	Items   []RenovateItem
	Open    int // PRs Renovate has already created
}

var (
	rvLine = regexp.MustCompile(`^\s*- \[ \] <!-- ([^>]*?) -->(.*)$`)
	rvLink = regexp.MustCompile(`\[([^\]]*)\]\(([^)]*)\)`)
	rvPull = regexp.MustCompile(`pull/(\d+)`)
)

// OpenSection is the dashboard section with the PRs Renovate has already created. Its boxes ask
// Renovate to rebase a PR (or all of them); every other section holds updates that are still waiting.
const OpenSection = "Open"

// SectionLabel is the short chip shown in front of an item.
func SectionLabel(section string) string {
	switch section {
	case "Pending Approval":
		return "approval"
	case "Rate-Limited":
		return "rate-limited"
	case "PR Creation Approval Required":
		return "approve PR"
	case "Awaiting Schedule":
		return "scheduled"
	case "Edited/Blocked":
		return "blocked"
	case OpenSection:
		return "rebase"
	}
	return strings.ToLower(section)
}

// Waiting reports whether the item is an update held back by Renovate, as opposed to a rebase box.
func (it RenovateItem) Waiting() bool { return it.Section != OpenSection }

// Waiting counts the items that are held back (rebase boxes excluded).
func (r RenovateRepo) Waiting() int {
	n := 0
	for _, it := range r.Items {
		if it.Waiting() {
			n++
		}
	}
	return n
}

// ParseDashboard extracts the unchecked, actionable boxes: held-back updates and the rebase boxes of
// open PRs. The "run again" box and everything from "Detected Dependencies" on are left out.
func ParseDashboard(repo string, issueNo int, body string) RenovateRepo {
	res := RenovateRepo{Repo: repo, IssueNo: issueNo}
	section := ""
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r", ""), "\n") {
		if strings.HasPrefix(line, "## ") {
			section = strings.TrimSpace(line[3:])
			if section == "Detected Dependencies" {
				break
			}
			continue
		}
		m := rvLine.FindStringSubmatch(line)
		if m != nil && section == OpenSection && strings.HasPrefix(m[1], "rebase-branch=") {
			res.Open++
		}
		if m == nil || m[1] == "manual job" {
			continue
		}
		it := RenovateItem{Repo: repo, IssueNo: issueNo, Marker: m[1], Section: section}
		rest := strings.TrimSpace(m[2])
		if l := rvLink.FindStringSubmatch(rest); l != nil {
			it.Title = l[1]
			if p := rvPull.FindStringSubmatch(l[2]); p != nil {
				it.PR, _ = strconv.Atoi(p[1])
			}
		} else {
			it.Title = strings.TrimSpace(strings.ReplaceAll(rest, "**", ""))
		}
		if m[1] == "rebase-all-open-prs" {
			it.Title = "Rebase all open PRs" // Renovate's own text is a long sentence
		}
		it.Title, it.Section = CleanLine(it.Title), CleanLine(it.Section)
		res.Items = append(res.Items, it)
	}
	return res
}

// IsRenovate reports whether a PR author is the Renovate bot (the GitHub app or a self-hosted bot).
func IsRenovate(login string) bool {
	return strings.Contains(strings.ToLower(login), "renovate")
}

// SweepTargets picks the Renovate and Dependabot PRs that are safe to approve and queue in one go: green checks, not a
// draft, no merge conflict, nobody has asked for changes and they are not queued already. Filters on
// the PR page do not matter here; the sweep always looks at every selected repo.
func SweepTargets(byRepo map[string][]PR, repos []string) []PR {
	var out []PR
	for _, repo := range repos {
		for _, p := range byRepo[repo] {
			switch {
			case !IsRenovate(p.Author.Login) && !IsDependabot(p.Author.Login),
				p.IsDraft,
				p.Mergeable == "CONFLICTING",
				p.ReviewDecision == "CHANGES_REQUESTED",
				p.Queue != "",
				CheckState(p) != "pass":
				continue
			}
			out = append(out, p)
		}
	}
	return out
}
