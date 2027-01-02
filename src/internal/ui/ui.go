// Package ui is the terminal user interface (Bubble Tea). It talks to the outside world only through
// the core.Backend port it is given, so it works the same with GitHub and with the demo data.
package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"prq/internal/core"
	"prq/internal/selfmanage"
)

// seg is a piece of a row with its own style.
type seg struct {
	text  string
	style lipgloss.Style
}

// renderSegs draws segments truncated to width. override (e.g. yellow for queued PRs) replaces
// every segment style; emphasise makes the row bold (cursor row).
func renderSegs(segs []seg, width int, emphasise bool, override *lipgloss.Style) string {
	remaining := width - 1
	var b strings.Builder
	for _, s := range segs {
		if remaining <= 0 {
			break
		}
		t := []rune(s.text)
		if len(t) > remaining {
			t = t[:remaining]
		}
		remaining -= len(t)
		st := s.style
		if override != nil {
			st = *override
		}
		if emphasise {
			st = st.Bold(true)
		}
		b.WriteString(st.Render(string(t)))
	}
	return b.String()
}

func trunc(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ---- generic selectable list with non-selectable headings and spacers ----

type row struct {
	header string             // heading text (non-selectable)
	note   string             // dim text after a heading
	spacer bool               // empty separator line (non-selectable)
	repo   string             // repo screen
	pr     *core.PR           // PR and queue screens
	rv     *core.RenovateItem // Renovate screen
}

func (r row) selectable() bool { return r.header == "" && !r.spacer }

// current is the row under the cursor, or nil for an empty list.
func (l *list) current() *row {
	if l.cur < 0 || l.cur >= len(l.rows) {
		return nil
	}
	return &l.rows[l.cur]
}

type list struct {
	rows     []row
	cur, top int
	sel      map[int]bool
}

func newList(rows []row) list {
	l := list{rows: rows, sel: map[int]bool{}}
	if idx := l.selectable(); len(idx) > 0 {
		l.cur = idx[0]
	}
	return l
}

func (l *list) selectable() []int {
	var idx []int
	for i, r := range l.rows {
		if r.selectable() {
			idx = append(idx, i)
		}
	}
	return idx
}

func (l *list) move(d int) {
	idx := l.selectable()
	if len(idx) == 0 {
		return
	}
	pos := 0
	for i, v := range idx {
		if v == l.cur {
			pos = i
		}
	}
	l.cur = idx[((pos+d)%len(idx)+len(idx))%len(idx)]
}

func (l *list) toggle() {
	if len(l.selectable()) == 0 {
		return
	}
	if l.sel[l.cur] {
		delete(l.sel, l.cur)
	} else {
		l.sel[l.cur] = true
	}
}

func (l *list) toggleAll() {
	idx := l.selectable()
	if len(l.sel) == len(idx) {
		l.sel = map[int]bool{}
		return
	}
	for _, i := range idx {
		l.sel[i] = true
	}
}

// fix keeps the cursor row in view (and the heading above the first row of a group).
func (l *list) fix(h int) {
	if len(l.rows) == 0 {
		return
	}
	if l.cur < l.top {
		l.top = l.cur
		for l.top > 0 && !l.rows[l.top-1].selectable() {
			l.top--
		}
	}
	if l.cur >= l.top+h {
		l.top = l.cur - h + 1
	}
}

func (l *list) view(h int, render func(r row, cursor, selected bool) string) string {
	if len(l.rows) == 0 {
		return dim.Render("  (none)")
	}
	end := l.top + h
	if end > len(l.rows) {
		end = len(l.rows)
	}
	lines := make([]string, 0, h)
	for i := l.top; i < end; i++ {
		lines = append(lines, render(l.rows[i], i == l.cur, l.sel[i]))
	}
	return strings.Join(lines, "\n")
}

// ---- model ----

type screen int

const (
	screenStart screen = iota
	screenRepos
	screenPRs
	screenRenovate
	screenQueue
	screenDependabot
	screenConfirm
	screenResults
)

// pages reachable with Tab / Shift+Tab, in order. Some are only there when the repos use them.
var pages = []screen{screenStart, screenRepos, screenPRs, screenQueue, screenDependabot, screenRenovate}

var pageNames = map[screen]string{screenStart: "Start", screenRepos: "Repositories", screenPRs: "Pull requests",
	screenQueue: "Queue", screenDependabot: "Dependabot", screenRenovate: "Renovate"}

const (
	refreshEvery     = 30 * time.Second
	updateCheckEvery = time.Hour

	// orgSwitchDelay is how long the account picker must sit still before its repositories are fetched,
	// so flicking through accounts only costs the (cheap) overview cards, not a repo listing per step.
	orgSwitchDelay = 500 * time.Millisecond
)

// methods are the merge methods the user can cycle through with "s".
var methods = []string{"squash", "merge", "rebase"}

var sortNames = []string{"updated", "number", "author", "oldest"}

// action is a change waiting for the user's confirmation.
type action struct {
	title string
	lines []string
	run   func() tea.Cmd
	back  screen // page to return to when cancelled (and to reload after the result)

	mutates bool // changes something on GitHub; refused in read-only mode
}

type model struct {
	be            core.Backend // the only way the UI reaches GitHub (or the demo data)
	version       string
	readOnly      bool // refuse every action that changes something on GitHub (queue, approve, ...)
	adminBypass   bool // toggled with "A": Enter merges at once, past branch protection; never persisted
	org           string
	orgArg        string // org given on the command line (kept after logout)
	orgs          []string
	width, height int
	screen        screen
	loading       string // non-empty: show the spinner with this text
	err           string
	note          string // short hint shown above the list, cleared on the next key
	toast         string
	toastID       int
	help          bool
	update        string // newer release tag, if one exists
	farewell      string // printed after the program has closed (e.g. after uninstalling)
	title         string // the terminal tab title last sent (title.go)
	spin          spinner.Model

	loggedIn bool
	user     string
	authErr  string
	startCur int
	stats    *core.Stats

	repos         []string
	statsOrg      string // the account whose overview cards were last requested
	reposFor      string // the account m.repos belongs to; differs from org while the picker is moving
	reposInFlight string // the account whose repositories are being fetched right now
	orgSeq        int    // bumped on every account switch; a settle timer only counts if it still matches
	wantRepos     bool   // Continue was pressed before the repositories arrived: open the page when they do
	repoList      list
	chosen        []string
	prsFor        string // key of the repo selection the PR list was loaded for
	tools         core.Tools
	depList       list // Dependabot page

	// pull requests
	prData      map[string][]core.PR
	prSel       map[string]bool // selected PRs by "repo#number", survives refreshes and filtering
	prList      list
	queueList   list
	filter      string
	filtering   bool
	greenOnly   bool
	sortMode    int
	showDetail  bool
	detail      map[string]*core.PRDetail // nil value: still loading
	refreshing  bool
	lastRefresh time.Time
	nextRefresh time.Time       // when the next background refresh fires; drives the clock in the status line
	flash       map[string]bool // PRs whose checks just changed

	// renovate
	rvFor  string
	rvList list

	method     int
	act        action
	confirmYes bool
	results    []string
}

type (
	authMsg struct {
		user string // empty when not logged in
		err  error
	}
	authDoneMsg struct{} // gh auth login/logout finished
	reposMsg    struct {
		org   string
		orgs  []string
		repos []string
		err   error
	}
	statsMsg struct {
		org string
		s   core.Stats
	}
	orgSettledMsg struct{ seq int } // the account picker has been still for orgSwitchDelay
	prsMsg        struct {
		byRepo map[string][]core.PR
		tools  core.Tools
		err    error
		silent bool // background refresh
	}
	rvMsg     struct{ repos []core.RenovateRepo }
	detailMsg struct {
		key string
		d   core.PRDetail
	}
	updateMsg     struct{ tag string } // a newer release exists
	updateDoneMsg struct {
		tag string
		err error
	}
	uninstallDoneMsg struct {
		msg string
		err error
	}
	resultsMsg     struct{ lines []string }
	toastMsg       struct{ text string }
	toastClearMsg  struct{ id int }
	flashClearMsg  struct{}
	refreshTickMsg struct{}
	updateTickMsg  struct{}
)

func newModel(cfg Config) model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colPink)
	return model{be: cfg.Backend, version: cfg.Version, readOnly: cfg.ReadOnly, org: cfg.Org, orgArg: cfg.Org, spin: sp, loading: "Checking login…", title: appTitle,
		prSel: map[string]bool{}, detail: map[string]*core.PRDetail{}, nextRefresh: time.Now().Add(refreshEvery)}
}

// staleAfter is how old the data may get before the status line warns about it: two missed refreshes.
const staleAfter = 75 * time.Second

// refreshClock draws how far the countdown to the next refresh has come, as a circle that fills up.
func refreshClock(next time.Time) string {
	frames := []string{"○", "◔", "◑", "◕", "●"}
	p := 1 - float64(time.Until(next))/float64(refreshEvery)
	i := int(p * float64(len(frames)))
	return frames[min(max(i, 0), len(frames)-1)]
}

func tickUpdateCheck() tea.Cmd {
	return tea.Tick(updateCheckEvery, func(time.Time) tea.Msg { return updateTickMsg{} })
}

func tickRefresh() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return refreshTickMsg{} })
}

// checkUpdate looks for a newer release in the background. Failures (offline, no access) are silent,
// and development builds and PRQ_NO_UPDATE_CHECK=1 skip it.
func (m model) checkUpdate() tea.Cmd {
	version := m.version
	if m.be.Name() != core.GitHubName || version == "dev" || os.Getenv("PRQ_NO_UPDATE_CHECK") != "" {
		return nil
	}
	return func() tea.Msg {
		if tag, err := selfmanage.LatestVersion(); err == nil && selfmanage.IsNewer(tag, version) {
			return updateMsg{tag}
		}
		return nil
	}
}

func runUpdate(tag string) tea.Cmd {
	return func() tea.Msg { return updateDoneMsg{tag, selfmanage.SelfUpdate(tag)} }
}

func loadStats(be core.Backend, org string) tea.Cmd {
	return func() tea.Msg {
		s, _ := be.Stats(org) // cosmetic: on failure the cards just show zeros
		return statsMsg{org, s}
	}
}

func loadRenovate(be core.Backend, org string, repos []string) tea.Cmd {
	return func() tea.Msg { return rvMsg{be.RenovateDashboards(org, repos)} }
}

func loadDetail(be core.Backend, org string, pr core.PR) tea.Cmd {
	return func() tea.Msg { return detailMsg{prKey(pr), be.Detail(org, pr)} }
}

func prKey(p core.PR) string { return fmt.Sprintf("%s#%d", p.Repo, p.Number) }

// setToast shows a short message for a few seconds.
func (m *model) setToast(text string) tea.Cmd {
	m.toast = text
	m.toastID++
	id := m.toastID
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return toastClearMsg{id} })
}

// copyText puts text on the clipboard of the terminal the user is sitting at (OSC 52, works over SSH).
func copyText(text string) {
	termenv.NewOutput(os.Stdout).Copy(text)
}

// openPR opens the PR in a browser, or copies the URL when the machine has no browser.
func openPR(be core.Backend, org string, pr core.PR) tea.Cmd {
	return func() tea.Msg {
		if err := be.OpenInBrowser(org, pr); err != nil {
			copyText(pr.URL)
			return toastMsg{"No browser here – URL copied instead"}
		}
		return toastMsg{"Opened " + prKey(pr)}
	}
}

func checkAuth(be core.Backend) tea.Cmd {
	return func() tea.Msg {
		user, err := be.CurrentUser()
		return authMsg{user, err}
	}
}

// runGh hands the terminal over to an interactive gh command (login/logout).
func runGh(args ...string) tea.Cmd {
	// #nosec G204 -- fixed program "gh"; the callers pass constant arguments ("auth login/logout").
	return tea.ExecProcess(exec.Command("gh", args...), func(error) tea.Msg { return authDoneMsg{} })
}

// loadRepos resolves the org first if none was given on the command line.
func loadRepos(be core.Backend, org string) tea.Cmd {
	return func() tea.Msg {
		orgs, _ := be.Orgs() // only used for the org picker
		if org == "" {
			if len(orgs) == 0 {
				return reposMsg{err: errors.New("you are not a member of any org; pass the org as an argument")}
			}
			org = orgs[0]
		}
		repos, err := be.Repos(org)
		return reposMsg{org, orgs, repos, err}
	}
}

func loadPRs(be core.Backend, org string, repos []string, silent bool) tea.Cmd {
	return func() tea.Msg {
		byRepo, tools, err := be.OpenPRs(org, repos)
		return prsMsg{byRepo, tools, err, silent}
	}
}

// doAll runs fn on every PR in turn and reports one line per PR.
func doAll(targets []core.PR, fn func(core.PR) (string, error)) tea.Cmd {
	return func() tea.Msg {
		var lines []string
		for _, t := range targets {
			msg, err := fn(t)
			if err != nil {
				lines = append(lines, fmt.Sprintf("✗ %s#%d %v", t.Repo, t.Number, err))
			} else {
				lines = append(lines, fmt.Sprintf("✓ %s#%d %s", t.Repo, t.Number, msg))
			}
		}
		return resultsMsg{lines}
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(tea.SetWindowTitle(m.title), m.spin.Tick, checkAuth(m.be), tickRefresh(), tickUpdateCheck())
}

// listHeight is the space left for list rows: tabs (3) + context line (1) + status bar (1).
func (m model) listHeight() int {
	if h := m.height - 5; h > 1 {
		return h
	}
	return 1
}

func (m *model) fixLists() {
	m.repoList.fix(m.listHeight())
	m.prList.fix(m.listHeight())
	m.queueList.fix(m.listHeight())
	m.depList.fix(m.listHeight())
	m.rvList.fix(m.listHeight())
}

// listWidth is the width of the main list; the detail panel takes the rest.
func (m model) listWidth() int {
	if m.panelOpen() {
		return m.width * 55 / 100
	}
	return m.width
}

func (m model) panelOpen() bool {
	return m.screen == screenPRs && m.showDetail && m.width >= 100
}

// ---- PR data: filtering, sorting, selection ----

// filterPRs applies the text filter, the green-only toggle and the sort order.
func (m model) filterPRs(prs []core.PR) []core.PR {
	needle := strings.ToLower(m.filter)
	out := make([]core.PR, 0, len(prs))
	for _, p := range prs {
		if m.greenOnly && core.CheckState(p) != "pass" {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(fmt.Sprintf("%d %s %s %s", p.Number, p.Title, p.Author.Login, p.Queue)), needle) {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		switch m.sortMode {
		case 1:
			return out[i].Number > out[j].Number
		case 2:
			return strings.ToLower(out[i].Author.Login) < strings.ToLower(out[j].Author.Login)
		case 3:
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

// rebuildPRs recreates the PR and queue lists from prData, keeping cursor and selection.
// prune drops selected PRs that the current filter hides.
func (m *model) rebuildPRs(prune bool) {
	curKey := ""
	if r := m.prList.current(); r != nil && r.pr != nil {
		curKey = prKey(*r.pr)
	}
	var rows, qrows []row
	visible := map[string]bool{}
	for n, repo := range m.chosen {
		all := m.prData[repo]
		prs := m.filterPRs(all)
		if n > 0 {
			rows = append(rows, row{spacer: true})
		}
		note := "no open PRs"
		switch {
		case len(all) > 0 && (m.filter != "" || m.greenOnly):
			note = fmt.Sprintf("%d of %d open PRs match", len(prs), len(all))
		case len(all) > 0:
			note = fmt.Sprintf("%d open PRs", len(all))
		}
		rows = append(rows, row{header: m.org + "/" + repo, note: note})
		var queued []core.PR
		for i := range prs {
			rows = append(rows, row{pr: &prs[i]})
			visible[prKey(prs[i])] = true
			if prs[i].Queue != "" {
				queued = append(queued, prs[i])
			}
		}
		if len(queued) > 0 {
			if len(qrows) > 0 {
				qrows = append(qrows, row{spacer: true})
			}
			qrows = append(qrows, row{header: m.org + "/" + repo, note: fmt.Sprintf("%d waiting to merge", len(queued))})
			for i := range queued {
				qrows = append(qrows, row{pr: &queued[i]})
			}
		}
	}
	if prune {
		for k := range m.prSel {
			if !visible[k] {
				delete(m.prSel, k)
			}
		}
	}
	oldTop, oldQTop, oldQCur := m.prList.top, m.queueList.top, m.queueList.current()
	m.prList = newList(rows)
	m.prList.top = oldTop
	for i, r := range rows {
		if r.pr != nil && prKey(*r.pr) == curKey {
			m.prList.cur = i
		}
	}
	m.queueList = newList(qrows)
	m.queueList.top = oldQTop
	if oldQCur != nil && oldQCur.pr != nil {
		for i, r := range qrows {
			if r.pr != nil && prKey(*r.pr) == prKey(*oldQCur.pr) {
				m.queueList.cur = i
			}
		}
	}
	m.syncSel()
	m.rebuildDependabot()
	m.fixLists()
}

// rebuildDependabot recreates the Dependabot list from prData, keeping cursor and selection. The
// filters of the PR page do not apply here.
func (m *model) rebuildDependabot() {
	old := m.depList
	selected, curKey := map[string]bool{}, ""
	for i, r := range old.rows {
		if r.pr != nil && old.sel[i] {
			selected[prKey(*r.pr)] = true
		}
	}
	if r := old.current(); r != nil && r.pr != nil {
		curKey = prKey(*r.pr)
	}
	var rows []row
	for _, repo := range m.chosen {
		var prs []core.PR
		for _, p := range m.prData[repo] {
			if core.IsDependabot(p.Author.Login) {
				prs = append(prs, p)
			}
		}
		if len(prs) == 0 {
			continue
		}
		if len(rows) > 0 {
			rows = append(rows, row{spacer: true})
		}
		rows = append(rows, row{header: m.org + "/" + repo, note: fmt.Sprintf("%d open PR(s)", len(prs))})
		for i := range prs {
			rows = append(rows, row{pr: &prs[i]})
		}
	}
	m.depList = newList(rows)
	m.depList.top = old.top
	for i, r := range rows {
		if r.pr == nil {
			continue
		}
		if selected[prKey(*r.pr)] {
			m.depList.sel[i] = true
		}
		if prKey(*r.pr) == curKey {
			m.depList.cur = i
		}
	}
}

// syncSel copies prSel into the list's index-based selection.
func (m *model) syncSel() {
	m.prList.sel = map[int]bool{}
	for i, r := range m.prList.rows {
		if r.pr != nil && m.prSel[prKey(*r.pr)] {
			m.prList.sel[i] = true
		}
	}
}

func (m *model) togglePR() {
	if r := m.prList.current(); r != nil && r.pr != nil {
		k := prKey(*r.pr)
		if m.prSel[k] {
			delete(m.prSel, k)
		} else {
			m.prSel[k] = true
		}
		m.syncSel()
	}
}

func (m *model) toggleAllPRs() {
	all := true
	for _, r := range m.prList.rows {
		if r.pr != nil && !m.prSel[prKey(*r.pr)] {
			all = false
		}
	}
	for _, r := range m.prList.rows {
		if r.pr == nil {
			continue
		}
		if all {
			delete(m.prSel, prKey(*r.pr))
		} else {
			m.prSel[prKey(*r.pr)] = true
		}
	}
	m.syncSel()
}

// targetPRs are the selected PRs, or the one under the cursor when nothing is selected.
func (m model) targetPRs() []core.PR {
	var out []core.PR
	for i, r := range m.prList.rows {
		if r.pr != nil && m.prList.sel[i] {
			out = append(out, *r.pr)
		}
	}
	if len(out) == 0 {
		if r := m.prList.current(); r != nil && r.pr != nil {
			out = append(out, *r.pr)
		}
	}
	return out
}

// cursorPR is the PR under the cursor on the PR or queue page.
func (m model) cursorPR() *core.PR {
	l := m.prList
	switch m.screen {
	case screenQueue:
		l = m.queueList
	case screenDependabot:
		l = m.depList
	}
	if r := l.current(); r != nil {
		return r.pr
	}
	return nil
}

// wantDetail starts loading the side-panel data for the PR under the cursor if needed.
func (m *model) wantDetail() tea.Cmd {
	if !m.panelOpen() {
		return nil
	}
	r := m.prList.current()
	if r == nil || r.pr == nil {
		return nil
	}
	k := prKey(*r.pr)
	if _, ok := m.detail[k]; ok {
		return nil
	}
	m.detail[k] = nil
	return loadDetail(m.be, m.org, *r.pr)
}

// applyPRs stores freshly fetched PRs. A background refresh keeps the selection and flashes PRs
// whose checks changed; a normal load starts from a clean selection.
func (m *model) applyPRs(byRepo map[string][]core.PR, silent bool) tea.Cmd {
	var cmd tea.Cmd
	if silent {
		old := map[string]string{}
		for _, prs := range m.prData {
			for _, p := range prs {
				old[prKey(p)] = core.CheckState(p)
			}
		}
		m.flash = map[string]bool{}
		for _, prs := range byRepo {
			for _, p := range prs {
				if was, ok := old[prKey(p)]; ok && was != core.CheckState(p) {
					m.flash[prKey(p)] = true
				}
			}
		}
		if len(m.flash) > 0 {
			cmd = tea.Tick(3*time.Second, func(time.Time) tea.Msg { return flashClearMsg{} })
		}
	} else {
		m.prSel = map[string]bool{}
		m.detail = map[string]*core.PRDetail{}
		m.flash = nil
		m.depList = list{}
	}
	m.prData = byRepo
	m.lastRefresh = time.Now()
	m.rebuildPRs(false)
	return tea.Batch(cmd, m.wantDetail())
}

func (m model) selectedRepos() []string {
	var repos []string
	for i, r := range m.repoList.rows {
		if m.repoList.sel[i] {
			repos = append(repos, r.repo)
		}
	}
	return repos
}

// startLoadPRs fetches the PRs of the selected repos and then shows page dest.
func (m *model) startLoadPRs(dest screen) tea.Cmd {
	m.chosen = m.selectedRepos()
	if key := strings.Join(m.chosen, "\n"); key != m.prsFor {
		m.tools = core.Tools{}
	}
	m.prsFor = strings.Join(m.chosen, "\n")
	m.screen = dest
	m.loading = fmt.Sprintf("Fetching open PRs in %d repo(s)…", len(m.chosen))
	return loadPRs(m.be, m.org, m.chosen, false)
}

func (m *model) startLoadRenovate() tea.Cmd {
	repos := m.selectedRepos()
	m.rvFor = strings.Join(repos, "\n")
	m.screen = screenRenovate
	m.loading = fmt.Sprintf("Reading Renovate dashboards in %d repo(s)…", len(repos))
	return loadRenovate(m.be, m.org, repos)
}

// reload refreshes the page an action was started from.
func (m *model) reload() tea.Cmd {
	if m.act.back == screenRenovate {
		return m.startLoadRenovate()
	}
	return m.startLoadPRs(m.act.back)
}

// activeScreen is the page the user is on; dialogs belong to the page that opened them.
func (m model) activeScreen() screen {
	if m.screen == screenConfirm || m.screen == screenResults {
		return m.act.back
	}
	return m.screen
}

// pageVisible reports whether the page has a tab. Queue, Dependabot and Renovate only have one when
// the selected repos use them, which is known once their PRs are loaded. The page the user is on
// always keeps its tab.
func (m model) pageVisible(s screen) bool {
	if s == screenStart || s == screenRepos || s == screenPRs || s == m.activeScreen() {
		return true
	}
	if m.prsFor == "" || m.prsFor != strings.Join(m.selectedRepos(), "\n") {
		return false
	}
	switch s {
	case screenQueue: // a merge queue, or something waiting for auto-merge
		return m.tools.MergeQueue || slicesAnyQueued(m.prData)
	case screenDependabot:
		return m.tools.Dependabot
	case screenRenovate:
		return m.tools.Renovate
	}
	return false
}

func slicesAnyQueued(byRepo map[string][]core.PR) bool {
	for _, prs := range byRepo {
		for _, p := range prs {
			if p.Queue != "" {
				return true
			}
		}
	}
	return false
}

// switchTab moves to the next (d=1) or previous (d=-1) page, skipping pages that are unavailable.
func (m model) switchTab(d int) (tea.Model, tea.Cmd) {
	if d > 0 && m.screen == screenStart && m.loggedIn && m.reposFor != m.org {
		// Continue before the repositories arrived: wait for them (starting the fetch if need be).
		m.wantRepos = true
		m.loading = "Fetching repositories…"
		if m.reposInFlight == m.org {
			return m, nil
		}
		m.reposInFlight = m.org
		return m, loadRepos(m.be, m.org)
	}
	cur := 0
	for i, s := range pages {
		if s == m.screen {
			cur = i
		}
	}
	for step := 1; step <= len(pages); step++ {
		target := pages[((cur+d*step)%len(pages)+len(pages))%len(pages)]
		if !m.pageVisible(target) {
			continue
		}
		switch target {
		case screenStart:
			m.screen = screenStart
			return m, nil
		case screenRepos:
			if !m.loggedIn || len(m.repos) == 0 {
				continue
			}
			m.screen = screenRepos
			return m, nil
		case screenPRs, screenRenovate, screenQueue, screenDependabot:
			if !m.loggedIn || len(m.repos) == 0 {
				continue
			}
			sel := strings.Join(m.selectedRepos(), "\n")
			if sel == "" {
				m.note = "Select at least one repository first"
				return m, nil
			}
			if target == screenRenovate {
				if sel != m.rvFor {
					cmd := m.startLoadRenovate()
					return m, cmd
				}
			} else if sel != m.prsFor {
				cmd := m.startLoadPRs(target)
				return m, cmd
			}
			m.screen = target
			return m, nil
		}
	}
	return m, nil
}

// handle is Update (title.go) without the tab title.
func (m model) handle(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.fixLists()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case authMsg:
		m.loading = ""
		m.user = msg.user
		m.loggedIn = msg.user != ""
		m.authErr = ""
		m.startCur = 0
		m.screen = screenStart
		if !m.loggedIn {
			if msg.err != nil {
				m.authErr = msg.err.Error()
			}
			m.org = m.orgArg
			m.repos, m.chosen, m.prsFor, m.rvFor, m.reposFor, m.reposInFlight, m.statsOrg, m.wantRepos = nil, nil, "", "", "", "", "", false
			m.repoList, m.prList, m.queueList, m.rvList = list{}, list{}, list{}, list{}
			m.prData, m.prSel, m.stats = nil, map[string]bool{}, nil
			m.tools, m.depList = core.Tools{}, list{}
			return m, nil
		}
		m.loading = "Fetching repositories…"
		m.reposInFlight = m.org
		return m, tea.Batch(loadRepos(m.be, m.org), m.checkUpdate())

	case updateMsg:
		m.update = msg.tag
		cmd := m.setToast("Update available: " + msg.tag + " – press U")
		return m, cmd

	case updateTickMsg: // keeps long-running sessions informed too
		if m.loggedIn && m.update == "" {
			return m, tea.Batch(tickUpdateCheck(), m.checkUpdate())
		}
		return m, tickUpdateCheck()

	case uninstallDoneMsg:
		m.loading = ""
		if msg.err != nil {
			m.screen = screenStart
			m.err = "Uninstall failed: " + msg.err.Error()
			return m, nil
		}
		m.farewell = msg.msg + "\n" + selfmanage.Goodbye
		return m, tea.Quit

	case updateDoneMsg:
		m.loading = ""
		m.screen = m.act.back
		if msg.err != nil {
			m.err = "Update failed: " + msg.err.Error()
			return m, nil
		}
		m.update = ""
		cmd := m.setToast("✓ Updated to " + msg.tag + " – restart prq to use it")
		return m, cmd

	case authDoneMsg:
		m.loading = "Checking login…"
		return m, checkAuth(m.be)

	case reposMsg:
		if m.reposInFlight == msg.org {
			m.reposInFlight = ""
		}
		if msg.err == nil && m.org != "" && msg.org != m.org {
			return m, nil // the picker has moved on; these repositories belong to another account
		}
		m.loading = ""
		if msg.err != nil {
			m.wantRepos = false
			m.err = "Failed to fetch repos: " + msg.err.Error()
			return m, nil
		}
		m.org = msg.org
		m.reposFor = msg.org
		m.orgs = msg.orgs
		m.repos = msg.repos
		rows := make([]row, len(msg.repos))
		for i, r := range msg.repos {
			rows[i] = row{repo: r}
		}
		m.repoList = newList(rows)
		m.prsFor, m.rvFor, m.chosen = "", "", nil
		m.prData, m.prSel = nil, map[string]bool{}
		m.prList, m.queueList, m.rvList = list{}, list{}, list{}
		m.tools, m.depList = core.Tools{}, list{}
		m.fixLists()
		var cmds []tea.Cmd
		if m.statsOrg != m.org { // not already fetched by switchOrg
			m.statsOrg = m.org
			cmds = append(cmds, loadStats(m.be, m.org))
		}
		if m.wantRepos { // Continue was pressed while we were fetching
			m.wantRepos = false
			next, cmd := m.switchTab(1)
			return next, tea.Batch(append(cmds, cmd)...)
		}
		return m, tea.Batch(cmds...)

	case orgSettledMsg:
		if msg.seq != m.orgSeq || m.reposFor == m.org || m.reposInFlight == m.org {
			return m, nil
		}
		m.reposInFlight = m.org
		return m, loadRepos(m.be, m.org)

	case statsMsg:
		if msg.org != m.org {
			return m, nil // stale: the picker has moved on
		}
		m.stats = &msg.s
		return m, nil

	case prsMsg:
		if msg.silent {
			m.refreshing = false
			if msg.err != nil || m.prsFor == "" { // a failed background refresh is not worth an error box
				return m, nil
			}
			m.tools = msg.tools.WithPRs(msg.byRepo)
			cmd := m.applyPRs(msg.byRepo, true)
			return m, cmd
		}
		m.loading = ""
		if msg.err != nil {
			m.prsFor = ""
			m.err = "Failed to fetch PRs: " + msg.err.Error()
			return m, nil
		}
		m.tools = msg.tools.WithPRs(msg.byRepo)
		cmd := m.applyPRs(msg.byRepo, false)
		return m, cmd

	case rvMsg:
		m.loading = ""
		var rows []row
		for n, r := range msg.repos {
			if n > 0 {
				rows = append(rows, row{spacer: true})
			}
			note := "nothing waiting"
			if w := r.Waiting(); w > 0 {
				note = fmt.Sprintf("%d waiting", w)
			}
			if r.Open > 0 {
				note += fmt.Sprintf(" · %d open PR(s) can be rebased", r.Open)
			}
			if r.IssueNo == 0 {
				note = "no Renovate dashboard"
			}
			rows = append(rows, row{header: m.org + "/" + r.Repo, note: note})
			for i := range r.Items {
				rows = append(rows, row{rv: &r.Items[i]})
			}
		}
		m.rvList = newList(rows)
		m.fixLists()
		return m, nil

	case detailMsg:
		d := msg.d
		m.detail[msg.key] = &d
		return m, nil

	case resultsMsg:
		m.loading = ""
		failed := false
		for _, l := range msg.lines {
			if strings.HasPrefix(l, "✗") {
				failed = true
			}
		}
		if !failed { // all good: a toast is enough, then refresh the page
			toast := m.setToast(fmt.Sprintf("✓ Done (%d)", len(msg.lines)))
			reload := m.reload()
			return m, tea.Batch(toast, reload)
		}
		m.results = msg.lines
		m.screen = screenResults
		return m, nil

	case toastMsg:
		cmd := m.setToast(msg.text)
		return m, cmd

	case toastClearMsg:
		if msg.id == m.toastID {
			m.toast = ""
		}
		return m, nil

	case flashClearMsg:
		m.flash = nil
		return m, nil

	case refreshTickMsg:
		cmds := []tea.Cmd{tickRefresh()}
		m.nextRefresh = time.Now().Add(refreshEvery)
		onPRPage := m.screen == screenPRs || m.screen == screenQueue || m.screen == screenDependabot
		if onPRPage && m.loading == "" && m.err == "" && !m.filtering && !m.refreshing && m.prsFor != "" {
			m.refreshing = true
			cmds = append(cmds, loadPRs(m.be, m.org, m.chosen, true))
		}
		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		return m.onKey(msg)
	}
	return m, nil
}

func (m model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if m.loading != "" {
		if key == "q" {
			return m, tea.Quit
		}
		return m, nil
	}
	if m.err != "" { // any key dismisses an error
		m.err = ""
		switch m.screen {
		case screenPRs, screenRenovate, screenQueue, screenDependabot, screenConfirm, screenResults:
			m.screen = screenRepos
			if len(m.repos) == 0 {
				m.screen = screenStart
			}
		}
		return m, nil
	}
	if m.help { // any key closes the help overlay
		m.help = false
		return m, nil
	}
	if m.filtering {
		return m.onFilterKey(msg)
	}
	m.note = ""

	switch key {
	case "?":
		m.help = true
		return m, nil
	case "U":
		if m.update == "" {
			cmd := m.setToast("You are on the latest version (" + m.version + ")")
			return m, cmd
		}
		tag := m.update
		if m.screen == screenConfirm || m.screen == screenResults { // keep the pending action's page
			return m, nil
		}
		m.act = action{
			title: "Update prq to " + tag + "?",
			lines: []string{"You have " + m.version, "Takes effect the next time you start prq"},
			run:   func() tea.Cmd { return runUpdate(tag) },
			back:  m.screen,
		}
		m.confirmYes = false
		m.screen = screenConfirm
		return m, nil
	case "A":
		if m.screen == screenConfirm || m.screen == screenResults { // the pending action was built without it
			return m, nil
		}
		if m.readOnly {
			cmd := m.setToast("Read-only mode (PRQ_READONLY) – nothing can be merged")
			return m, cmd
		}
		m.adminBypass = !m.adminBypass
		text := "Admin bypass off"
		if m.adminBypass {
			text = "Admin bypass ON – Enter merges at once"
		}
		cmd := m.setToast(text)
		return m, cmd
	case "T": // next colour theme
		applyTheme((themeIdx + 1) % len(themes))
		m.spin.Style = lipgloss.NewStyle().Foreground(colPink)
		cmd := m.setToast("Theme: " + themes[themeIdx].name)
		return m, cmd
	case "tab", "shift+tab":
		d := 1
		if key == "shift+tab" {
			d = -1
		}
		for _, p := range pages {
			if p == m.screen {
				return m.switchTab(d)
			}
		}
	}

	switch m.screen {
	case screenStart:
		return m.onStartKey(key)
	case screenRepos:
		return m.onReposKey(key)
	case screenPRs:
		return m.onPRsKey(key)
	case screenRenovate:
		return m.onRenovateKey(key)
	case screenQueue:
		return m.onQueueKey(key)
	case screenDependabot:
		return m.onDependabotKey(key)
	case screenConfirm:
		return m.onConfirmKey(key)
	case screenResults:
		cmd := m.reload()
		return m, cmd
	}
	return m, nil
}

// startItem is one entry of the start-page menu.
type startItem struct{ id, label string }

func (m model) startItems() []startItem {
	uninstallItem := startItem{"uninstall", "Uninstall prq"}
	if !m.loggedIn {
		return []startItem{{"login", "Log in"}, uninstallItem}
	}
	items := []startItem{{"continue", "Continue to repositories"}}
	if len(m.orgs) > 1 {
		items = append(items, startItem{"org", "Organization  ◂ " + m.org + " ▸"})
	}
	if m.be.Name() != core.GitHubName { // demo: nothing to log out of, and the real program must not be removed
		return items
	}
	return append(items, startItem{"logout", "Log out"}, uninstallItem)
}

// confirmUninstall opens the confirmation dialog for removing prq from this computer.
func (m model) confirmUninstall() (tea.Model, tea.Cmd) {
	exe, err := selfmanage.OwnExecutable()
	if err == nil {
		err = selfmanage.CheckRemovable(exe)
	}
	if err != nil {
		m.err = "Cannot uninstall: " + err.Error()
		return m, nil
	}
	m.act = action{
		title: "Uninstall prq?",
		lines: []string{exe, "Only this file is removed – not gh or your GitHub login"},
		back:  screenStart,
		run: func() tea.Cmd {
			return func() tea.Msg {
				msg, err := selfmanage.Uninstall()
				return uninstallDoneMsg{msg, err}
			}
		},
	}
	m.confirmYes = false
	m.screen = screenConfirm
	return m, nil
}

// switchOrg selects the next (d=1) or previous (d=-1) account. Only the overview cards are fetched at
// once; the repositories follow when the picker has been still for orgSwitchDelay, or when the user
// presses Continue, whichever comes first.
func (m model) switchOrg(d int) (tea.Model, tea.Cmd) {
	cur := 0
	for i, o := range m.orgs {
		if o == m.org {
			cur = i
		}
	}
	m.org = m.orgs[((cur+d)%len(m.orgs)+len(m.orgs))%len(m.orgs)]
	m.orgSeq++
	seq := m.orgSeq
	m.statsOrg = m.org
	// What belonged to the previous account is gone.
	m.repos, m.chosen, m.prsFor, m.rvFor, m.reposFor = nil, nil, "", "", ""
	m.repoList, m.prList, m.queueList, m.rvList = list{}, list{}, list{}, list{}
	m.prData, m.prSel, m.stats = nil, map[string]bool{}, nil
	m.tools, m.depList = core.Tools{}, list{}
	settle := tea.Tick(orgSwitchDelay, func(time.Time) tea.Msg { return orgSettledMsg{seq} })
	return m, tea.Batch(loadStats(m.be, m.org), settle)
}

func (m model) onStartKey(key string) (tea.Model, tea.Cmd) {
	items := m.startItems()
	if m.startCur >= len(items) {
		m.startCur = 0
	}
	cur := items[m.startCur].id
	switch key {
	case "down":
		m.startCur = (m.startCur + 1) % len(items)
	case "up":
		m.startCur = (m.startCur + len(items) - 1) % len(items)
	case "left", "right":
		if cur == "org" {
			d := 1
			if key == "left" {
				d = -1
			}
			return m.switchOrg(d)
		}
	case "q":
		return m, tea.Quit
	case "enter":
		switch cur {
		case "login":
			return m, runGh("auth", "login", "-h", "github.com")
		case "logout":
			return m, runGh("auth", "logout", "-h", "github.com")
		case "uninstall":
			return m.confirmUninstall()
		case "org":
			return m.switchOrg(1)
		default:
			return m.switchTab(1)
		}
	}
	return m, nil
}

func (m model) onReposKey(key string) (tea.Model, tea.Cmd) {
	l := &m.repoList
	switch key {
	case "down":
		l.move(1)
	case "up":
		l.move(-1)
	case " ":
		l.toggle()
	case "a":
		l.toggleAll()
	case "enter":
		if len(l.sel) == 0 {
			m.note = "Select at least one repository first"
			return m, nil
		}
		cmd := m.startLoadPRs(screenPRs)
		return m, cmd
	case "q":
		return m, tea.Quit
	}
	m.fixLists()
	return m, nil
}

func (m model) onPRsKey(key string) (tea.Model, tea.Cmd) {
	l := &m.prList
	switch key {
	case "down":
		l.move(1)
	case "up":
		l.move(-1)
	case " ":
		m.togglePR()
	case "a":
		m.toggleAllPRs()
	case "s":
		m.method = (m.method + 1) % len(methods)
	case "/":
		m.filtering = true
	case "f":
		m.greenOnly = !m.greenOnly
		m.rebuildPRs(true)
	case "t":
		m.sortMode = (m.sortMode + 1) % len(sortNames)
		m.rebuildPRs(false)
	case "d":
		m.showDetail = !m.showDetail
	case "o":
		if pr := m.cursorPR(); pr != nil {
			return m, openPR(m.be, m.org, *pr)
		}
	case "y":
		if pr := m.cursorPR(); pr != nil {
			copyText(pr.URL)
			cmd := m.setToast("Copied " + pr.URL)
			return m, cmd
		}
	case "q":
		return m, tea.Quit
	case "enter", "w":
		return m.prAction("queue")
	case "v":
		return m.prAction("approve")
	case "e":
		return m.prAction("ready")
	case "r":
		return m.prAction("rerun")
	case "S":
		return m.sweep()
	}
	m.fixLists()
	cmd := m.wantDetail()
	return m, cmd
}

// onFilterKey edits the PR filter; the list updates as you type.
func (m model) onFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		m.filtering = false
		return m, nil
	case tea.KeyEsc:
		m.filtering, m.filter = false, ""
	case tea.KeyBackspace:
		if r := []rune(m.filter); len(r) > 0 {
			m.filter = string(r[:len(r)-1])
		}
	case tea.KeyUp:
		m.prList.move(-1)
		m.fixLists()
		return m, nil
	case tea.KeyDown:
		m.prList.move(1)
		m.fixLists()
		return m, nil
	case tea.KeyRunes, tea.KeySpace:
		m.filter += msg.String()
	default:
		return m, nil
	}
	m.rebuildPRs(true)
	cmd := m.wantDetail()
	return m, cmd
}

// mergesNow reports whether Enter merges the PR at once instead of queueing it.
func (m model) mergesNow(p core.PR) bool {
	if m.adminBypass {
		return !p.IsDraft && p.Mergeable != "CONFLICTING"
	}
	return p.MergeNow
}

// queueAction queues the targets, or merges those that can only (or, with admin bypass, may) be merged
// directly. A merge cannot be undone, so the dialog says which PRs are merged and into which branch.
func (m model) queueAction(targets []core.PR) action {
	be, org, method, admin := m.be, m.org, methods[m.method], m.adminBypass
	direct := map[string]bool{} // decided now, so the run does exactly what the dialog says
	for _, p := range targets {
		if m.mergesNow(p) {
			direct[prKey(p)] = true
		}
	}
	a := action{back: screenPRs, mutates: true}
	switch merges := len(direct); {
	case merges == 0:
		a.title = fmt.Sprintf("Add %d PR(s) to the queue (%s)?", len(targets), method)
	case merges == len(targets):
		a.title = fmt.Sprintf("MERGE %d PR(s) now (%s)?", merges, method)
	default:
		a.title = fmt.Sprintf("MERGE %d PR(s) now and queue %d (%s)?", merges, len(targets)-merges, method)
	}
	if len(direct) > 0 {
		if admin {
			a.title += "\nADMIN BYPASS: branch protection is skipped"
		}
		a.title += "\nA merge cannot be undone"
	}
	for _, p := range targets {
		line := fmt.Sprintf("%s#%d  %s", p.Repo, p.Number, trunc(p.Title, 50))
		if direct[prKey(p)] {
			line = "MERGE " + line
			if p.BaseRefName != "" {
				line += "  → " + p.BaseRefName
			}
		}
		a.lines = append(a.lines, line)
	}
	a.run = func() tea.Cmd {
		return doAll(targets, func(p core.PR) (string, error) {
			if direct[prKey(p)] {
				return be.Merge(org, method, p, admin)
			}
			return be.Queue(org, method, p)
		})
	}
	return a
}

// prAction prepares a change for the selected PRs (or the one under the cursor) and asks to confirm.
func (m model) prAction(kind string) (tea.Model, tea.Cmd) {
	if m.readOnly {
		cmd := m.setToast("Read-only mode (PRQ_READONLY) – nothing was changed")
		return m, cmd
	}
	var targets []core.PR
	for _, p := range m.targetPRs() {
		switch {
		case kind == "queue" && p.Queue != "" && !m.adminBypass: // already queued
		case kind == "ready" && !p.IsDraft:
		case kind == "rerun" && core.CheckState(p) != "fail":
		default:
			targets = append(targets, p)
		}
	}
	if len(targets) == 0 {
		why := map[string]string{
			"queue":   "Those PRs are already queued",
			"approve": "No PR to approve",
			"ready":   "None of those PRs is a draft",
			"rerun":   "None of those PRs has failing checks",
		}[kind]
		cmd := m.setToast(why)
		return m, cmd
	}
	be, org := m.be, m.org
	n := len(targets)
	a := action{back: screenPRs, mutates: true}
	switch kind {
	case "queue":
		m.act = m.queueAction(targets)
		m.confirmYes = false
		m.screen = screenConfirm
		return m, nil
	case "approve":
		a.title = fmt.Sprintf("Approve %d PR(s)?", n)
		a.run = func() tea.Cmd { return doAll(targets, func(p core.PR) (string, error) { return be.Approve(org, p) }) }
	case "ready":
		a.title = fmt.Sprintf("Mark %d draft PR(s) ready for review?", n)
		a.run = func() tea.Cmd { return doAll(targets, func(p core.PR) (string, error) { return be.MarkReady(org, p) }) }
	case "rerun":
		a.title = fmt.Sprintf("Re-run failed checks on %d PR(s)?", n)
		a.run = func() tea.Cmd {
			return doAll(targets, func(p core.PR) (string, error) { return be.RerunFailed(org, p) })
		}
	}
	for _, t := range targets {
		a.lines = append(a.lines, fmt.Sprintf("%s#%d  %s", t.Repo, t.Number, trunc(t.Title, 50)))
	}
	m.act = a
	m.confirmYes = false // default to "No": every change needs a deliberate choice
	m.screen = screenConfirm
	return m, nil
}

func (m model) onQueueKey(key string) (tea.Model, tea.Cmd) {
	l := &m.queueList
	switch key {
	case "down":
		l.move(1)
	case "up":
		l.move(-1)
	case "o":
		if pr := m.cursorPR(); pr != nil {
			return m, openPR(m.be, m.org, *pr)
		}
	case "y":
		if pr := m.cursorPR(); pr != nil {
			copyText(pr.URL)
			cmd := m.setToast("Copied " + pr.URL)
			return m, cmd
		}
	case "q":
		return m, tea.Quit
	}
	m.fixLists()
	return m, nil
}

func (m model) onDependabotKey(key string) (tea.Model, tea.Cmd) {
	l := &m.depList
	switch key {
	case "down":
		l.move(1)
	case "up":
		l.move(-1)
	case " ":
		l.toggle()
	case "a":
		l.toggleAll()
	case "s":
		m.method = (m.method + 1) % len(methods)
	case "S":
		return m.sweep()
	case "o":
		if pr := m.cursorPR(); pr != nil {
			return m, openPR(m.be, m.org, *pr)
		}
	case "y":
		if pr := m.cursorPR(); pr != nil {
			copyText(pr.URL)
			cmd := m.setToast("Copied " + pr.URL)
			return m, cmd
		}
	case "q":
		return m, tea.Quit
	case "enter":
		return m.dependabotRebase()
	}
	m.fixLists()
	return m, nil
}

// dependabotRebase asks to have the selected PRs (or the one under the cursor) rebased.
func (m model) dependabotRebase() (tea.Model, tea.Cmd) {
	if m.readOnly {
		cmd := m.setToast("Read-only mode (PRQ_READONLY) – nothing was changed")
		return m, cmd
	}
	var targets []core.PR
	for i, r := range m.depList.rows {
		if r.pr != nil && m.depList.sel[i] {
			targets = append(targets, *r.pr)
		}
	}
	if len(targets) == 0 {
		if pr := m.cursorPR(); pr != nil {
			targets = append(targets, *pr)
		}
	}
	if len(targets) == 0 {
		cmd := m.setToast("No Dependabot PRs here")
		return m, cmd
	}
	be, org := m.be, m.org
	a := action{back: screenDependabot, mutates: true}
	a.title = fmt.Sprintf("Ask Dependabot to rebase %d PR(s)?", len(targets))
	a.run = func() tea.Cmd {
		return doAll(targets, func(p core.PR) (string, error) { return be.RebaseDependabot(org, p) })
	}
	for _, t := range targets {
		a.lines = append(a.lines, fmt.Sprintf("%s#%d  %s", t.Repo, t.Number, trunc(t.Title, 50)))
	}
	m.act = a
	m.confirmYes = false
	m.screen = screenConfirm
	return m, nil
}

func (m model) onRenovateKey(key string) (tea.Model, tea.Cmd) {
	l := &m.rvList
	switch key {
	case "down":
		l.move(1)
	case "up":
		l.move(-1)
	case " ":
		l.toggle()
	case "a":
		l.toggleAll()
	case "u": // reload
		cmd := m.startLoadRenovate()
		return m, cmd
	case "q":
		return m, tea.Quit
	case "enter":
		if m.readOnly {
			cmd := m.setToast("Read-only mode (PRQ_READONLY) – nothing was changed")
			return m, cmd
		}
		var items []core.RenovateItem
		for i, r := range l.rows {
			if r.rv != nil && l.sel[i] {
				items = append(items, *r.rv)
			}
		}
		if len(items) == 0 { // nothing ticked: use the row under the cursor
			if r := l.current(); r != nil && r.rv != nil {
				items = append(items, *r.rv)
			}
		}
		if len(items) == 0 {
			cmd := m.setToast("No Renovate updates waiting here")
			return m, cmd
		}
		be, org := m.be, m.org
		a := action{back: screenRenovate, mutates: true, run: func() tea.Cmd {
			return func() tea.Msg { return resultsMsg{be.TickRenovate(org, items)} }
		}}
		rebases := 0
		for _, it := range items {
			if !it.Waiting() {
				rebases++
			}
		}
		switch {
		case rebases == len(items):
			a.title = fmt.Sprintf("Ask Renovate to rebase %d PR box(es)?", len(items))
		case rebases == 0:
			a.title = fmt.Sprintf("Tick %d Renovate box(es) so the PRs get created?", len(items))
		default:
			a.title = fmt.Sprintf("Tick %d Renovate box(es) (create PRs or rebase)?", len(items))
		}
		for _, it := range items {
			a.lines = append(a.lines, fmt.Sprintf("%s  %s", it.Repo, trunc(it.Title, 50)))
		}
		m.act = a
		m.confirmYes = false
		m.screen = screenConfirm
		return m, nil
	}
	m.fixLists()
	return m, nil
}

func (m model) onConfirmKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "left", "right":
		m.confirmYes = !m.confirmYes
	case "y":
		return m.confirm()
	case "enter":
		if m.confirmYes {
			return m.confirm()
		}
		m.screen = m.act.back
	case "n", "esc", "q":
		m.screen = m.act.back
	}
	return m, nil
}

func (m model) confirm() (tea.Model, tea.Cmd) {
	if m.readOnly && m.act.mutates { // second line of defence; the actions are already refused earlier
		m.screen = m.act.back
		return m, nil
	}
	m.loading = "Working…"
	return m, m.act.run()
}

// ---- view ----

func (m model) renderRepo(r row, cursor, selected bool) string {
	segs := []seg{cursorSeg(cursor), boxSeg(selected), {r.repo, plain}}
	return renderSegs(segs, m.width, cursor, nil)
}

func cursorSeg(on bool) seg {
	if on {
		return seg{"▌ ", pinkBold}
	}
	return seg{"  ", plain}
}

func boxSeg(selected bool) seg {
	if selected {
		return seg{"[✓] ", green}
	}
	return seg{"[ ] ", dim}
}

// checkLabel is a function (not a map) so it follows theme changes.
func checkLabel(state string) seg {
	switch state {
	case "pass":
		return seg{"✓ checks", green}
	case "fail":
		return seg{"✗ checks", red}
	case "pending":
		return seg{"… checks", yellow}
	}
	return seg{"- no checks", dim}
}

// age renders how long ago an RFC 3339 timestamp was: 15m, 7h, 3d, 5w.
func age(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(1, int(d.Minutes())))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return fmt.Sprintf("%dw", int(d.Hours()/24/7))
}

func (m model) renderHeader(r row, width int) string {
	return renderSegs([]seg{{"  ", plain}, {" " + r.header + " ", repoBadge}, {"  " + r.note, dim}}, width, false, nil)
}

// renderQueueRow draws a PR on the queue page.
func (m model) renderQueueRow(r row, cursor, selected bool) string {
	switch {
	case r.spacer:
		return ""
	case r.header != "":
		return m.renderHeader(r, m.width)
	}
	p := r.pr
	segs := []seg{cursorSeg(cursor), {fmt.Sprintf("%-14s ", p.Queue), yellow}, {fmt.Sprintf("#%-5d ", p.Number), plain},
		{p.Title, plain}, {"  @" + p.Author.Login, dim}}
	return renderSegs(segs, m.width, cursor, nil)
}

var rvSectionStyle = map[string]string{"rate-limited": "yellow", "approval": "pink", "blocked": "red", "rebase": "dim"}

// renderRenovate draws a waiting Renovate update.
func (m model) renderRenovate(r row, cursor, selected bool) string {
	switch {
	case r.spacer:
		return ""
	case r.header != "":
		return m.renderHeader(r, m.width)
	}
	it := r.rv
	label := core.SectionLabel(it.Section)
	st := yellow
	switch rvSectionStyle[label] {
	case "pink":
		st = pinkBold
	case "red":
		st = red
	case "dim":
		st = dim
	}
	segs := []seg{cursorSeg(cursor), boxSeg(selected), {fmt.Sprintf("%-14s ", label), st}, {it.Title, plain}}
	if it.PR > 0 {
		segs = append(segs, seg{fmt.Sprintf("  #%d", it.PR), dim})
	}
	return renderSegs(segs, m.width, cursor, nil)
}

func (m model) renderPR(r row, cursor, selected bool) string {
	switch {
	case r.spacer:
		return ""
	case r.header != "":
		return m.renderHeader(r, m.listWidth())
	}
	p := r.pr
	queued := p.Queue != ""

	var flags []string
	if p.IsDraft {
		flags = append(flags, "DRAFT")
	}
	if p.Mergeable == "CONFLICTING" {
		flags = append(flags, "CONFLICT")
	}
	switch p.ReviewDecision {
	case "APPROVED":
		flags = append(flags, map[bool]string{true: "approved", false: "✓approved"}[queued])
	case "CHANGES_REQUESTED":
		flags = append(flags, map[bool]string{true: "changes requested", false: "✗changes"}[queued])
	}
	flag := ""
	if len(flags) > 0 {
		flag = " [" + strings.Join(flags, " ") + "]"
	}
	author := p.Author.Login
	if author == "" {
		author = "?"
	}

	segs := []seg{cursorSeg(cursor), boxSeg(selected), {fmt.Sprintf("#%-5d ", p.Number), plain}}
	var override *lipgloss.Style
	if queued {
		// queued PRs: queue label instead of check status, the whole line yellow
		segs = append(segs, seg{fmt.Sprintf("%-14s ", p.Queue), plain})
		override = &yellow
	} else {
		label := checkLabel(core.CheckState(*p))
		if m.flash[prKey(*p)] { // checks just changed
			label.style = label.style.Reverse(true)
		}
		segs = append(segs, seg{fmt.Sprintf("%-14s ", label.text), label.style})
	}
	segs = append(segs, seg{fmt.Sprintf("%s  @%s%s", p.Title, author, flag), plain})
	segs = append(segs, seg{"  " + age(p.CreatedAt), dim})
	if n := len(p.Comments); n > 0 {
		segs = append(segs, seg{fmt.Sprintf(" ✎%d", n), dim})
	}
	return renderSegs(segs, m.listWidth(), cursor, override)
}

func (m model) tabs() string {
	var left, right []string
	for _, s := range pages {
		if !m.pageVisible(s) {
			continue
		}
		tab := inactiveTab.Render(pageNames[s])
		if s == m.activeScreen() {
			tab = activeTab.Render(pageNames[s])
		}
		// The dependency bots are their own thing, so they sit at the far right.
		if s == screenDependabot || s == screenRenovate {
			right = append(right, tab)
		} else {
			left = append(left, tab)
		}
	}
	l := lipgloss.JoinHorizontal(lipgloss.Bottom, left...)
	r, rw := "", 0
	if len(right) > 0 {
		r = lipgloss.JoinHorizontal(lipgloss.Bottom, right...)
		rw = lipgloss.Width(r)
	}
	// the gap line fills the space between
	gap := tabGap.Render(strings.Repeat(" ", max(0, m.width-lipgloss.Width(l)-rw-2)))
	return lipgloss.JoinHorizontal(lipgloss.Bottom, l, gap, r)
}

func (m model) statusBar(label, text string) string {
	key := statusKey.Render(label)
	// Only what the current page uses is shown; the modes (demo, read-only, admin bypass) always are.
	right := ""
	switch m.screen {
	case screenStart:
		if m.update != "" {
			right = statusKey.Render("↑ " + m.update + " · U")
		}
	case screenRepos, screenQueue, screenRenovate, screenPRs, screenDependabot:
		if m.org != "" {
			right = statusOrg.Render(m.org)
		}
		if m.screen == screenPRs || m.screen == screenDependabot { // the sweep uses the merge method
			right += statusMethod.Render(methods[m.method])
		}
	}
	if m.adminBypass {
		right = statusAlert.Render("ADMIN BYPASS") + right
	}
	if m.readOnly {
		right = statusMethod.Render("READ-ONLY") + right
	}
	if m.be.Name() != core.GitHubName {
		right = statusKey.Render("DEMO") + right
	}
	right += statusText.Render("prq " + m.version) // always visible, on every page
	textW := max(0, m.width-lipgloss.Width(key)-lipgloss.Width(right))
	return key + statusText.Width(textW).Render(trunc(text, textW-2)) + right
}

func (m model) centered(content string, h int) string {
	return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, content)
}

// statCards is the org overview row on the start page.
// The cards are always shown; while the numbers are still loading each one shows a spinner in its own
// colour. All cards share one width: the widest label or number, so they never jump when numbers arrive.
func (m model) statCards() string {
	type card struct {
		n     int
		label string
		style lipgloss.Style
	}
	var s core.Stats
	if m.stats != nil {
		s = *m.stats
	}
	cards := []card{{s.Open, "open PRs", bold}, {s.Green, "passing", green}, {s.Failing, "failing", red},
		{s.Pending, "pending", yellow}, {s.Queued, "in queue", pinkBold},
		{s.Renovate + s.Dependabot, "bot PRs", bold}} // one card, so the row never changes size
	if m.width < 80 { // narrow terminal: keep the essentials
		cards = []card{cards[0], cards[1], cards[2], cards[4]}
	}
	inner := 0
	for _, c := range cards {
		inner = max(inner, lipgloss.Width(c.label), lipgloss.Width(fmt.Sprint(c.n)))
	}
	box := cardStyle.Width(inner + cardStyle.GetHorizontalPadding()).Align(lipgloss.Center)
	rendered := make([]string, len(cards))
	for i, c := range cards {
		value := c.style.Bold(true).Render(fmt.Sprint(c.n))
		if m.stats == nil {
			sp := m.spin // a copy, so the shared spinner keeps its own colour
			sp.Style = c.style
			value = strings.TrimSpace(sp.View())
		}
		rendered[i] = box.Render(lipgloss.JoinVertical(lipgloss.Center, value, dim.Render(c.label)))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
}

func (m model) startView(h int) string {
	status := red.Render("Not logged in")
	if m.loggedIn {
		status = green.Render("Logged in") + " as " + bold.Render(m.user)
	}
	var lines []string
	lines = append(lines, status)
	if m.authErr != "" {
		lines = append(lines, dim.Render(trunc(strings.SplitN(m.authErr, "\n", 2)[0], max(20, m.width-20))))
	}
	lines = append(lines, "")
	for i, item := range m.startItems() {
		lines = append(lines, renderSegs([]seg{cursorSeg(i == m.startCur), {item.label, plain}}, 44, i == m.startCur, nil))
	}
	menu := dialogBox.Padding(0, 3).Render(strings.Join(lines, "\n"))

	var parts []string
	if h >= 22 && m.width >= 50 {
		parts = append(parts, logo("PR QUEUE"), dim.Render("queue pull requests across your org · "+m.version), "")
	}
	if m.loggedIn && h >= 17 {
		parts = append(parts, m.statCards(), "")
	}
	parts = append(parts, menu)
	return m.centered(lipgloss.JoinVertical(lipgloss.Center, parts...), h)
}

// queueView / renovateView hold a hint when there is nothing to show.
func (m model) emptyHint(text string) string { return m.centered(dim.Render(text), m.listHeight()) }

func (m model) detailView(w, h int) string {
	st := lipgloss.NewStyle().BorderStyle(lipgloss.NormalBorder()).BorderLeft(true).
		BorderForeground(colHighlight).PaddingLeft(1).Width(w - 2).MaxHeight(h).Height(h)
	r := m.prList.current()
	if r == nil || r.pr == nil {
		return st.Render(dim.Render("Move to a PR to see details"))
	}
	p := r.pr
	d, ok := m.detail[prKey(*p)]
	lines := []string{bold.Render(fmt.Sprintf("#%d %s", p.Number, p.Title)), dim.Render("@" + p.Author.Login + "  " + age(p.CreatedAt) + " old")}
	if !ok || d == nil {
		return st.Render(strings.Join(append(lines, "", dim.Render("loading…")), "\n"))
	}
	if d.Err != "" {
		return st.Render(strings.Join(append(lines, "", red.Render(trunc(d.Err, w-4))), "\n"))
	}
	lines = append(lines, dim.Render(d.HeadRefName+" → "+d.BaseRefName),
		fmt.Sprintf("%s %s  %d files", green.Render(fmt.Sprintf("+%d", d.Additions)), red.Render(fmt.Sprintf("−%d", d.Deletions)), d.ChangedFiles))
	if len(d.Labels) > 0 {
		var names []string
		for _, l := range d.Labels {
			names = append(names, l.Name)
		}
		lines = append(lines, dim.Render("labels: "+strings.Join(names, ", ")))
	}
	var who []string
	for _, rv := range d.LatestReviews {
		who = append(who, fmt.Sprintf("%s (%s)", rv.Author.Login, strings.ToLower(rv.State)))
	}
	for _, rq := range d.ReviewRequests {
		who = append(who, "requested: "+max2(rq.Login, rq.Name))
	}
	if len(who) > 0 {
		lines = append(lines, "", bold.Render("Reviews"), strings.Join(who, ", "))
	}
	if len(d.StatusCheckRollup) > 0 {
		lines = append(lines, "", bold.Render("Checks"))
		for _, c := range d.StatusCheckRollup {
			l := checkLabel(core.Classify(c))
			lines = append(lines, l.style.Render(strings.Fields(l.text)[0])+" "+trunc(max2(c.Name, c.Context), w-6))
		}
	}
	if body := strings.TrimSpace(d.Body); body != "" {
		lines = append(lines, "", bold.Render("Description"))
		blank := false
		for _, bl := range strings.Split(strings.ReplaceAll(body, "\r", ""), "\n") {
			if strings.TrimSpace(bl) == "" { // collapse blank runs
				if blank {
					continue
				}
				blank = true
			} else {
				blank = false
			}
			lines = append(lines, dim.Render(trunc(bl, w-4)))
		}
	}
	return st.Render(strings.Join(lines, "\n"))
}

func max2(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (m model) helpView(h int) string {
	keys := [][2]string{
		{"Tab / Shift+Tab", "next / previous page"},
		{"↑ / ↓", "move (←/→ changes value where shown)"},
		{"Space / a", "select / select all"},
		{"Enter", "confirm · queue or merge PRs on the PR page"},
		{"A", "admin bypass on/off: merge past protection"},
		{"/", "filter PRs as you type (Enter keeps, Esc clears)"},
		{"f", "only PRs with passing checks"},
		{"t", "sort: updated, number, author, oldest"},
		{"d", "detail panel (wide terminals)"},
		{"s", "merge method: squash, merge, rebase"},
		{"v / e / r", "approve · mark ready · re-run failed checks"},
		{"S", "sweep: approve + queue all green bot PRs"},
		{"o / y", "open in browser · copy URL"},
		{"u", "reload (Renovate page)"},
		{"T", "next colour theme"},
		{"U", "update prq when a new version is out"},
		{"q", "quit"},
	}
	var lines []string
	for _, k := range keys {
		lines = append(lines, pinkBold.Render(fmt.Sprintf("%-16s", k[0]))+k[1])
	}
	return m.centered(dialogBox.Render(bold.Render("Keys")+"\n\n"+strings.Join(lines, "\n")), h)
}

func (m model) confirmView(h int) string {
	const maxShown = 8
	var lines []string
	for i, t := range m.act.lines {
		if i == maxShown {
			lines = append(lines, dim.Render(fmt.Sprintf("… and %d more", len(m.act.lines)-maxShown)))
			break
		}
		lines = append(lines, t)
	}
	question := pinkBold.Render(m.act.title)
	yes, no := button.Render("Yes"), buttonOn.Render("No")
	if m.confirmYes {
		yes, no = buttonOn.Render("Yes"), button.Render("No")
	}
	buttons := lipgloss.JoinHorizontal(lipgloss.Top, yes, no)
	box := dialogBox.Render(lipgloss.JoinVertical(lipgloss.Center,
		question, "", strings.Join(lines, "\n"), buttons))
	return m.centered(box, h)
}

func (m model) resultsView(h int) string {
	var lines []string
	for i, l := range m.results {
		if i == max(1, h-8) {
			lines = append(lines, dim.Render(fmt.Sprintf("… and %d more", len(m.results)-i)))
			break
		}
		switch {
		case strings.HasPrefix(l, "✓"):
			l = green.Render("✓") + l[len("✓"):]
		case strings.HasPrefix(l, "✗"):
			l = red.Render("✗") + l[len("✗"):]
		}
		lines = append(lines, trunc(l, max(20, m.width-14)))
	}
	return m.centered(dialogBox.Render(strings.Join(lines, "\n")), h)
}

func (m model) View() string {
	if m.width == 0 { // before the first WindowSizeMsg
		return ""
	}
	h := m.listHeight()
	var ctx, content, label, hint string

	switch {
	case m.err != "":
		w := min(80, m.width-8)
		content = m.centered(errorBox.Width(w).Render(red.Bold(true).Render("Error")+"\n\n"+m.err), h)
		label, hint = "ERROR", "Press any key"
	case m.loading != "":
		content = m.centered(m.spin.View()+" "+m.loading, h)
		label, hint = "LOADING", "Working…  q to quit"
	case m.help:
		content = m.helpView(h)
		label, hint = "HELP", "Press any key to close"
	default:
		switch m.screen {
		case screenStart:
			content = m.startView(h)
			label, hint = "START", "Enter select · Tab next page · ? help · q quit"
		case screenRepos:
			l := m.repoList
			ctx = dim.Render(fmt.Sprintf("  %d/%d selected", len(l.sel), len(l.selectable())))
			content = l.view(h, m.renderRepo)
			label = "REPOS"
			hint = "Space select · a all · Enter continue · ? help"
		case screenPRs:
			l := m.prList
			parts := []string{fmt.Sprintf("%d/%d selected", len(l.sel), len(l.selectable())), "sort: " + sortNames[m.sortMode]}
			if m.filtering {
				parts = append(parts, "filter: "+m.filter+"▏")
			} else if m.filter != "" {
				parts = append(parts, "filter: "+m.filter)
			}
			if m.greenOnly {
				parts = append(parts, "passing only")
			}
			if m.refreshing {
				parts = append(parts, m.spin.View()+"refreshing")
			} else if !m.lastRefresh.IsZero() {
				if time.Since(m.lastRefresh) > staleAfter { // refreshes have been failing: say so
					parts = append(parts, yellow.Render("updated "+age(m.lastRefresh.Format(time.RFC3339))+" ago"))
				} else {
					parts = append(parts, refreshClock(m.nextRefresh))
				}
			}
			ctx = dim.Render("  " + strings.Join(parts, " · "))
			content = l.view(h, m.renderPR)
			if m.panelOpen() {
				lw := m.listWidth()
				left := lipgloss.NewStyle().Width(lw).Height(h).Render(content)
				content = lipgloss.JoinHorizontal(lipgloss.Top, left, m.detailView(m.width-lw, h))
			}
			label = "PRS"
			hint = "Space select · Enter queue/merge · s method · / filter · ? help"
			if m.filtering {
				label, hint = "FILTER", "type to filter · ↑/↓ move · Enter keep · Esc clear"
			}
		case screenRenovate:
			l := m.rvList
			ctx = dim.Render(fmt.Sprintf("  %d/%d selected", len(l.sel), len(l.selectable())))
			content = l.view(h, m.renderRenovate)
			if len(l.selectable()) == 0 {
				ctx = dim.Render("  No Renovate updates are waiting – everything Renovate wants to do already has a PR")
			}
			label = "RENOVATE"
			hint = "Space select · Enter create PRs / rebase · u reload · ? help"
		case screenDependabot:
			l := m.depList
			ctx = dim.Render(fmt.Sprintf("  %d/%d selected", len(l.sel), len(l.selectable())))
			content = l.view(h, m.renderPR)
			if len(l.selectable()) == 0 {
				content = m.emptyHint("Dependabot has no open PRs in the selected repos")
			}
			label = "DEPENDABOT"
			hint = "Space select · Enter rebase · S sweep · s method · ? help"
		case screenQueue:
			l := m.queueList
			ctx = dim.Render(fmt.Sprintf("  %d waiting to merge in the selected repos", len(l.selectable())))
			content = l.view(h, m.renderQueueRow)
			if len(l.selectable()) == 0 {
				content = m.emptyHint("Nothing is in the merge queue or waiting for auto-merge")
			}
			label = "QUEUE"
			hint = "o open · y copy URL · ? help · q quit"
		case screenConfirm:
			content = m.confirmView(h)
			label, hint = "CONFIRM", "←/→ choose · Enter confirm · y yes · n/Esc no"
		case screenResults:
			content = m.resultsView(h)
			label, hint = "RESULT", "Press any key to refresh the list"
		}
	}

	if m.note != "" {
		ctx = yellow.Render("  " + m.note)
	}
	if m.toast != "" { // toast in the corner of the context line
		t := toastStyle.Render(trunc(m.toast, max(10, m.width/2)))
		ctx = lipgloss.NewStyle().Width(max(0, m.width-lipgloss.Width(t))).MaxHeight(1).Render(ctx) + t
	}
	body := lipgloss.NewStyle().Height(h).Render(content)
	return lipgloss.JoinVertical(lipgloss.Left, m.tabs(), ctx, body, m.statusBar(label, hint))
}

// Config is everything the user interface needs from the outside. Nothing here is a global: the
// composition root (cmd/prq) decides which adapter to use and passes the rest of the settings in.
type Config struct {
	Backend  core.Backend // GitHub (ghcli) or the demo adapter
	Org      string       // organisation given on the command line, or ""
	Version  string       // shown in the corner and compared with the newest release
	ReadOnly bool         // refuse every action that changes something on GitHub
}

// Run shows the interface until the user quits. It returns a message to print after the screen has been
// restored (for example the goodbye after an uninstall), or "".
func Run(cfg Config) (string, error) {
	final, err := tea.NewProgram(newModel(cfg), tea.WithAltScreen()).Run()
	if err != nil {
		return "", err
	}
	if fm, ok := final.(model); ok {
		return fm.farewell, nil
	}
	return "", nil
}
