package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// isRenovate reports whether a PR author is the Renovate bot (the GitHub app or a self-hosted bot).
func isRenovate(login string) bool {
	return strings.Contains(strings.ToLower(login), "renovate")
}

// sweepTargets picks the Renovate PRs that are safe to approve and queue in one go: green checks, not a
// draft, no merge conflict, nobody has asked for changes and they are not queued already. Filters on
// the PR page do not matter here; the sweep always looks at every selected repo.
func sweepTargets(byRepo map[string][]PR, repos []string) []PR {
	var out []PR
	for _, repo := range repos {
		for _, p := range byRepo[repo] {
			switch {
			case !isRenovate(p.Author.Login),
				p.IsDraft,
				p.Mergeable == "CONFLICTING",
				p.ReviewDecision == "CHANGES_REQUESTED",
				p.Queue != "",
				checkState(p) != "pass":
				continue
			}
			out = append(out, p)
		}
	}
	return out
}

// renovateSweep asks to approve and queue every sweepTargets PR in the selected repos.
func (m model) renovateSweep() (tea.Model, tea.Cmd) {
	if readOnly {
		cmd := m.setToast("Read-only mode (PRQ_READONLY) – nothing was changed")
		return m, cmd
	}
	targets := sweepTargets(m.prData, m.chosen)
	if len(targets) == 0 {
		cmd := m.setToast("No green Renovate PRs ready to queue")
		return m, cmd
	}
	be, org, method := m.be, m.org, methods[m.method]
	a := action{back: screenPRs, mutates: true}
	a.title = fmt.Sprintf("Sweep: approve and queue %d green Renovate PR(s) (%s)?", len(targets), method)
	a.run = func() tea.Cmd {
		return doAll(targets, func(p PR) (string, error) {
			approved := ""
			if p.ReviewDecision != "APPROVED" {
				if _, err := be.Approve(org, p); err != nil {
					return "", fmt.Errorf("not approved, so not queued: %w", err)
				}
				approved = "approved, "
			}
			msg, err := be.Queue(org, method, p)
			if err != nil {
				return "", fmt.Errorf("%sbut not queued: %w", approved, err)
			}
			return approved + msg, nil
		})
	}
	for _, t := range targets {
		a.lines = append(a.lines, fmt.Sprintf("%s#%d  %s", t.Repo, t.Number, trunc(t.Title, 50)))
	}
	m.act = a
	m.confirmYes = false // like every change: "No" until the user chooses otherwise
	m.screen = screenConfirm
	return m, nil
}
