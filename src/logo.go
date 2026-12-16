package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// A tiny 5x5 block font, just the letters the banner needs.
var glyphs = map[rune][5]string{
	'P': {"████ ", "█   █", "████ ", "█    ", "█    "},
	'R': {"████ ", "█   █", "████ ", "█  █ ", "█   █"},
	'Q': {" ███ ", "█   █", "█   █", "█  █ ", " ██ █"},
	'U': {"█   █", "█   █", "█   █", "█   █", " ███ "},
	'E': {"█████", "█    ", "████ ", "█    ", "█████"},
	' ': {"   ", "   ", "   ", "   ", "   "},
}

func lerpColor(from, to string, t float64) lipgloss.Color {
	var r1, g1, b1, r2, g2, b2 int
	// the colours are constants from theme.go; a malformed one just renders as black
	_, _ = fmt.Sscanf(from, "#%02x%02x%02x", &r1, &g1, &b1)
	_, _ = fmt.Sscanf(to, "#%02x%02x%02x", &r2, &g2, &b2)
	mix := func(a, b int) int { return a + int(float64(b-a)*t) }
	return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", mix(r1, r2), mix(g1, g2), mix(b1, b2)))
}

// logo renders the banner with a horizontal colour gradient.
func logo(text string) string {
	var rows [5]string
	for _, ch := range text {
		g := glyphs[ch]
		for i := range rows {
			rows[i] += g[i] + " "
		}
	}
	width := len([]rune(rows[0]))
	lines := make([]string, len(rows))
	for i, row := range rows {
		var b strings.Builder
		for x, c := range []rune(row) {
			if c == ' ' {
				b.WriteRune(c)
				continue
			}
			col := lerpColor(logoFrom, logoTo, float64(x)/float64(max(1, width-1)))
			b.WriteString(lipgloss.NewStyle().Foreground(col).Render(string(c)))
		}
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}
