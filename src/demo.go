package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// demoBackend is a stand-in adapter for `prq --demo`: fake organisations, repos and PRs held in memory.
// It never starts gh and never touches the network, so it is safe for screenshots, demos and tests.
// Actions really change the in-memory state (a queued PR shows as queued, an approved one as approved).
type demoBackend struct {
	mu      sync.Mutex
	latency time.Duration     // simulated network delay, so spinners and refreshes can be seen
	prs     map[string][]PR   // "org/repo" -> PRs
	boards  map[string]string // "org/repo" -> Dependency Dashboard issue body
	nextPR  map[string]int
}

var _ Backend = (*demoBackend)(nil)

const demoUser = "demo-user"

func newDemoBackend() *demoBackend {
	d := &demoBackend{latency: 250 * time.Millisecond, nextPR: map[string]int{}}
	d.seed()
	return d
}

func (d *demoBackend) Name() string { return "demo" }

func (d *demoBackend) wait() {
	if d.latency > 0 {
		time.Sleep(d.latency)
	}
}

// demoURL is deliberately not a real address: nothing in demo mode points at GitHub.
func demoURL(org, repo string, n int) string {
	return fmt.Sprintf("https://demo.invalid/%s/%s/pull/%d", org, repo, n)
}

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }

func runOK(name string) check {
	return check{Typename: "CheckRun", Status: "COMPLETED", Conclusion: "SUCCESS", Name: name}
}
func runFail(name string) check {
	return check{Typename: "CheckRun", Status: "COMPLETED", Conclusion: "FAILURE", Name: name}
}
func runWait(name string) check {
	return check{Typename: "CheckRun", Status: "IN_PROGRESS", Name: name}
}

func checksPass() []check { return []check{runOK("build"), runOK("test"), runOK("lint")} }
func checksFail() []check { return []check{runOK("build"), runFail("test"), runOK("lint")} }
func checksWait() []check { return []check{runOK("build"), runWait("test"), runWait("lint")} }

func (d *demoBackend) seed() {
	const h = time.Hour
	const day = 24 * time.Hour
	add := func(org, repo string, pr PR) {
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
	reno := func(n int, title, branch string, created time.Duration, checks []check) PR {
		p := PR{Number: n, Title: title, HeadRefName: branch, CreatedAt: ago(created), UpdatedAt: ago(created / 2),
			StatusCheckRollup: checks}
		p.Author.Login = "app/renovate"
		return p
	}
	human := func(n int, title, who string, created time.Duration, checks []check, comments int) PR {
		p := PR{Number: n, Title: title, CreatedAt: ago(created), UpdatedAt: ago(created / 3),
			StatusCheckRollup: checks, Comments: make([]struct{}, comments)}
		p.Author.Login = who
		return p
	}
	d.prs = map[string][]PR{}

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

func (d *demoBackend) CurrentUser() (string, error) { d.wait(); return demoUser, nil }

func (d *demoBackend) Orgs() ([]string, error) { d.wait(); return []string{"acme", "globex"}, nil }

func (d *demoBackend) Repos(org string) ([]string, error) {
	d.wait()
	switch org {
	case "acme":
		return []string{"api-gateway", "billing-service", "docs-site", "web-app"}, nil
	case "globex":
		return []string{"infra", "website"}, nil
	}
	return nil, fmt.Errorf("demo: unknown organisation %q", org)
}

func (d *demoBackend) OpenPRs(org string, repos []string) (map[string][]PR, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	res := map[string][]PR{}
	for _, repo := range repos {
		src := d.prs[org+"/"+repo]
		cp := make([]PR, len(src))
		copy(cp, src)
		res[repo] = cp
	}
	return res, nil
}

func (d *demoBackend) Stats(org string) (stats, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	var s stats
	for key, list := range d.prs {
		if !strings.HasPrefix(key, org+"/") {
			continue
		}
		for _, p := range list {
			s.Open++
			switch checkState(p) {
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
			if strings.Contains(p.Author.Login, "renovate") {
				s.Renovate++
			}
		}
	}
	return s, nil
}

func (d *demoBackend) Detail(org string, pr PR) prDetail {
	d.wait()
	det := prDetail{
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
func (d *demoBackend) find(org string, pr PR) *PR {
	list := d.prs[org+"/"+pr.Repo]
	for i := range list {
		if list[i].Number == pr.Number {
			return &list[i]
		}
	}
	return nil
}

func (d *demoBackend) Queue(org, method string, pr PR) (string, error) {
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
	if org == "acme" && pr.Repo == "api-gateway" { // this demo repo has a merge queue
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

func (d *demoBackend) Approve(org string, pr PR) (string, error) {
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

func (d *demoBackend) MarkReady(org string, pr PR) (string, error) {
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

func (d *demoBackend) RerunFailed(org string, pr PR) (string, error) {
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

func (d *demoBackend) OpenInBrowser(org string, pr PR) error { return nil }

func (d *demoBackend) RenovateDashboards(org string, repos []string) []rvRepo {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	res := make([]rvRepo, len(repos))
	for i, repo := range repos {
		if body, ok := d.boards[org+"/"+repo]; ok {
			res[i] = parseDashboard(repo, 1, body)
		} else {
			res[i] = rvRepo{Repo: repo}
		}
	}
	return res
}

func (d *demoBackend) TickRenovate(org string, items []rvItem) []string {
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
			p := PR{Number: n, Title: it.Title, URL: demoURL(org, it.Repo, n), Repo: it.Repo, Mergeable: "MERGEABLE",
				HeadRefName: "renovate/new-" + fmt.Sprint(n), CreatedAt: ago(time.Minute), UpdatedAt: ago(time.Minute),
				StatusCheckRollup: checksWait()}
			p.Author.Login = "app/renovate"
			d.prs[key] = append(d.prs[key], p)
		}
		lines = append(lines, fmt.Sprintf("✓ %s  %s  ticked – Renovate picks it up on its next run", it.Repo, it.Title))
	}
	return lines
}
