//go:build windows

package selfmanage

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	createNoWindow       = 0x08000000
	createNewProcessGrp  = 0x00000200
	powershellBaseOption = "-NoProfile"
)

// sameDir reports whether two folder paths are the same folder (case, short names and links aside).
func sameDir(a, b string) bool {
	if sa, err := os.Stat(a); err == nil {
		if sb, err := os.Stat(b); err == nil {
			return os.SameFile(sa, sb)
		}
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func powershell(script string, detached bool) *exec.Cmd {
	// #nosec G204 -- fixed program; the script is built from our own constants and the folder of this
	// executable, and is passed base64-encoded so it cannot be misread as extra arguments.
	cmd := exec.Command("powershell", powershellBaseOption, "-NonInteractive", "-WindowStyle", "Hidden",
		"-EncodedCommand", psEncode(script))
	flags := uint32(createNoWindow)
	if detached {
		flags |= createNewProcessGrp
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
	return cmd
}

// removeSelf handles Windows, where a running .exe cannot be deleted but can be renamed: it moves the
// file out of the way and starts a hidden helper that deletes it once the program has closed.
// If the program lives in the folder install.ps1 uses, that folder is removed from the user's PATH too.
func removeSelf(exe string) (string, error) {
	old := exe + ".old"
	_ = os.Remove(old) // leftover from an earlier update or install
	if err := os.Rename(exe, old); err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)

	note := ""
	if local := os.Getenv("LOCALAPPDATA"); local != "" && sameDir(dir, filepath.Join(local, "Programs", "prq")) {
		if out, err := powershell(pathCleanupScript(dir), false).CombinedOutput(); err != nil {
			note = fmt.Sprintf(" (the PATH entry could not be removed: %v %s)", err, strings.TrimSpace(string(out)))
		} else {
			note = " (and removed it from your PATH)"
		}
	}
	if err := powershell(deleteLaterScript(old, dir), true).Start(); err != nil {
		note += fmt.Sprintf(" (%s will have to be deleted by hand: %v)", old, err)
	}
	return note, nil
}
