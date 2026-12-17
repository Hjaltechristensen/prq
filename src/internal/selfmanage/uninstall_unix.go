//go:build !windows

package selfmanage

import "os"

// removeSelf deletes the executable; on Linux and macOS that is allowed while it is running.
func removeSelf(exe string) (string, error) {
	if err := os.Remove(exe); err != nil {
		return "", err
	}
	return "", nil
}
