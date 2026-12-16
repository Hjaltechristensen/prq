package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var methods = []string{"squash", "merge", "rebase"}

type check struct {
	Typename   string `json:"__typename"`
	State      string `json:"state"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Name       string `json:"name"`    // check run
	Context    string `json:"context"` // commit status
}

type PR struct {
	Number         int      `json:"number"`
	Title          string   `json:"title"`
	URL            string   `json:"url"`
	HeadRefName    string   `json:"headRefName"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
	IsDraft        bool     `json:"isDraft"`
	Mergeable      string   `json:"mergeable"`
	ReviewDecision string   `json:"reviewDecision"`
	Comments       []struct{} `json:"comments"`
	Author         struct {
		Login string `json:"login"`
	} `json:"author"`
	StatusCheckRollup []check `json:"statusCheckRollup"`

	Repo  string `json:"-"`
	Queue string `json:"-"` // "IN QUEUE #1", "AUTO-MERGE" or ""
}

// clean removes control characters (terminal escape sequences, bells, ...) from text written by other
// people – PR titles, descriptions, check names – so it can never drive the user's terminal.
// Newlines are kept, tabs become spaces.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
			return -1
		}
		return r
	}, s)
}

// cleanLine is clean for single-line text.
func cleanLine(s string) string { return strings.ReplaceAll(clean(s), "\n", " ") }

func gh(args ...string) (string, error) { return ghIn("", args...) }

// ghIn runs gh with the given text on stdin.
func ghIn(stdin string, args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(cleanLine(msg))
	}
	return stdout.String(), nil
}

// currentUser returns the login of the authenticated user; an error means not logged in.
func currentUser() (string, error) {
	out, err := gh("api", "user", "--jq", ".login")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func fetchOrgs() ([]string, error) {
	out, err := gh("api", "user/orgs", "--jq", ".[].login")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

func defaultOrg() (string, error) {
	orgs, err := fetchOrgs()
	if err != nil {
		return "", err
	}
	if len(orgs) == 0 {
		return "", errors.New("you are not a member of any org; pass the org as an argument")
	}
	return orgs[0], nil
}

// stats is the org-wide overview on the start page.
type stats struct{ Open, Green, Failing, Pending, Queued, Renovate int }

const statsQuery = `query($q0:String!,$q1:String!,$q2:String!,$q3:String!,$q4:String!,$q5:String!){` +
	`a:search(query:$q0,type:ISSUE,first:1){issueCount} b:search(query:$q1,type:ISSUE,first:1){issueCount} ` +
	`c:search(query:$q2,type:ISSUE,first:1){issueCount} d:search(query:$q3,type:ISSUE,first:1){issueCount} ` +
	`e:search(query:$q4,type:ISSUE,first:1){issueCount} f:search(query:$q5,type:ISSUE,first:1){issueCount}}`

func fetchStats(org string) (stats, error) {
	base := "org:" + org + " is:pr is:open archived:false"
	out, err := gh("api", "graphql", "-f", "query="+statsQuery,
		"-f", "q0="+base, "-f", "q1="+base+" status:success", "-f", "q2="+base+" status:failure",
		"-f", "q3="+base+" status:pending", "-f", "q4="+base+" is:queued", "-f", "q5="+base+" author:app/renovate")
	if err != nil {
		return stats{}, err
	}
	var resp struct {
		Data map[string]struct {
			IssueCount int `json:"issueCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return stats{}, err
	}
	n := func(k string) int { return resp.Data[k].IssueCount }
	return stats{n("a"), n("b"), n("c"), n("d"), n("e"), n("f")}, nil
}

// prDetail feeds the side panel.
type prDetail struct {
	Body           string `json:"body"`
	Additions      int    `json:"additions"`
	Deletions      int    `json:"deletions"`
	ChangedFiles   int    `json:"changedFiles"`
	HeadRefName    string `json:"headRefName"`
	BaseRefName    string `json:"baseRefName"`
	Labels         []struct{ Name string } `json:"labels"`
	ReviewRequests []struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	} `json:"reviewRequests"`
	LatestReviews []struct {
		Author struct{ Login string } `json:"author"`
		State  string                 `json:"state"`
	} `json:"latestReviews"`
	StatusCheckRollup []check `json:"statusCheckRollup"`

	Err string `json:"-"`
}

func fetchDetail(org string, pr PR) prDetail {
	out, err := gh("pr", "view", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--json",
		"body,additions,deletions,changedFiles,headRefName,baseRefName,labels,reviewRequests,latestReviews,statusCheckRollup")
	var d prDetail
	if err != nil {
		d.Err = err.Error()
	} else if err := json.Unmarshal([]byte(out), &d); err != nil {
		d.Err = err.Error()
	}
	d.Body = clean(d.Body)
	d.HeadRefName, d.BaseRefName = cleanLine(d.HeadRefName), cleanLine(d.BaseRefName)
	for i := range d.Labels {
		d.Labels[i].Name = cleanLine(d.Labels[i].Name)
	}
	for i := range d.ReviewRequests {
		d.ReviewRequests[i].Login, d.ReviewRequests[i].Name = cleanLine(d.ReviewRequests[i].Login), cleanLine(d.ReviewRequests[i].Name)
	}
	for i := range d.LatestReviews {
		d.LatestReviews[i].Author.Login = cleanLine(d.LatestReviews[i].Author.Login)
	}
	for i := range d.StatusCheckRollup {
		d.StatusCheckRollup[i].Name, d.StatusCheckRollup[i].Context = cleanLine(d.StatusCheckRollup[i].Name), cleanLine(d.StatusCheckRollup[i].Context)
	}
	return d
}

func approvePR(org string, pr PR) (string, error) {
	_, err := gh("pr", "review", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--approve")
	return "approved", err
}

func readyPR(org string, pr PR) (string, error) {
	_, err := gh("pr", "ready", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo)
	return "marked ready for review", err
}

// rerunFailed re-runs the failed jobs of the newest run of every workflow on the PR's branch.
func rerunFailed(org string, pr PR) (string, error) {
	out, err := gh("run", "list", "-R", org+"/"+pr.Repo, "--branch", pr.HeadRefName, "--limit", "30",
		"--json", "databaseId,workflowName,conclusion")
	if err != nil {
		return "", err
	}
	var runs []struct {
		ID         int    `json:"databaseId"`
		Workflow   string `json:"workflowName"`
		Conclusion string `json:"conclusion"`
	}
	if err := json.Unmarshal([]byte(out), &runs); err != nil {
		return "", err
	}
	seen := map[string]bool{} // newest run per workflow comes first
	n := 0
	for _, r := range runs {
		if seen[r.Workflow] {
			continue
		}
		seen[r.Workflow] = true
		if r.Conclusion != "failure" && r.Conclusion != "timed_out" {
			continue
		}
		if _, err := gh("run", "rerun", strconv.Itoa(r.ID), "-R", org+"/"+pr.Repo, "--failed"); err != nil {
			return "", err
		}
		n++
	}
	if n == 0 {
		return "no failed runs found", nil
	}
	return fmt.Sprintf("re-running %d workflow(s)", n), nil
}

func openPRInBrowser(org string, pr PR) error {
	_, err := gh("pr", "view", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--web")
	return err
}

func fetchRepos(org string) ([]string, error) {
	out, err := gh("api", "--paginate", fmt.Sprintf("orgs/%s/repos?per_page=100", org),
		"--jq", `.[] | select(.archived | not) | .name`)
	if err != nil {
		return nil, err
	}
	repos := strings.Fields(out)
	sort.Slice(repos, func(i, j int) bool { return strings.ToLower(repos[i]) < strings.ToLower(repos[j]) })
	return repos, nil
}

const queueQuery = `query($owner:String!,$name:String!){repository(owner:$owner,name:$name){` +
	`pullRequests(states:OPEN,first:100){nodes{number isInMergeQueue ` +
	`mergeQueueEntry{position state} autoMergeRequest{enabledAt}}}}}`

// fetchQueueState returns {PR number: label} for PRs in the merge queue or with auto-merge enabled.
// It is cosmetic, so any failure just yields an empty map instead of breaking the PR list.
func fetchQueueState(org, repo string) map[int]string {
	result := map[int]string{}
	out, err := gh("api", "graphql", "-f", "owner="+org, "-f", "name="+repo, "-f", "query="+queueQuery)
	if err != nil {
		return result
	}
	var resp struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []struct {
						Number          int  `json:"number"`
						IsInMergeQueue  bool `json:"isInMergeQueue"`
						MergeQueueEntry *struct {
							Position int `json:"position"`
						} `json:"mergeQueueEntry"`
						AutoMergeRequest *struct{} `json:"autoMergeRequest"`
					} `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(out), &resp) != nil {
		return result
	}
	for _, n := range resp.Data.Repository.PullRequests.Nodes {
		switch {
		case n.IsInMergeQueue && n.MergeQueueEntry != nil:
			result[n.Number] = fmt.Sprintf("IN QUEUE #%d", n.MergeQueueEntry.Position)
		case n.IsInMergeQueue:
			result[n.Number] = "IN QUEUE"
		case n.AutoMergeRequest != nil:
			result[n.Number] = "AUTO-MERGE"
		}
	}
	return result
}

func fetchPRsFor(org, repo string) ([]PR, error) {
	out, err := gh("pr", "list", "-R", org+"/"+repo, "--state", "open", "--limit", "100", "--json",
		"number,title,author,url,headRefName,comments,createdAt,updatedAt,isDraft,mergeable,reviewDecision,statusCheckRollup")
	if err != nil {
		return nil, err
	}
	var prs []PR
	if err := json.Unmarshal([]byte(out), &prs); err != nil {
		return nil, err
	}
	queued := fetchQueueState(org, repo)
	for i := range prs {
		p := &prs[i]
		p.Repo = repo
		p.Queue = queued[p.Number]
		p.Title, p.Author.Login = cleanLine(p.Title), cleanLine(p.Author.Login)
		p.URL, p.HeadRefName = cleanLine(p.URL), cleanLine(p.HeadRefName)
	}
	sort.Slice(prs, func(i, j int) bool { return prs[i].UpdatedAt > prs[j].UpdatedAt })
	return prs, nil
}

// fetchPRs fetches the open PRs of all repos concurrently.
func fetchPRs(org string, repos []string) (map[string][]PR, error) {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
		byRepo   = map[string][]PR{}
		sem      = make(chan struct{}, 8)
	)
	for _, repo := range repos {
		wg.Add(1)
		go func(repo string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			prs, err := fetchPRsFor(org, repo)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", repo, err)
				}
				return
			}
			byRepo[repo] = prs
		}(repo)
	}
	wg.Wait()
	return byRepo, firstErr
}

// classify maps one check to "fail", "pending", "pass" or "none".
func classify(c check) string {
	var bad, wait, ok bool
	if c.Typename == "StatusContext" {
		bad = c.State == "FAILURE" || c.State == "ERROR"
		wait = c.State == "PENDING" || c.State == "EXPECTED"
		ok = c.State == "SUCCESS"
	} else {
		switch c.Conclusion {
		case "FAILURE", "TIMED_OUT", "CANCELLED", "STARTUP_FAILURE", "ACTION_REQUIRED":
			bad = true
		case "SUCCESS", "NEUTRAL", "SKIPPED":
			ok = true
		}
		wait = c.Status != "COMPLETED"
	}
	switch {
	case bad:
		return "fail"
	case wait:
		return "pending"
	case ok:
		return "pass"
	}
	return "none"
}

// checkState summarises checks: "fail" > "pending" > "pass"; "none" if there are no checks.
func checkState(p PR) string {
	state := "none"
	for _, c := range p.StatusCheckRollup {
		switch classify(c) {
		case "fail":
			return "fail"
		case "pending":
			state = "pending"
		case "pass":
			if state == "none" {
				state = "pass"
			}
		}
	}
	return state
}

// enqueue adds the PR to the repo's merge queue (same as "Merge when ready" in the browser).
// It does not require "Allow auto-merge" on the repo.
func enqueue(org string, pr PR) (string, error) {
	id, err := gh("pr", "view", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--json", "id", "--jq", ".id")
	if err != nil {
		return "", err
	}
	out, err := gh("api", "graphql", "-f", "id="+strings.TrimSpace(id), "-f",
		"query=mutation($id: ID!) { enqueuePullRequest(input: {pullRequestId: $id}) { mergeQueueEntry { position } } }",
		"--jq", ".data.enqueuePullRequest.mergeQueueEntry.position")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("added to merge queue (position %s)", strings.TrimSpace(out)), nil
}

// queuePR puts a PR on the queue: auto-merge first, then the merge queue. It never merges directly.
func queuePR(org, method string, pr PR) (string, error) {
	out, err := gh("pr", "merge", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--"+method, "--auto")
	if err == nil {
		if s := strings.TrimSpace(out); s != "" {
			return s, nil
		}
		return "auto-merge enabled", nil
	}
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "auto merge is not allowed") || strings.Contains(low, "clean status") {
		msg, err2 := enqueue(org, pr)
		if err2 != nil {
			return "", fmt.Errorf("could not be queued: %w", err2)
		}
		return msg, nil
	}
	return "", err
}
