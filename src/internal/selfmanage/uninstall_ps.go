package selfmanage

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

// PowerShell helpers for the Windows uninstall. They live in a file without a build tag so they can
// be tested on every platform; only uninstall_windows.go uses them.

// psQuote single-quotes s as a PowerShell string.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// psEncode turns a script into the base64 text that `powershell -EncodedCommand` expects. Passing
// scripts this way avoids every quoting problem between Go, cmd and PowerShell.
func psEncode(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 0, len(u)*2)
	for _, c := range u {
		b = binary.LittleEndian.AppendUint16(b, c) // UTF-16 little endian
	}
	return base64.StdEncoding.EncodeToString(b)
}

// pathCleanupScript removes dir from the user's PATH, comparing case-insensitively, ignoring a
// trailing backslash and expanding entries such as %LOCALAPPDATA%\Programs\prq.
func pathCleanupScript(dir string) string {
	return `$dir = ` + psQuote(dir) + `
$keep = ([Environment]::GetEnvironmentVariable('Path','User') -split ';') | Where-Object {
  $_ -and ([Environment]::ExpandEnvironmentVariables($_).TrimEnd('\') -ne $dir.TrimEnd('\'))
}
[Environment]::SetEnvironmentVariable('Path', ($keep -join ';'), 'User')`
}

// deleteLaterScript deletes the renamed old program once it is no longer locked (the program is still
// closing when this starts), then the folder if nothing else is in it.
func deleteLaterScript(old, dir string) string {
	return `$old = ` + psQuote(old) + `
$dir = ` + psQuote(dir) + `
for ($i = 0; $i -lt 20 -and (Test-Path -LiteralPath $old); $i++) {
  Start-Sleep -Seconds 1
  Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue
}
if ((Test-Path -LiteralPath $dir) -and -not (Get-ChildItem -LiteralPath $dir -Force)) {
  Remove-Item -LiteralPath $dir -Force -ErrorAction SilentlyContinue
}`
}
