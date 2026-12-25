package ghcli

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"prq/internal/core"
)

func fetchDashboard(org, repo string) core.RenovateRepo {
	out, err := Run("issue", "list", "-R", org+"/"+repo, "--author", "app/renovate", "--state", "open",
		"--search", "Dependency Dashboard in:title", "--json", "number,title,body", "--limit", "5")
	if err != nil { // issues disabled, no access, ...: treat as "no dashboard"
		return core.RenovateRepo{Repo: repo}
	}
	var issues []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
	}
	if json.Unmarshal([]byte(out), &issues) != nil {
		return core.RenovateRepo{Repo: repo}
	}
	for _, is := range issues {
		if strings.Contains(is.Title, "Dependency Dashboard") {
			return core.ParseDashboard(repo, is.Number, is.Body)
		}
	}
	return core.RenovateRepo{Repo: repo}
}

// RenovateDashboards reads the dashboards of all repos concurrently; the result keeps the order of repos.
func (Backend) RenovateDashboards(org string, repos []string) []core.RenovateRepo {
	res := make([]core.RenovateRepo, len(repos))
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

// TickRenovate ticks the given boxes: it reads each dashboard again (so nothing newer is overwritten),
// ticks the boxes that are still waiting and writes the issue body back. It returns one line per item.
func (Backend) TickRenovate(org string, items []core.RenovateItem) []string {
	var order []string
	byRepo := map[string][]core.RenovateItem{}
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
		body, err := Run("api", path, "--jq", ".body")
		if err != nil {
			fail(err)
			continue
		}
		body = strings.TrimSuffix(body, "\n") // --jq adds a trailing newline
		var done []core.RenovateItem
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
		if _, err := RunIn(string(payload), "api", "-X", "PATCH", path, "--input", "-"); err != nil {
			fail(err)
			continue
		}
		for _, it := range done {
			lines = append(lines, fmt.Sprintf("✓ %s  %s  ticked – Renovate picks it up on its next run", repo, it.Title))
		}
	}
	return lines
}
