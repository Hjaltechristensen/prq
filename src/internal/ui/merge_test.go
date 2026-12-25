package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"prq/internal/core"
)

func mergeModel(readOnly bool, pr core.PR) model {
	m := testModel(readOnly)
	m.screen, m.chosen, m.width = screenPRs, []string{pr.Repo}, 140
	m.prData = map[string][]core.PR{pr.Repo: {pr}}
	m.rebuildPRs(false)
	return m
}

func press(m model, key string) model {
	got, _ := m.onKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	return got.(model)
}

func queueTitle(m model) string {
	got, _ := m.prAction("queue")
	return got.(model).act.title
}

// Only a ready PR is merged directly, and the dialog says so before anything happens.
func TestQueueSaysWhenItMerges(t *testing.T) {
	pr := core.PR{Number: 1, Repo: "repo", Title: "t", BaseRefName: "main"}
	if title := queueTitle(mergeModel(false, pr)); strings.Contains(title, "MERGE") {
		t.Errorf("a PR that is not ready would be merged: %q", title)
	}
	pr.MergeNow = true
	got, _ := mergeModel(false, pr).prAction("queue")
	a := got.(model).act
	if !strings.Contains(a.title, "MERGE 1") || !strings.Contains(a.lines[0], "→ main") || got.(model).confirmYes {
		t.Errorf("merge dialog: %q %q", a.title, a.lines)
	}
}

// "A" turns admin bypass on and off; it is shown only while on and refused in read-only mode.
func TestAdminBypass(t *testing.T) {
	pr := core.PR{Number: 1, Repo: "repo", Title: "t", Queue: "AUTO-MERGE"}
	m := mergeModel(false, pr)
	if strings.Contains(m.statusBar("PRS", ""), "ADMIN") {
		t.Error("badge shown while off")
	}
	on := press(m, "A")
	if !on.adminBypass || !strings.Contains(on.statusBar("PRS", ""), "ADMIN BYPASS") {
		t.Error("admin bypass not on or not shown")
	}
	if title := queueTitle(on); !strings.Contains(title, "ADMIN BYPASS") {
		t.Errorf("dialog does not mention the bypass: %q", title)
	}
	if press(on, "A").adminBypass {
		t.Error("admin bypass did not turn off")
	}
	if press(mergeModel(true, pr), "A").adminBypass {
		t.Error("admin bypass turned on in read-only mode")
	}
}
