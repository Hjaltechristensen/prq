package ui

import (
	"testing"

	"prq/internal/adapter/demo"
)

// The Queue, Dependabot and Renovate tabs follow what the selected repos use.
func TestTabsFollowTheSelectedRepos(t *testing.T) {
	d := demo.NewInstant()
	cases := []struct {
		org, repo                   string
		queue, dependabot, renovate bool
	}{
		{"acme", "api-gateway", true, false, true},   // merge queue
		{"acme", "docs-site", false, false, true},    // Renovate only
		{"acme", "web-app", true, false, true},       // no merge queue, but a PR waits for auto-merge
		{"globex", "mobile-app", false, true, false}, // Dependabot only
		{"globex", "website", false, false, true},    // no config or dashboard: found through the PR's author
	}
	for _, c := range cases {
		m := newModel(Config{Backend: d, Org: c.org})
		m.loading = ""
		m.repoList = newList([]row{{repo: c.repo}})
		m.repoList.toggle()
		m.startLoadPRs(screenPRs)
		next, _ := m.Update(loadPRs(d, c.org, m.chosen, false)())
		m = next.(model)
		want := map[screen]bool{screenQueue: c.queue, screenDependabot: c.dependabot, screenRenovate: c.renovate}
		for s, visible := range want {
			if got := m.pageVisible(s); got != visible {
				t.Errorf("%s/%s: %s tab visible = %v, want %v", c.org, c.repo, pageNames[s], got, visible)
			}
		}
	}
}
