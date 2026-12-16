//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// removeSelf handles Windows, where a running .exe cannot be deleted but can be renamed: it moves the
// file out of the way and starts a small hidden helper that deletes it once the program has closed.
// If the program lives in the folder install.ps1 uses, that folder is removed from the user's PATH too.
func removeSelf(exe string) (string, error) {
	old := exe + ".old"
	_ = os.Remove(old) // leftover from an earlier update or install
	if err := os.Rename(exe, old); err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)

	// wait ~3 seconds, delete the renamed file, then the folder if it is empty (rmdir refuses otherwise)
	script := `ping -n 4 127.0.0.1 >nul & del /f /q "` + old + `" & rmdir "` + dir + `"`
	helper := exec.Command("cmd", "/C", script)
	helper.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	_ = helper.Start()                                                                       // best effort; the .old file is harmless if it fails

	note := ""
	if installDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "prq"); os.Getenv("LOCALAPPDATA") != "" &&
		strings.EqualFold(dir, installDir) {
		// the folder name is ours and contains no quote characters, so single-quoting is safe
		ps := `$d=[Environment]::GetEnvironmentVariable('Path','User') -split ';' | Where-Object { $_ -and $_ -ne '` + dir + `' };` +
			`[Environment]::SetEnvironmentVariable('Path', ($d -join ';'), 'User')`
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if cmd.Run() == nil {
			note = " (and removed it from your PATH)"
		}
	}
	return note, nil
}
