package selfmanage

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"prq/internal/adapter/ghcli"
	"prq/internal/core"
)

// gh runs the GitHub CLI; downloads and the version lookup go through it so they also work while the
// repo is private and so the user's login is never handled here.
func gh(args ...string) (string, error) { return ghcli.Run(args...) }

// releaseRepo is where releases (and therefore updates) come from.
const releaseRepo = "Hjaltechristensen/prq"

// LatestVersion asks GitHub (through gh, so it also works for a private repo) for the newest release tag.
func LatestVersion() (string, error) {
	out, err := gh("api", "repos/"+releaseRepo+"/releases/latest", "--jq", ".tag_name")
	return core.CleanLine(strings.TrimSpace(out)), err
}

// parseVersion turns "v1.2.3" into [1 2 3]; ok is false for anything else (like "dev").
func parseVersion(v string) (parts [3]int, ok bool) {
	fields := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

// IsNewer reports whether latest is a higher version than current. Unknown formats are never "newer",
// so a development build never nags.
func IsNewer(latest, current string) bool {
	l, ok1 := parseVersion(latest)
	c, ok2 := parseVersion(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// errHomebrew is returned when prq was installed by Homebrew, which must be the only thing that
// updates or removes the files it manages.
var errHomebrew = fmt.Errorf("prq is managed by Homebrew; use `brew upgrade prq` (or `brew uninstall prq`) instead")

// managedByHomebrew reports whether the real path of the executable is inside a Homebrew Cellar.
func managedByHomebrew(exe string) bool {
	return strings.Contains(filepath.ToSlash(exe), "/Cellar/")
}

// SelfUpdate downloads the release for this OS/CPU, checks it against checksums.txt and replaces the
// running executable. The new version is used the next time the program starts.
func SelfUpdate(tag string) error {
	if _, ok := parseVersion(tag); !ok {
		return fmt.Errorf("unexpected version %q", tag)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	if managedByHomebrew(exe) {
		return errHomebrew
	}

	ext, bin := ".tar.gz", "prq"
	if runtime.GOOS == "windows" {
		ext, bin = ".zip", "prq.exe"
	}
	asset := fmt.Sprintf("prq_%s_%s%s", runtime.GOOS, runtime.GOARCH, ext)

	tmp, err := os.MkdirTemp("", "prq-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if _, err := gh("release", "download", tag, "-R", releaseRepo, "-p", asset, "-p", "checksums.txt", "-D", tmp); err != nil {
		return err
	}
	if err := verifyChecksum(filepath.Join(tmp, asset), filepath.Join(tmp, "checksums.txt"), asset); err != nil {
		return err
	}
	if err := verifyProvenance(filepath.Join(tmp, asset)); err != nil {
		return err
	}

	newExe := exe + ".new"
	if err := extractBinary(filepath.Join(tmp, asset), bin, newExe); err != nil {
		return err
	}
	if runtime.GOOS == "windows" { // a running .exe cannot be overwritten, but it can be renamed
		old := exe + ".old"
		_ = os.Remove(old) // leftover from an earlier update; fine if it is not there
		if err := os.Rename(exe, old); err != nil {
			_ = os.Remove(newExe)
			return err
		}
	}
	if err := os.Rename(newExe, exe); err != nil {
		_ = os.Remove(newExe)
		return fmt.Errorf("%w (is %s writable? otherwise re-run the install script)", err, filepath.Dir(exe))
	}
	return nil
}

// verifyProvenance asks GitHub to confirm that the file was built by this repository's release
// workflow. A checksum only proves the file is undamaged; this proves where it came from. A gh too old
// to know the command (before 2.49) skips the check; a failed check stops the update.
func verifyProvenance(file string) error {
	if _, err := gh("attestation", "--help"); err != nil {
		return nil
	}
	if _, err := gh("attestation", "verify", file, "-R", releaseRepo); err != nil {
		return fmt.Errorf("build provenance check failed, update not installed: %w", err)
	}
	return nil
}

func verifyChecksum(file, sums, name string) error {
	data, err := os.ReadFile(sums) // #nosec G304 -- path inside our own temp directory
	if err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = strings.ToLower(f[0])
		}
	}
	if want == "" {
		return fmt.Errorf("no checksum for %s in checksums.txt", name)
	}
	fh, err := os.Open(file) // #nosec G304 -- path inside our own temp directory
	if err != nil {
		return err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("checksum mismatch - the download was not installed")
	}
	return nil
}

// extractBinary copies the single file called bin out of the archive to dest. Archive paths are
// only compared by name, never used to write files, so a crafted archive cannot escape.
func extractBinary(archive, bin, dest string) error {
	var src io.Reader
	if strings.HasSuffix(archive, ".zip") {
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if path.Base(f.Name) == bin && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return err
				}
				defer rc.Close()
				src = rc
				break
			}
		}
	} else {
		fh, err := os.Open(archive) // #nosec G304 -- path inside our own temp directory
		if err != nil {
			return err
		}
		defer fh.Close()
		gz, err := gzip.NewReader(fh)
		if err != nil {
			return err
		}
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if hdr.Typeflag == tar.TypeReg && path.Base(hdr.Name) == bin {
				src = tr
				break
			}
		}
	}
	if src == nil {
		return fmt.Errorf("%s not found in the archive", bin)
	}
	// #nosec G302,G304 -- the new program must be executable (0755); dest is next to our own executable.
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(src, 200<<20)); err != nil { // a Go binary is ~10 MB
		_ = out.Close()
		_ = os.Remove(dest)
		return err
	}
	return out.Close()
}
