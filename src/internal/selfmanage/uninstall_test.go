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
	} {
		if got := CheckRemovable(path) == nil; got != want {
			t.Errorf("CheckRemovable(%q) = %v, want %v", path, got, want)
		}
	}
}
