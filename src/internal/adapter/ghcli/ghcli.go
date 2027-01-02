// Package ghcli is the real adapter behind the core.Backend port: everything goes through the GitHub
// CLI (`gh`). It never sees the user's token; `gh` owns the login.
package ghcli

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

	"prq/internal/core"
)

// Backend talks to GitHub through the gh CLI.
type Backend struct{}

var _ core.Backend = Backend{}

// Name implements core.Backend.
func (Backend) Name() string { return core.GitHubName }

// Run runs `gh` with the given arguments and returns its standard output. Other parts of the program
// that need gh (self-update) use it too, so there is one place that starts the program.
func Run(args ...string) (string, error) { return RunIn("", args...) }

// RunIn runs gh with the given text on stdin.
func RunIn(stdin string, args ...string) (string, error) {
	// #nosec G204 -- the program is always "gh"; no shell is involved, so arguments (org and repo
	// names, PR numbers) are passed as plain values and cannot be interpreted as commands.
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
		return "", errors.New(core.CleanLine(msg))
	}
	return stdout.String(), nil
}

// CurrentUser returns the login of the authenticated user; an error means not logged in.
func (Backend) CurrentUser() (string, error) {
	out, err := Run("api", "user", "--jq", ".login")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

var (
	selfOnce  sync.Once
	selfLogin string
)

// isSelf reports whether the account is the logged-in user's personal account (not an organisation).
func (b Backend) isSelf(account string) bool {
	selfOnce.Do(func() { selfLogin, _ = b.CurrentUser() })
	return selfLogin != "" && strings.EqualFold(selfLogin, account)
}

// ownerQualifier is the search qualifier for an account: user: for the personal account, org: otherwise.
func (b Backend) ownerQualifier(account string) string {
	if b.isSelf(account) {
		return "user:" + account
	}
	return "org:" + account
}

// Orgs lists the accounts to pick from: the organisations the user belongs to, then the personal
// account last (so the default stays the first organisation).
func (b Backend) Orgs() ([]string, error) {
	out, err := Run("api", "user/orgs", "--jq", ".[].login")
	if err != nil {
		return nil, err
	}
	accounts := strings.Fields(out)
	if me, err := b.CurrentUser(); err == nil && me != "" {
		accounts = append(accounts, me)
	}
	return accounts, nil
}

// Repos lists the non-archived repos of an organisation or the personal account, sorted by name.
func (b Backend) Repos(org string) ([]string, error) {
	path := fmt.Sprintf("orgs/%s/repos?per_page=100", org)
	if b.isSelf(org) {
		path = "user/repos?per_page=100&affiliation=owner" // includes private repos, unlike users/<login>/repos
	}
	out, err := Run("api", "--paginate", path,
		"--jq", `.[] | select(.archived | not) | .name`)
	if err != nil {
		return nil, err
	}
	repos := strings.Fields(out)
	sort.Slice(repos, func(i, j int) bool { return strings.ToLower(repos[i]) < strings.ToLower(repos[j]) })
	return repos, nil
}

const statsQuery = `query($q0:String!,$q1:String!,$q2:String!,$q3:String!,$q4:String!,$q5:String!,$q6:String!){` +
	`a:search(query:$q0,type:ISSUE,first:1){issueCount} b:search(query:$q1,type:ISSUE,first:1){issueCount} ` +
	`c:search(query:$q2,type:ISSUE,first:1){issueCount} d:search(query:$q3,type:ISSUE,first:1){issueCount} ` +
	`e:search(query:$q4,type:ISSUE,first:1){issueCount} f:search(query:$q5,type:ISSUE,first:1){issueCount} ` +
	`g:search(query:$q6,type:ISSUE,first:1){issueCount}}`

// Stats counts the org's open PRs by state.
func (b Backend) Stats(org string) (core.Stats, error) {
	base := b.ownerQualifier(org) + " is:pr is:open archived:false"
	out, err := Run("api", "graphql", "-f", "query="+statsQuery,
		"-f", "q0="+base, "-f", "q1="+base+" status:success", "-f", "q2="+base+" status:failure",
		"-f", "q3="+base+" status:pending", "-f", "q4="+base+" is:queued", "-f", "q5="+base+" author:app/renovate",
		"-f", "q6="+base+" author:app/dependabot")
	if err != nil {
		return core.Stats{}, err
	}
	var resp struct {
		Data map[string]struct {
			IssueCount int `json:"issueCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return core.Stats{}, err
	}
	n := func(k string) int { return resp.Data[k].IssueCount }
	return core.Stats{Open: n("a"), Green: n("b"), Failing: n("c"), Pending: n("d"), Queued: n("e"), Renovate: n("f"), Dependabot: n("g")}, nil
}

// Detail fetches what the side panel shows; text from other people is cleaned of control codes.
func (Backend) Detail(org string, pr core.PR) core.PRDetail {
	out, err := Run("pr", "view", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--json",
		"body,additions,deletions,changedFiles,headRefName,baseRefName,labels,reviewRequests,latestReviews,statusCheckRollup")
	var d core.PRDetail
	if err != nil {
		d.Err = err.Error()
	} else if err := json.Unmarshal([]byte(out), &d); err != nil {
		d.Err = err.Error()
	}
	d.Body = core.Clean(d.Body)
	d.HeadRefName, d.BaseRefName = core.CleanLine(d.HeadRefName), core.CleanLine(d.BaseRefName)
	for i := range d.Labels {
		d.Labels[i].Name = core.CleanLine(d.Labels[i].Name)
	}
	for i := range d.ReviewRequests {
		d.ReviewRequests[i].Login, d.ReviewRequests[i].Name = core.CleanLine(d.ReviewRequests[i].Login), core.CleanLine(d.ReviewRequests[i].Name)
	}
	for i := range d.LatestReviews {
		d.LatestReviews[i].Author.Login = core.CleanLine(d.LatestReviews[i].Author.Login)
	}
	for i := range d.StatusCheckRollup {
		d.StatusCheckRollup[i].Name, d.StatusCheckRollup[i].Context = core.CleanLine(d.StatusCheckRollup[i].Name), core.CleanLine(d.StatusCheckRollup[i].Context)
	}
	return d
}

// Approve approves the PR.
func (Backend) Approve(org string, pr core.PR) (string, error) {
	_, err := Run("pr", "review", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--approve")
	return "approved", err
}

// MarkReady takes a draft PR out of draft.
func (Backend) MarkReady(org string, pr core.PR) (string, error) {
	_, err := Run("pr", "ready", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo)
	return "marked ready for review", err
}

// RerunFailed re-runs the failed jobs of the newest run of every workflow on the PR's branch.
func (Backend) RerunFailed(org string, pr core.PR) (string, error) {
	out, err := Run("run", "list", "-R", org+"/"+pr.Repo, "--branch", pr.HeadRefName, "--limit", "30",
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
		if _, err := Run("run", "rerun", strconv.Itoa(r.ID), "-R", org+"/"+pr.Repo, "--failed"); err != nil {
			return "", err
		}
		n++
	}
	if n == 0 {
		return "no failed runs found", nil
	}
	return fmt.Sprintf("re-running %d workflow(s)", n), nil
}

// OpenInBrowser opens the PR in the browser; an error means there is none on this machine.
func (Backend) OpenInBrowser(org string, pr core.PR) error {
	_, err := Run("pr", "view", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--web")
	return err
}

// Config files that show a repo uses Dependabot or Renovate.
var (
	dependabotFiles = []string{".github/dependabot.yml", ".github/dependabot.yaml"}
	renovateFiles   = []string{"renovate.json", "renovate.json5", ".github/renovate.json", ".github/renovate.json5",
		".renovaterc", ".renovaterc.json", ".renovaterc.json5"}
)

type queueState struct {
	label    string // "IN QUEUE #1", "AUTO-MERGE" or ""
	mergeNow bool   // see core.PR.MergeNow
}

// repoQuery asks for the queue state of the open PRs, the merge queue and the config files in one go.
func repoQuery() string {
	var b strings.Builder
	b.WriteString(`query($owner:String!,$name:String!){repository(owner:$owner,name:$name){mergeQueue{id} ` +
		`pullRequests(states:OPEN,first:100){nodes{number isInMergeQueue isMergeQueueEnabled mergeStateStatus ` +
		`mergeQueueEntry{position state} autoMergeRequest{enabledAt}}}`)
	for i, f := range dependabotFiles {
		fmt.Fprintf(&b, ` d%d:object(expression:"HEAD:%s"){oid}`, i, f)
	}
	for i, f := range renovateFiles {
		fmt.Fprintf(&b, ` r%d:object(expression:"HEAD:%s"){oid}`, i, f)
	}
	b.WriteString(`}}`)
	return b.String()
}

// fetchRepoState returns the merge state per PR number and what the repo uses. Any failure just yields
// nothing instead of breaking the PR list; no PR is then offered for a direct merge.
func fetchRepoState(org, repo string) (map[int]queueState, core.Tools) {
	out, err := Run("api", "graphql", "-f", "owner="+org, "-f", "name="+repo, "-f", "query="+repoQuery())
	if err != nil {
		return map[int]queueState{}, core.Tools{}
	}
	return parseRepoState([]byte(out))
}

// parseRepoState reads the answer to repoQuery.
func parseRepoState(data []byte) (map[int]queueState, core.Tools) {
	result := map[int]queueState{}
	var tools core.Tools
	var resp struct {
		Data struct {
			Repository map[string]json.RawMessage `json:"repository"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &resp) != nil {
		return result, tools
	}
	fields := resp.Data.Repository
	has := func(key string) bool { v, ok := fields[key]; return ok && string(v) != "null" }
	tools.MergeQueue = has("mergeQueue")
	for i := range dependabotFiles {
		tools.Dependabot = tools.Dependabot || has(fmt.Sprintf("d%d", i))
	}
	for i := range renovateFiles {
		tools.Renovate = tools.Renovate || has(fmt.Sprintf("r%d", i))
	}
	var pulls struct {
		Nodes []struct {
			Number              int    `json:"number"`
			IsInMergeQueue      bool   `json:"isInMergeQueue"`
			IsMergeQueueEnabled bool   `json:"isMergeQueueEnabled"`
			MergeStateStatus    string `json:"mergeStateStatus"`
			MergeQueueEntry     *struct {
				Position int `json:"position"`
			} `json:"mergeQueueEntry"`
			AutoMergeRequest *struct{} `json:"autoMergeRequest"`
		} `json:"nodes"`
	}
	if json.Unmarshal(fields["pullRequests"], &pulls) != nil {
		return result, tools
	}
	for _, n := range pulls.Nodes {
		var s queueState
		// a merge queue on another branch than the default one also counts
		tools.MergeQueue = tools.MergeQueue || n.IsMergeQueueEnabled
		switch {
		case n.IsInMergeQueue && n.MergeQueueEntry != nil:
			s.label = fmt.Sprintf("IN QUEUE #%d", n.MergeQueueEntry.Position)
		case n.IsInMergeQueue:
			s.label = "IN QUEUE"
		case n.AutoMergeRequest != nil:
			s.label = "AUTO-MERGE"
		default: // CLEAN and HAS_HOOKS: every requirement is met and every check is green
			s.mergeNow = !n.IsMergeQueueEnabled && (n.MergeStateStatus == "CLEAN" || n.MergeStateStatus == "HAS_HOOKS")
		}
		result[n.Number] = s
	}
	return result, tools
}

func fetchPRsFor(org, repo string) ([]core.PR, core.Tools, error) {
	out, err := Run("pr", "list", "-R", org+"/"+repo, "--state", "open", "--limit", "100", "--json",
		"number,title,author,url,headRefName,headRefOid,baseRefName,comments,createdAt,updatedAt,isDraft,mergeable,reviewDecision,statusCheckRollup")
	if err != nil {
		return nil, core.Tools{}, err
	}
	var prs []core.PR
	if err := json.Unmarshal([]byte(out), &prs); err != nil {
		return nil, core.Tools{}, err
	}
	queued, tools := fetchRepoState(org, repo)
	for i := range prs {
		p := &prs[i]
		p.Repo = repo
		p.Queue, p.MergeNow = queued[p.Number].label, queued[p.Number].mergeNow
		p.BaseRefName = core.CleanLine(p.BaseRefName)
		p.Title, p.Author.Login = core.CleanLine(p.Title), core.CleanLine(p.Author.Login)
		p.URL, p.HeadRefName = core.CleanLine(p.URL), core.CleanLine(p.HeadRefName)
	}
	sort.Slice(prs, func(i, j int) bool { return prs[i].UpdatedAt > prs[j].UpdatedAt })
	return prs, tools, nil
}

// RebaseDependabot asks Dependabot to rebase the PR; it reacts to the comment on its own time.
func (Backend) RebaseDependabot(org string, pr core.PR) (string, error) {
	_, err := Run("pr", "comment", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--body", "@dependabot rebase")
	return "asked Dependabot to rebase", err
}

// OpenPRs fetches the open PRs of all repos concurrently.
func (Backend) OpenPRs(org string, repos []string) (map[string][]core.PR, core.Tools, error) {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
		byRepo   = map[string][]core.PR{}
		tools    core.Tools
		sem      = make(chan struct{}, 8)
	)
	for _, repo := range repos {
		wg.Add(1)
		go func(repo string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			prs, t, err := fetchPRsFor(org, repo)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", repo, err)
				}
				return
			}
			byRepo[repo] = prs
			tools = tools.Merge(t)
		}(repo)
	}
	wg.Wait()
	return byRepo, tools, firstErr
}

// enqueue adds the PR to the repo's merge queue (same as "Merge when ready" in the browser).
// It does not require "Allow auto-merge" on the repo.
func enqueue(org string, pr core.PR) (string, error) {
	id, err := Run("pr", "view", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--json", "id", "--jq", ".id")
	if err != nil {
		return "", err
	}
	out, err := Run("api", "graphql", "-f", "id="+strings.TrimSpace(id), "-f",
		"query=mutation($id: ID!) { enqueuePullRequest(input: {pullRequestId: $id}) { mergeQueueEntry { position } } }",
		"--jq", ".data.enqueuePullRequest.mergeQueueEntry.position")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("added to merge queue (position %s)", strings.TrimSpace(out)), nil
}

// Merge merges the PR at once, but only if its head is still the commit that was shown to the user.
func (Backend) Merge(org, method string, pr core.PR, admin bool) (string, error) {
	args := []string{"pr", "merge", strconv.Itoa(pr.Number), "-R", org + "/" + pr.Repo, "--" + method,
		"--match-head-commit", pr.HeadRefOid}
	msg := "merged"
	if admin {
		args = append(args, "--admin")
		msg = "merged with admin bypass"
	}
	if _, err := Run(args...); err != nil {
		return "", err
	}
	return msg, nil
}

// Queue puts a PR on the queue: auto-merge first, then the merge queue. It never merges directly.
func (Backend) Queue(org, method string, pr core.PR) (string, error) {
	out, err := Run("pr", "merge", strconv.Itoa(pr.Number), "-R", org+"/"+pr.Repo, "--"+method, "--auto")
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
