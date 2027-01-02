// Package demo is a stand-in adapter behind the core.Backend port, used by `prq --demo`: fake
// organisations, repos and PRs held in memory. It never starts gh and never touches the network, so it
// is safe for screenshots, demos and tests.
package demo

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"prq/internal/core"
)

// Name is what Backend.Name returns for this adapter.
const Name = "demo"

// Backend holds the fake data. Actions really change the in-memory state (a queued PR shows as
// queued, an approved one as approved).
type Backend struct {
	mu      sync.Mutex
	latency time.Duration        // simulated network delay, so spinners and refreshes can be seen
	prs     map[string][]core.PR // "org/repo" -> PRs
	boards  map[string]string    // "org/repo" -> Dependency Dashboard issue body
	nextPR  map[string]int
}

var _ core.Backend = (*Backend)(nil)

const demoUser = "demo-user"

// New returns the demo data with a small simulated delay on every call.
func New() *Backend {
	d := &Backend{latency: 250 * time.Millisecond, nextPR: map[string]int{}}
	d.seed()
	return d
}

// NewInstant is New without the delay, for tests.
func NewInstant() *Backend {
	d := &Backend{nextPR: map[string]int{}}
	d.seed()
	return d
}

// Name implements core.Backend.
func (d *Backend) Name() string { return Name }

func (d *Backend) wait() {
	if d.latency > 0 {
		time.Sleep(d.latency)
	}
}

// demoURL is deliberately not a real address: nothing in demo mode points at GitHub.
func demoURL(org, repo string, n int) string {
	return fmt.Sprintf("https://demo.invalid/%s/%s/pull/%d", org, repo, n)
}

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }

func runOK(name string) core.Check {
	return core.Check{Typename: "CheckRun", Status: "COMPLETED", Conclusion: "SUCCESS", Name: name}
}
func runFail(name string) core.Check {
	return core.Check{Typename: "CheckRun", Status: "COMPLETED", Conclusion: "FAILURE", Name: name}
}
func runWait(name string) core.Check {
	return core.Check{Typename: "CheckRun", Status: "IN_PROGRESS", Name: name}
}

func checksPass() []core.Check { return []core.Check{runOK("build"), runOK("test"), runOK("lint")} }
func checksFail() []core.Check { return []core.Check{runOK("build"), runFail("test"), runOK("lint")} }
func checksWait() []core.Check {
	return []core.Check{runOK("build"), runWait("test"), runWait("lint")}
}

func (d *Backend) seed() {
	const h = time.Hour
	const day = 24 * time.Hour
	add := func(org, repo string, pr core.PR) {
		key := org + "/" + repo
		pr.Repo = repo
		pr.URL = demoURL(org, repo, pr.Number)
		if pr.HeadRefName == "" {
			pr.HeadRefName = fmt.Sprintf("feature/%d", pr.Number)
		}
		if pr.Mergeable == "" {
			pr.Mergeable = "MERGEABLE"
		}
		d.prs[key] = append(d.prs[key], pr)
		if pr.Number >= d.nextPR[key] {
			d.nextPR[key] = pr.Number + 1
		}
	}
	reno := func(n int, title, branch string, created time.Duration, checks []core.Check) core.PR {
		p := core.PR{Number: n, Title: title, HeadRefName: branch, CreatedAt: ago(created), UpdatedAt: ago(created / 2),
			StatusCheckRollup: checks}
		p.Author.Login = "app/renovate"
		return p
	}
	human := func(n int, title, who string, created time.Duration, checks []core.Check, comments int) core.PR {
		p := core.PR{Number: n, Title: title, CreatedAt: ago(created), UpdatedAt: ago(created / 3),
			StatusCheckRollup: checks, Comments: make([]struct{}, comments)}
		p.Author.Login = who
		return p
	}
	d.prs = map[string][]core.PR{}

	// acme/api-gateway – has a merge queue
	add("acme", "api-gateway", reno(101, "Update module golang.org/x/net to v0.44.0", "renovate/golang.org-x-net-0.x", 20*h, checksPass()))
	add("acme", "api-gateway", reno(102, "Update dependency go to v1.27", "renovate/go-1.x", 2*day, checksPass()))
	add("acme", "api-gateway", reno(103, "Update module github.com/spf13/cobra to v1.10", "renovate/cobra-1.x", 5*h, checksWait()))
	add("acme", "api-gateway", human(88, "Add rate limiting per API key", "maria", 3*day, checksPass(), 4))
	add("acme", "api-gateway", human(91, "Draft: switch router to the new matcher", "jonas", 6*day, nil, 0))
	d.prs["acme/api-gateway"][4].IsDraft = true
	d.prs["acme/api-gateway"][3].ReviewDecision = "APPROVED"
	d.prs["acme/api-gateway"][3].Queue = "IN QUEUE #1"

	// acme/billing-service
	add("acme", "billing-service", reno(54, "Update dependency stripe to v14", "renovate/stripe-14.x", 4*day, checksFail()))
	add("acme", "billing-service", reno(55, "Update postgres Docker tag to v17.2", "renovate/postgres-17.x", 30*h, checksPass()))
	add("acme", "billing-service", human(49, "Fix rounding of VAT on credit notes", "li", 2*day, checksPass(), 7))
	d.prs["acme/billing-service"][2].ReviewDecision = "CHANGES_REQUESTED"
	add("acme", "billing-service", human(50, "Invoice PDF: add company logo", "sam", 9*h, checksWait(), 1))

	// acme/docs-site
	add("acme", "docs-site", reno(31, "Update dependency vitepress to v1.6", "renovate/vitepress-1.x", 3*day, checksPass()))
	add("acme", "docs-site", reno(32, "Update dependency typescript to v5.9", "renovate/typescript-5.x", 8*h, checksPass()))
	add("acme", "docs-site", human(29, "Document the new webhook retries", "maria", 5*day, checksPass(), 2))
	d.prs["acme/docs-site"][2].Mergeable = "CONFLICTING"

	// acme/web-app
	add("acme", "web-app", reno(140, "Update dependency react to v19.2", "renovate/react-19.x", 26*h, checksPass()))
	add("acme", "web-app", reno(141, "Update dependency vite to v7", "renovate/vite-7.x", 3*day, checksFail()))
	add("acme", "web-app", human(142, "Dark mode for the settings page", "sam", 4*day, checksPass(), 9))
	d.prs["acme/web-app"][2].ReviewDecision = "APPROVED"
	d.prs["acme/web-app"][2].Queue = "AUTO-MERGE"
	add("acme", "web-app", human(143, "Remove unused feature flags", "li", 12*h, checksPass(), 0))

	// globex/mobile-app uses Dependabot instead of Renovate
	depend := func(n int, title, branch string, created time.Duration, checks []core.Check) core.PR {
		p := reno(n, title, branch, created, checks)
		p.Author.Login = "app/dependabot"
		return p
	}
	add("globex", "mobile-app", depend(21, "Bump axios from 1.7.2 to 1.9.0", "dependabot/npm_and_yarn/axios-1.9.0", 2*day, checksPass()))
	add("globex", "mobile-app", depend(22, "Bump jest from 29.7.0 to 30.0.0", "dependabot/npm_and_yarn/jest-30.0.0", 6*h, checksFail()))

	// globex
	add("globex", "infra", reno(12, "Update terraform aws to v6", "renovate/terraform-aws-6.x", 2*day, checksPass()))
	add("globex", "infra", human(14, "Add staging VPC peering", "ola", 7*day, checksPass(), 3))
	add("globex", "website", reno(7, "Update dependency astro to v5.4", "renovate/astro-5.x", 10*h, checksPass()))

	d.boards = map[string]string{
		"acme/api-gateway": dashboard(
			[]string{"Rate-Limited", "- [ ] <!-- unlimit-branch=renovate/grpc-1.x -->Update module google.golang.org/grpc to v1.75",
				"- [ ] <!-- unlimit-branch=renovate/otel-1.x -->Update module go.opentelemetry.io/otel to v1.38"},
			[]string{"Open", "- [ ] <!-- rebase-branch=renovate/golang.org-x-net-0.x -->[Update module golang.org/x/net to v0.44.0](../pull/101)",
				"- [ ] <!-- rebase-branch=renovate/go-1.x -->[Update dependency go to v1.27](../pull/102)",
				"- [ ] <!-- rebase-all-open-prs -->**Click on this checkbox to rebase all open PRs at once**"}),
		"acme/billing-service": dashboard(
			[]string{"Pending Approval", "- [ ] <!-- approve-branch=renovate/major-node-22 -->Update dependency node to v22 (major)"},
			[]string{"Open", "- [ ] <!-- rebase-branch=renovate/stripe-14.x -->[Update dependency stripe to v14](../pull/54)",
				"- [ ] <!-- rebase-branch=renovate/postgres-17.x -->[Update postgres Docker tag to v17.2](../pull/55)"}),
		"acme/docs-site": dashboard(
			[]string{"Awaiting Schedule", "- [ ] <!-- unschedule-branch=renovate/eslint-9.x -->Update dependency eslint to v9"},
			[]string{"Open", "- [ ] <!-- rebase-branch=renovate/vitepress-1.x -->[Update dependency vitepress to v1.6](../pull/31)"}),
		"acme/web-app": dashboard(nil,
			[]string{"Open", "- [ ] <!-- rebase-branch=renovate/react-19.x -->[Update dependency react to v19.2](../pull/140)",
				"- [ ] <!-- rebase-branch=renovate/vite-7.x -->[Update dependency vite to v7](../pull/141)"}),
		"globex/infra": dashboard(
			[]string{"Edited/Blocked", "- [ ] <!-- rebase-branch=renovate/terraform-null-3.x -->Update terraform null to v3.3"}, nil),
	}
}

func dashboard(sections ...[]string) string {
	var b strings.Builder
	b.WriteString("This issue lists Renovate updates and detected dependencies.\n\n")
	for _, s := range sections {
		if len(s) == 0 {
			continue
		}
		b.WriteString("## " + s[0] + "\n\n")
		for _, l := range s[1:] {
			b.WriteString(l + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("## Detected Dependencies\n\n- [ ] <!-- manual job -->Check this box to trigger a request for Renovate to run again\n")
	return b.String()
}

func (d *Backend) CurrentUser() (string, error) { d.wait(); return demoUser, nil }

func (d *Backend) Orgs() ([]string, error) { d.wait(); return []string{"acme", "globex"}, nil }

func (d *Backend) Repos(org string) ([]string, error) {
	d.wait()
	switch org {
	case "acme":
		return []string{"api-gateway", "billing-service", "docs-site", "web-app"}, nil
	case "globex":
		return []string{"infra", "mobile-app", "website"}, nil
	}
	return nil, fmt.Errorf("demo: unknown organisation %q", org)
}

func (d *Backend) OpenPRs(org string, repos []string) (map[string][]core.PR, core.Tools, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	res := map[string][]core.PR{}
	var tools core.Tools
	for _, repo := range repos {
		src := d.prs[org+"/"+repo]
		cp := make([]core.PR, len(src))
		copy(cp, src)
		for i := range cp {
			p := &cp[i]
			p.MergeNow = !hasMergeQueue(org, repo) && p.Queue == "" && !p.IsDraft && p.Mergeable == "MERGEABLE" &&
				p.ReviewDecision == "APPROVED" && core.CheckState(*p) == "pass"
		}
		res[repo] = cp
		_, board := d.boards[org+"/"+repo]
		tools = tools.Merge(core.Tools{Renovate: board, MergeQueue: hasMergeQueue(org, repo)})
	}
	return res, tools, nil
}

func (d *Backend) RebaseDependabot(org string, pr core.PR) (string, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.find(org, pr)
	if p == nil {
		return "", errors.New("pull request not found")
	}
	p.StatusCheckRollup = checksWait()
	return "asked Dependabot to rebase", nil
}

func (d *Backend) Stats(org string) (core.Stats, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	var s core.Stats
	for key, list := range d.prs {
		if !strings.HasPrefix(key, org+"/") {
			continue
		}
		for _, p := range list {
			s.Open++
			switch core.CheckState(p) {
			case "pass":
				s.Green++
			case "fail":
				s.Failing++
			case "pending":
				s.Pending++
			}
			if p.Queue != "" {
				s.Queued++
			}
			if core.IsRenovate(p.Author.Login) {
				s.Renovate++
			}
			if core.IsDependabot(p.Author.Login) {
				s.Dependabot++
			}
		}
	}
	return s, nil
}

func (d *Backend) Detail(org string, pr core.PR) core.PRDetail {
	d.wait()
	det := core.PRDetail{
		Body:              fmt.Sprintf("Demo data. This is the description of **%s**.\n\n- nothing here is real\n- no GitHub was contacted", pr.Title),
		Additions:         10 + pr.Number%90,
		Deletions:         pr.Number % 40,
		ChangedFiles:      1 + pr.Number%7,
		HeadRefName:       pr.HeadRefName,
		BaseRefName:       "main",
		StatusCheckRollup: pr.StatusCheckRollup,
	}
	if strings.Contains(pr.Author.Login, "renovate") {
		det.Labels = append(det.Labels, struct{ Name string }{"dependencies"})
	} else {
		det.ReviewRequests = append(det.ReviewRequests, struct {
			Login string `json:"login"`
			Name  string `json:"name"`
		}{Login: "maria"})
	}
	if pr.ReviewDecision == "APPROVED" {
		det.LatestReviews = append(det.LatestReviews, struct {
			Author struct{ Login string } `json:"author"`
			State  string                 `json:"state"`
		}{Author: struct{ Login string }{"maria"}, State: "APPROVED"})
	}
	return det
}

// find returns a pointer to the stored PR; the caller must hold d.mu.
func (d *Backend) find(org string, pr core.PR) *core.PR {
	list := d.prs[org+"/"+pr.Repo]
	for i := range list {
		if list[i].Number == pr.Number {
			return &list[i]
		}
	}
	return nil
}

func (d *Backend) Queue(org, method string, pr core.PR) (string, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.find(org, pr)
	switch {
	case p == nil:
		return "", errors.New("pull request not found")
	case p.Mergeable == "CONFLICTING":
		return "", errors.New("could not be queued: the branch has merge conflicts")
	case p.Queue != "":
		return "already queued", nil
	}
	if hasMergeQueue(org, pr.Repo) {
		n := 1
		for _, q := range d.prs[org+"/"+pr.Repo] {
			if strings.HasPrefix(q.Queue, "IN QUEUE") {
				n++
			}
		}
		p.Queue = fmt.Sprintf("IN QUEUE #%d", n)
		return fmt.Sprintf("added to merge queue (position %d)", n), nil
	}
	p.Queue = "AUTO-MERGE"
	return "auto-merge enabled (" + method + ")", nil
}

// hasMergeQueue: one demo repo has a merge queue.
func hasMergeQueue(org, repo string) bool { return org == "acme" && repo == "api-gateway" }

// Merge removes the PR from the open ones.
func (d *Backend) Merge(org, method string, pr core.PR, admin bool) (string, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	key := org + "/" + pr.Repo
	for i, p := range d.prs[key] {
		if p.Number != pr.Number {
			continue
		}
		if p.Mergeable == "CONFLICTING" {
			return "", errors.New("could not be merged: the branch has merge conflicts")
		}
		d.prs[key] = append(d.prs[key][:i:i], d.prs[key][i+1:]...)
		if admin {
			return "merged with admin bypass (" + method + ")", nil
		}
		return "merged (" + method + ")", nil
	}
	return "", errors.New("pull request not found")
}

func (d *Backend) Approve(org string, pr core.PR) (string, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.find(org, pr)
	if p == nil {
		return "", errors.New("pull request not found")
	}
	p.ReviewDecision = "APPROVED"
	return "approved", nil
}

func (d *Backend) MarkReady(org string, pr core.PR) (string, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.find(org, pr)
	if p == nil {
		return "", errors.New("pull request not found")
	}
	p.IsDraft = false
	return "marked as ready for review", nil
}

func (d *Backend) RerunFailed(org string, pr core.PR) (string, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.find(org, pr)
	if p == nil {
		return "", errors.New("pull request not found")
	}
	p.StatusCheckRollup = checksWait()
	return "failed checks started again", nil
}

func (d *Backend) OpenInBrowser(org string, pr core.PR) error { return nil }

func (d *Backend) RenovateDashboards(org string, repos []string) []core.RenovateRepo {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	res := make([]core.RenovateRepo, len(repos))
	for i, repo := range repos {
		if body, ok := d.boards[org+"/"+repo]; ok {
			res[i] = core.ParseDashboard(repo, 1, body)
		} else {
			res[i] = core.RenovateRepo{Repo: repo}
		}
	}
	return res
}

func (d *Backend) TickRenovate(org string, items []core.RenovateItem) []string {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	var lines []string
	for _, it := range items {
		key := org + "/" + it.Repo
		needle := "- [ ] <!-- " + it.Marker + " -->"
		if !strings.Contains(d.boards[key], needle) {
			lines = append(lines, fmt.Sprintf("✗ %s  %s: no longer waiting in the dashboard", it.Repo, it.Title))
			continue
		}
		d.boards[key] = strings.Replace(d.boards[key], needle, "- [x] <!-- "+it.Marker+" -->", 1)
		if !strings.HasPrefix(it.Marker, "rebase-") { // unlimit/approve/unschedule: Renovate opens a PR
			n := d.nextPR[key]
			d.nextPR[key] = n + 1
			p := core.PR{Number: n, Title: it.Title, URL: demoURL(org, it.Repo, n), Repo: it.Repo, Mergeable: "MERGEABLE",
				HeadRefName: "renovate/new-" + fmt.Sprint(n), CreatedAt: ago(time.Minute), UpdatedAt: ago(time.Minute),
				StatusCheckRollup: checksWait()}
			p.Author.Login = "app/renovate"
			d.prs[key] = append(d.prs[key], p)
		}
		lines = append(lines, fmt.Sprintf("✓ %s  %s  ticked – Renovate picks it up on its next run", it.Repo, it.Title))
	}
	return lines
}
