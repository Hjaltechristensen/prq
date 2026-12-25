package selfmanage

import "testing"

// uninstall must never remove anything but a program called prq.
func TestCheckRemovable(t *testing.T) {
	for path, want := range map[string]bool{
		"/home/u/.local/bin/prq":    true,
		"/home/u/bin/PRQ.EXE":       true,
		"/usr/bin/gh":               false,
		"/home/u/prq-notes.txt":     false,
		"/tmp/go-build123/exe/main": false,
		// Homebrew owns these files, so prq must leave them to `brew`.
		"/opt/homebrew/Cellar/prq/0.2.2/bin/prq":              false,
		"/home/linuxbrew/.linuxbrew/Cellar/prq/0.2.2/bin/prq": false,
	} {
		if got := CheckRemovable(path) == nil; got != want {
			t.Errorf("CheckRemovable(%q) = %v, want %v", path, got, want)
		}
	}
}
