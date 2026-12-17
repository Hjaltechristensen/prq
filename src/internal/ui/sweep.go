package ui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"prq/internal/core"
)

// renovateSweep asks to approve and queue every core.SweepTargets PR in the selected repos.
func (m model) renovateSweep() (tea.Model, tea.Cmd) {
	if m.readOnly {
		cmd := m.setToast("Read-only mode (PRQ_READONLY) – nothing was changed")
		return m, cmd
	}
	targets := core.SweepTargets(m.prData, m.chosen)
	if len(targets) == 0 {
		cmd := m.setToast("No green Renovate PRs ready to queue")
		return m, cmd
	}
	be, org, method := m.be, m.org, methods[m.method]
	a := action{back: screenPRs, mutates: true}
	a.title = fmt.Sprintf("Sweep: approve and queue %d green Renovate PR(s) (%s)?", len(targets), method)
	a.run = func() tea.Cmd {
		return doAll(targets, func(p core.PR) (string, error) {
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
