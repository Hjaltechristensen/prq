package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func writeTarGz(t *testing.T, file string, files map[string]string) {
	t.Helper()
	fh, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	gz := gzip.NewWriter(fh)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
}

func writeZip(t *testing.T, file string, files map[string]string) {
	t.Helper()
	fh, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	zw := zip.NewWriter(fh)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
}

func TestExtractBinary(t *testing.T) {
	dir := t.TempDir()
	// the release workflow produces "./prq" entries; names with directories must work too
	writeTarGz(t, filepath.Join(dir, "a.tar.gz"), map[string]string{"./prq": "BIN", "./README.md": "doc"})
	writeZip(t, filepath.Join(dir, "a.zip"), map[string]string{"prq.exe": "EXE", "README.md": "doc"})

	for archive, want := range map[string]string{"a.tar.gz": "BIN", "a.zip": "EXE"} {
		bin := "prq"
		if archive == "a.zip" {
			bin = "prq.exe"
		}
		dest := filepath.Join(dir, "out-"+archive)
		if err := extractBinary(filepath.Join(dir, archive), bin, dest); err != nil {
			t.Fatalf("%s: %v", archive, err)
		}
		if got, _ := os.ReadFile(dest); string(got) != want {
			t.Errorf("%s: got %q, want %q", archive, got, want)
		}
	}
	if err := extractBinary(filepath.Join(dir, "a.tar.gz"), "missing", filepath.Join(dir, "x")); err == nil {
		t.Error("expected an error when the binary is not in the archive")
	}
}

func TestVerifyChecksum(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "prq_linux_amd64.tar.gz")
	os.WriteFile(file, []byte("payload"), 0o644)
	sum := sha256.Sum256([]byte("payload"))
	sums := filepath.Join(dir, "checksums.txt")

	os.WriteFile(sums, []byte(hex.EncodeToString(sum[:])+"  prq_linux_amd64.tar.gz\n"), 0o644)
	if err := verifyChecksum(file, sums, "prq_linux_amd64.tar.gz"); err != nil {
		t.Errorf("valid checksum rejected: %v", err)
	}
	os.WriteFile(sums, []byte("0000000000000000000000000000000000000000000000000000000000000000  prq_linux_amd64.tar.gz\n"), 0o644)
	if err := verifyChecksum(file, sums, "prq_linux_amd64.tar.gz"); err == nil {
		t.Error("wrong checksum accepted")
	}
	if err := verifyChecksum(file, sums, "other.tar.gz"); err == nil {
		t.Error("missing entry accepted")
	}
}
