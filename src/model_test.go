package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// In read-only mode no action may reach the confirmation dialog, and a confirmed mutating action
// must still be refused.
func TestReadOnlyRefusesChanges(t *testing.T) {
	old := readOnly
	readOnly = true
	defer func() { readOnly = old }()

	m := newModel("org", &demoBackend{})
	m.loading = "" // a fresh model starts in "Checking login…"
	m.screen = screenPRs
	m.chosen = []string{"repo"}
	pr := PR{Number: 1, Repo: "repo", Title: "t", IsDraft: true}
	m.prData = map[string][]PR{"repo": {pr}}
	m.rebuildPRs(false)

	for _, kind := range []string{"queue", "approve", "ready", "rerun"} {
		got, _ := m.prAction(kind)
		if got.(model).screen == screenConfirm {
			t.Errorf("%s reached the confirm dialog in read-only mode", kind)
		}
	}

	m.act = action{back: screenPRs, mutates: true, run: func() tea.Cmd { t.Error("mutating action ran"); return nil }}
	got, cmd := m.confirm()
	if cmd != nil || got.(model).loading != "" {
		t.Error("confirm() started a mutating action in read-only mode")
	}
}
