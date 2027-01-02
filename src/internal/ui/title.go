package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"prq/internal/core"
)

// appTitle is the tab title before there is anything more to say.
const appTitle = "prq"

// Update handles msg and keeps the title of the terminal tab in step with what is shown.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.handle(msg)
	nm, ok := next.(model)
	if !ok {
		return next, cmd
	}
	if t := nm.windowTitle(); t != nm.title {
		nm.title = t
		cmd = tea.Batch(cmd, tea.SetWindowTitle(t))
	}
	return nm, cmd
}

// windowTitle is "prq", followed by the org or repo being worked on. The status of the checks comes
// first, because terminals cut long tab titles off at the end.
func (m model) windowTitle() string {
	title := appTitle
	switch {
	case !m.loggedIn || m.screen == screenStart:
		return title
	case m.screen == screenRepos || len(m.chosen) == 0:
		if m.org != "" {
			title += " · " + m.org
		}
	case len(m.chosen) == 1:
		title += " · " + m.chosen[0]
	default:
		title += fmt.Sprintf(" · %s (%d repos)", m.org, len(m.chosen))
	}
	if s := m.titleStatus(); s != "" {
		title = s + " " + title
	}
	return core.CleanLine(title)
}

// titleStatus summarises the checks of the selected PRs, or of all listed repos' PRs when none are
// selected: "✗2 ●1" (failing, running), "✓" (all passing) or "". It is only shown on the pages that
// refresh in the background, and only while the data is fresh, so the tab never shows an old state.
func (m model) titleStatus() string {
	onPRPage := m.screen == screenPRs || m.screen == screenQueue || m.screen == screenDependabot
	if !onPRPage || m.loading != "" || m.prsFor == "" || time.Since(m.lastRefresh) > staleAfter {
		return ""
	}
	count := map[string]int{}
	for _, repo := range m.chosen {
		for _, p := range m.prData[repo] {
			if len(m.prSel) == 0 || m.prSel[prKey(p)] {
				count[core.CheckState(p)]++
			}
		}
	}
	var parts []string
	if n := count["fail"]; n > 0 {
		parts = append(parts, fmt.Sprintf("✗%d", n))
	}
	if n := count["pending"]; n > 0 {
		parts = append(parts, fmt.Sprintf("●%d", n))
	}
	if len(parts) == 0 && count["pass"] > 0 {
		return "✓"
	}
	return strings.Join(parts, " ")
}
