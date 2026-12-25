// Package selfmanage keeps prq itself in order: updating to a newer release and uninstalling.
package selfmanage

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Uninstalling removes prq's own executable and nothing else: not gh, not your login, not any
// other folder. prq keeps no settings or data, so there is nothing more to clean up.

// OwnExecutable is the real path of the running program.
func OwnExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// CheckRemovable refuses anything that is not a program called prq / prq.exe, so a mistake can never
// delete some other file.
func CheckRemovable(path string) error {
	if managedByHomebrew(path) {
		return errHomebrew
	}
	switch strings.ToLower(filepath.Base(path)) {
	case "prq", "prq.exe":
		return nil
	}
	return fmt.Errorf("refusing to remove %s: it is not called prq", path)
}

// Goodbye is shown after a successful uninstall, both on the command line and in the program.
const Goodbye = "Goodbye! To install prq again, see https://github.com/Hjaltechristensen/prq#install"

// Uninstall removes the running program and returns a message describing what was done.
func Uninstall() (string, error) {
	exe, err := OwnExecutable()
	if err != nil {
		return "", err
	}
	if err := CheckRemovable(exe); err != nil {
		return "", err
	}
	note, err := removeSelf(exe) // platform specific
	if err != nil {
		return "", err
	}
	return "Removed " + exe + note, nil
}

// UninstallCLI is `prq uninstall [--yes]`.
func UninstallCLI(args []string) error {
	yes := false
	for _, a := range args {
		if a != "--yes" && a != "-y" {
			return fmt.Errorf("unknown option %q (usage: prq uninstall [--yes])", a)
		}
		yes = true
	}
	exe, err := OwnExecutable()
	if err != nil {
		return err
	}
	if err := CheckRemovable(exe); err != nil {
		return err
	}
	if !yes {
		fmt.Printf("Remove %s ? Your GitHub login and the gh CLI are not touched. [y/N] ", exe)
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Println("Cancelled.")
			return nil
		}
	}
	msg, err := Uninstall()
	if err != nil {
		return err
	}
	fmt.Println(msg)
	fmt.Println(Goodbye)
	return nil
}
