package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"prq/internal/core"
)

func titlePR(n int, conclusion, status string) core.PR {
	return core.PR{Repo: "repo", Number: n, StatusCheckRollup: []core.Check{{Conclusion: conclusion, Status: status}}}
}

func titleModel(prs ...core.PR) model {
	m := testModel(false)
	m.loggedIn = true
	m.screen = screenPRs
	m.chosen, m.prsFor = []string{"repo"}, "repo"
	m.prData = map[string][]core.PR{"repo": prs}
	m.lastRefresh = time.Now()
	return m
}

func TestWindowTitleShowsCheckStatus(t *testing.T) {
	pass := titlePR(1, "SUCCESS", "COMPLETED")
	fail := titlePR(2, "FAILURE", "COMPLETED")
	wait := titlePR(3, "", "IN_PROGRESS")

	tests := []struct {
		name string
		m    model
		want string
	}{
		{"all pass", titleModel(pass), "✓ prq · repo"},
		{"failing and running", titleModel(pass, fail, wait), "✗1 ●1 prq · repo"},
		{"no PRs", titleModel(), "prq · repo"},
	}
	selected := titleModel(pass, fail)
	selected.prSel = map[string]bool{prKey(pass): true}
	stale := titleModel(pass)
	stale.lastRefresh = time.Now().Add(-2 * staleAfter)
	start := titleModel(pass)
	start.screen = screenStart
	tests = append(tests, []struct {
		name string
		m    model
		want string
	}{
		{"only selected PRs count", selected, "✓ prq · repo"},
		{"stale data has no status", stale, "prq · repo"},
		{"start page", start, "prq"},
	}...)

	for _, tt := range tests {
		if got := tt.m.windowTitle(); got != tt.want {
			t.Errorf("%s: title = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestUpdateSendsTheTitleOnlyWhenItChanges(t *testing.T) {
	m := titleModel(titlePR(1, "SUCCESS", "COMPLETED"))
	size := tea.WindowSizeMsg{Width: 120, Height: 40}

	next, cmd := m.Update(size)
	if cmd == nil || next.(model).title != "✓ prq · repo" {
		t.Fatalf("first update: title = %q, cmd = %v", next.(model).title, cmd)
	}
	if _, cmd = next.(model).Update(size); cmd != nil {
		t.Error("an unchanged title was sent again")
	}
}
