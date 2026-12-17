package selfmanage

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf16"
)

func decodePS(t *testing.T, enc string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

func TestPSEncodeRoundTrips(t *testing.T) {
	script := "Write-Host 'æøå – “quotes” \"and\" $env:X'"
	if got := decodePS(t, psEncode(script)); got != script {
		t.Errorf("round trip changed the script: %q", got)
	}
}

func TestPSQuoteEscapesApostrophes(t *testing.T) {
	if got := psQuote(`C:\Users\O'Neil\prq`); got != `'C:\Users\O''Neil\prq'` {
		t.Errorf("psQuote = %s", got)
	}
}

func TestWindowsScriptsMentionTheRightFolders(t *testing.T) {
	dir := `C:\Users\u\AppData\Local\Programs\prq`
	if s := pathCleanupScript(dir); !strings.Contains(s, psQuote(dir)) || !strings.Contains(s, "'User'") {
		t.Errorf("PATH script does not target %s in the user PATH:\n%s", dir, s)
	}
	s := deleteLaterScript(dir+`\prq.exe.old`, dir)
	if !strings.Contains(s, psQuote(dir+`\prq.exe.old`)) || !strings.Contains(s, "Get-ChildItem") {
		t.Errorf("delete script is wrong:\n%s", s)
	}
}
