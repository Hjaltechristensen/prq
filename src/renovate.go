package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Renovate keeps a "Dependency Dashboard" issue per repo. Updates that are waiting (rate-limited,
// pending approval, scheduled, blocked) are checkboxes in the issue body; ticking one makes Renovate
// create the PR. We do the same by editing the body through the API.

type rvItem struct {
	Repo    string
	IssueNo int
	Marker  string // text inside <!-- ... -->, e.g. "unlimit-branch=renovate/foo"
	Section string
	Title   string
	PR      int
}

type rvRepo struct {
	Repo    string
	IssueNo int // 0: the repo has no dashboard
	Items   []rvItem
	Open    int // PRs Renovate has already created
}

var (
	rvLine = regexp.MustCompile(`^\s*- \[ \] <!-- ([^>]*?) -->(.*)$`)
	rvLink = regexp.MustCompile(`\[([^\]]*)\]\(([^)]*)\)`)
	rvPull = regexp.MustCompile(`pull/(\d+)`)
)

// rvSectionLabel is the short chip shown in front of an item.
func rvSectionLabel(section string) string {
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
	case rvOpenSection:
		return "rebase"
	}
	return strings.ToLower(section)
}

// rvOpenSection is the dashboard section with the PRs Renovate has already created. Its boxes ask
// Renovate to rebase a PR (or all of them); every other section holds updates that are still waiting.
const rvOpenSection = "Open"

// waiting reports whether the item is an update held back by Renovate, as opposed to a rebase box.
func (it rvItem) waiting() bool { return it.Section != rvOpenSection }

// waiting counts the items that are held back (rebase boxes excluded).
func (r rvRepo) waiting() int {
	n := 0
	for _, it := range r.Items {
		if it.waiting() {
			n++
		}
	}
	return n
}

// parseDashboard extracts the unchecked, actionable boxes: held-back updates and the rebase boxes of
// open PRs. The "run again" box and everything from "Detected Dependencies" on are left out.
func parseDashboard(repo string, issueNo int, body string) rvRepo {
	res := rvRepo{Repo: repo, IssueNo: issueNo}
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
		if m != nil && section == rvOpenSection && strings.HasPrefix(m[1], "rebase-branch=") {
			res.Open++
		}
		if m == nil || m[1] == "manual job" {
			continue
		}
		it := rvItem{Repo: repo, IssueNo: issueNo, Marker: m[1], Section: section}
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
		it.Title, it.Section = cleanLine(it.Title), cleanLine(it.Section)
		res.Items = append(res.Items, it)
	}
	return res
}

func fetchDashboard(org, repo string) rvRepo {
	out, err := gh("issue", "list", "-R", org+"/"+repo, "--author", "app/renovate", "--state", "open",
		"--search", "Dependency Dashboard in:title", "--json", "number,title,body", "--limit", "5")
	if err != nil { // issues disabled, no access, ...: treat as "no dashboard"
		return rvRepo{Repo: repo}
	}
	var issues []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
	}
	if json.Unmarshal([]byte(out), &issues) != nil {
		return rvRepo{Repo: repo}
	}
	for _, is := range issues {
		if strings.Contains(is.Title, "Dependency Dashboard") {
			return parseDashboard(repo, is.Number, is.Body)
		}
	}
	return rvRepo{Repo: repo}
}

// fetchRenovate reads the dashboards of all repos concurrently; the result keeps the order of repos.
func fetchRenovate(org string, repos []string) []rvRepo {
	res := make([]rvRepo, len(repos))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, repo := range repos {
		wg.Add(1)
		go func(i int, repo string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res[i] = fetchDashboard(org, repo)
		}(i, repo)
	}
	wg.Wait()
	return res
}

// triggerRenovate ticks the given boxes. The body is re-read right before editing, so a stale list
// never overwrites newer changes in the issue. Returns one result line per item.
func triggerRenovate(org string, items []rvItem) []string {
	var order []string
	byRepo := map[string][]rvItem{}
	for _, it := range items {
		if _, ok := byRepo[it.Repo]; !ok {
			order = append(order, it.Repo)
		}
		byRepo[it.Repo] = append(byRepo[it.Repo], it)
	}
	var lines []string
	for _, repo := range order {
		its := byRepo[repo]
		fail := func(err error) {
			for _, it := range its {
				lines = append(lines, fmt.Sprintf("✗ %s  %s: %v", repo, it.Title, err))
			}
		}
		path := fmt.Sprintf("repos/%s/%s/issues/%d", org, repo, its[0].IssueNo)
		body, err := gh("api", path, "--jq", ".body")
		if err != nil {
			fail(err)
			continue
		}
		body = strings.TrimSuffix(body, "\n") // --jq adds a trailing newline
		var done []rvItem
		for _, it := range its {
			needle := "- [ ] <!-- " + it.Marker + " -->"
			if !strings.Contains(body, needle) {
				lines = append(lines, fmt.Sprintf("✗ %s  %s: no longer waiting in the dashboard", repo, it.Title))
				continue
			}
			body = strings.Replace(body, needle, "- [x] <!-- "+it.Marker+" -->", 1)
			done = append(done, it)
		}
		if len(done) == 0 {
			continue
		}
		payload, _ := json.Marshal(map[string]string{"body": body})
		if _, err := ghIn(string(payload), "api", "-X", "PATCH", path, "--input", "-"); err != nil {
			fail(err)
			continue
		}
		for _, it := range done {
			lines = append(lines, fmt.Sprintf("✓ %s  %s  ticked – Renovate picks it up on its next run", repo, it.Title))
		}
	}
	return lines
}
