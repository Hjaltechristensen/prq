package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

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
