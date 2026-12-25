package ui

import "github.com/charmbracelet/lipgloss"

type theme struct {
	name                                                                       string
	highlight, purple, pink, green, red, yellow, text, bar, grey, logoA, logoB string
}

var themes = []theme{
	{"purple", "#874BFD", "#7D56F4", "#F25D94", "#73F59F", "#FF6B81", "#F5C542", "#FFFDF5", "#353533", "#888B7E", "#F25D94", "#7D56F4"},
	{"ocean", "#2E86DE", "#1B6CA8", "#00C2D1", "#6BE3A8", "#FF6B6B", "#F7D154", "#F4FBFF", "#1E2A35", "#7B8B99", "#00E5D4", "#2E86DE"},
	{"forest", "#3A9D5D", "#2F7D4B", "#E6A23C", "#8BE28B", "#E5736B", "#E9D758", "#F6FFF2", "#25302A", "#8A9A86", "#8BE28B", "#E6A23C"},
	{"sunset", "#E8590C", "#C2255C", "#FF922B", "#94D82D", "#FF6B6B", "#FFD43B", "#FFF9F0", "#3B2F2F", "#A39590", "#FFD43B", "#C2255C"},
}

var themeIdx int

// colours and styles are rebuilt by applyTheme, so a theme switch takes effect immediately.
var (
	colHighlight, colPurple, colPink, colGreen, colRed, colYellow, colText, colBar, colGrey lipgloss.Color
	logoFrom, logoTo                                                                        string

	plain, bold, dim, green, red, yellow, pinkBold lipgloss.Style

	inactiveTab, activeTab, tabGap lipgloss.Style
	repoBadge                      lipgloss.Style
	statusKey, statusText          lipgloss.Style
	statusOrg, statusMethod        lipgloss.Style
	statusAlert                    lipgloss.Style
	dialogBox, errorBox            lipgloss.Style
	button, buttonOn               lipgloss.Style
	toastStyle, cardStyle          lipgloss.Style
)

func init() { applyTheme(0) }

func tabBorder(left, middle, right string) lipgloss.Border {
	b := lipgloss.RoundedBorder()
	b.BottomLeft, b.Bottom, b.BottomRight = left, middle, right
	return b
}

func applyTheme(i int) {
	t := themes[i]
	themeIdx = i
	colHighlight, colPurple, colPink = lipgloss.Color(t.highlight), lipgloss.Color(t.purple), lipgloss.Color(t.pink)
	colGreen, colRed, colYellow = lipgloss.Color(t.green), lipgloss.Color(t.red), lipgloss.Color(t.yellow)
	colText, colBar, colGrey = lipgloss.Color(t.text), lipgloss.Color(t.bar), lipgloss.Color(t.grey)
	logoFrom, logoTo = t.logoA, t.logoB

	plain = lipgloss.NewStyle()
	bold = lipgloss.NewStyle().Bold(true)
	dim = lipgloss.NewStyle().Faint(true)
	green = lipgloss.NewStyle().Foreground(colGreen)
	red = lipgloss.NewStyle().Foreground(colRed)
	yellow = lipgloss.NewStyle().Foreground(colYellow)
	pinkBold = lipgloss.NewStyle().Foreground(colPink).Bold(true)

	// tabs
	inactiveTab = lipgloss.NewStyle().Border(tabBorder("┴", "─", "┴"), true).BorderForeground(colHighlight).Padding(0, 1)
	activeTab = inactiveTab.Border(tabBorder("┘", " ", "└"), true).Bold(true)
	tabGap = inactiveTab.BorderTop(false).BorderLeft(false).BorderRight(false)

	// repo heading badge on the PR screen
	repoBadge = lipgloss.NewStyle().Foreground(colText).Background(colPurple)

	// status bar
	statusKey = lipgloss.NewStyle().Foreground(colText).Background(colPink).Padding(0, 1)
	statusText = lipgloss.NewStyle().Foreground(lipgloss.Color("#C1C6B2")).Background(colBar).Padding(0, 1)
	statusOrg = lipgloss.NewStyle().Foreground(colText).Background(colHighlight).Padding(0, 1)
	statusMethod = lipgloss.NewStyle().Foreground(colText).Background(colPurple).Padding(0, 1)
	statusAlert = lipgloss.NewStyle().Foreground(colText).Background(colRed).Bold(true).Padding(0, 1)

	// dialogs
	dialogBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colHighlight).Padding(1, 3)
	errorBox = dialogBox.BorderForeground(colRed)
	button = lipgloss.NewStyle().Foreground(lipgloss.Color("#DDDADA")).Background(colGrey).Padding(0, 3).Margin(1, 2, 0, 2)
	buttonOn = button.Foreground(colText).Background(colPink).Underline(true)

	toastStyle = lipgloss.NewStyle().Foreground(colText).Background(colPurple).Padding(0, 1)
	cardStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colHighlight).Padding(0, 2)
}
