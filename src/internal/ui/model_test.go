package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"prq/internal/adapter/demo"
	"prq/internal/core"
)

func testModel(readOnly bool) model {
	m := newModel(Config{Backend: demo.NewInstant(), Org: "acme", Version: "v0.0.0-test", ReadOnly: readOnly})
	m.loading = "" // a fresh model starts in "Checking login…"
	return m
}

// In read-only mode no action may reach the confirmation dialog, and a confirmed mutating action
// must still be refused.
func TestReadOnlyRefusesChanges(t *testing.T) {
	m := testModel(true)
	m.screen = screenPRs
	m.chosen = []string{"repo"}
	pr := core.PR{Number: 1, Repo: "repo", Title: "t", IsDraft: true}
	m.prData = map[string][]core.PR{"repo": {pr}}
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

// The demo adapter is a stand-in: no login, logout, uninstall or update check.
func TestDemoStartMenuHasNoLogoutOrUninstall(t *testing.T) {
	m := testModel(false)
	m.loggedIn = true
	for _, it := range m.startItems() {
		if it.id == "logout" || it.id == "uninstall" || it.id == "login" {
			t.Errorf("demo start menu offers %q", it.id)
		}
	}
	if m.checkUpdate() != nil {
		t.Error("demo mode must not check for updates")
	}
}

// Switching account fetches only the overview at once; the repositories wait for the settle timer.
func TestSwitchOrgDefersRepoFetch(t *testing.T) {
	m := testModel(false)
	m.loggedIn, m.orgs, m.org, m.reposFor = true, []string{"acme", "globex"}, "acme", "acme"

	got, _ := m.switchOrg(1)
	m = got.(model)
	if m.org != "globex" || m.loading != "" || m.reposInFlight != "" || len(m.repos) != 0 {
		t.Fatalf("switch must not fetch repos: org=%q loading=%q inFlight=%q", m.org, m.loading, m.reposInFlight)
	}

	// A timer from an earlier switch does nothing.
	got, cmd := m.Update(orgSettledMsg{m.orgSeq - 1})
	if cmd != nil || got.(model).reposInFlight != "" {
		t.Error("a stale settle timer fetched repos")
	}
	// The current one starts the fetch.
	got, cmd = m.Update(orgSettledMsg{m.orgSeq})
	if cmd == nil || got.(model).reposInFlight != "globex" {
		t.Error("the settle timer did not start the repo fetch")
	}
}

// Repositories that arrive for an account the picker has left must be dropped.
func TestStaleReposAreIgnored(t *testing.T) {
	m := testModel(false)
	m.loggedIn, m.orgs, m.org = true, []string{"acme", "globex"}, "globex"
	got, _ := m.Update(reposMsg{org: "acme", orgs: m.orgs, repos: []string{"old"}})
	if g := got.(model); len(g.repos) != 0 || g.reposFor != "" {
		t.Errorf("stale repos were applied: %v for %q", g.repos, g.reposFor)
	}
}

// Continue before the repositories have arrived waits for them and then opens the page.
func TestContinueWaitsForRepos(t *testing.T) {
	m := testModel(false)
	m.loggedIn, m.orgs, m.org, m.screen = true, []string{"acme", "globex"}, "globex", screenStart
	got, cmd := m.switchTab(1)
	m = got.(model)
	if cmd == nil || m.loading == "" || !m.wantRepos || m.reposInFlight != "globex" {
		t.Fatal("Continue did not start fetching the repositories")
	}
	got, _ = m.Update(reposMsg{org: "globex", orgs: m.orgs, repos: []string{"r1"}})
	m = got.(model)
	if m.screen != screenRepos || m.loading != "" || m.wantRepos {
		t.Errorf("repos page not opened: screen=%v loading=%q want=%v", m.screen, m.loading, m.wantRepos)
	}
}

// The overview cards are always there and always the same width, loaded or not.
func TestStatCardsAreEqualWidthAndAlwaysShown(t *testing.T) {
	m := testModel(false)
	m.width = 120
	loading := m.statCards()
	m.stats = &core.Stats{Open: 12, Green: 3, Failing: 0, Pending: 1234567, Queued: 2, Renovate: 40}
	loaded := m.statCards()
	if lipgloss.Width(loading) != lipgloss.Width(loaded) {
		t.Errorf("cards change width when numbers arrive: %d -> %d", lipgloss.Width(loading), lipgloss.Width(loaded))
	}
	top := strings.Split(loaded, "\n")[0]
	if n := strings.Count(top, "╮"); n != 6 || lipgloss.Width(top)%n != 0 {
		t.Errorf("want 6 equal cards, got %d corners on a %d wide row", n, lipgloss.Width(top))
	}
}

// The refresh clock starts empty, ends full and never leaves the glyph range.
func TestRefreshClockFillsUp(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		next time.Time
		want string
	}{
		{now.Add(refreshEvery), "○"},
		{now.Add(refreshEvery / 2), "◑"},
		{now.Add(time.Second), "●"},
		{now.Add(-time.Minute), "●"},     // overdue: still full
		{now.Add(2 * refreshEvery), "○"}, // far away: still empty
	} {
		if got := refreshClock(c.next); got != c.want {
			t.Errorf("clock %v away = %q, want %q", time.Until(c.next).Round(time.Second), got, c.want)
		}
	}
}

// The version and read-only state come from the Config, not from globals.
func TestConfigReachesTheModel(t *testing.T) {
	m := testModel(true)
	if m.version != "v0.0.0-test" || !m.readOnly || m.org != "acme" {
		t.Errorf("config not applied: version=%q readOnly=%v org=%q", m.version, m.readOnly, m.org)
	}
	if m = testModel(false); m.readOnly {
		t.Error("read-only must be off unless the config says so")
	}
}
