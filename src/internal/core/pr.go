// Package core is the middle of the program: the domain types (pull requests, checks, Renovate
// dashboards), the rules that work on them, and the Backend port through which everything else
// reaches the outside world. It imports nothing from the rest of the program, so the user interface
// and the adapters (GitHub, demo) can both depend on it and never on each other.
package core

import "strings"

// Check is one check run or commit status on a PR.
type Check struct {
	Typename   string `json:"__typename"`
	State      string `json:"state"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Name       string `json:"name"`    // check run
	Context    string `json:"context"` // commit status
}

// PR is a pull request as the program shows it. The json tags match `gh pr list --json`.
type PR struct {
	Number         int        `json:"number"`
	Title          string     `json:"title"`
	URL            string     `json:"url"`
	HeadRefName    string     `json:"headRefName"`
	HeadRefOid     string     `json:"headRefOid"`
	BaseRefName    string     `json:"baseRefName"`
	CreatedAt      string     `json:"createdAt"`
	UpdatedAt      string     `json:"updatedAt"`
	IsDraft        bool       `json:"isDraft"`
	Mergeable      string     `json:"mergeable"`
	ReviewDecision string     `json:"reviewDecision"`
	Comments       []struct{} `json:"comments"`
	Author         struct {
		Login string `json:"login"`
	} `json:"author"`
	StatusCheckRollup []Check `json:"statusCheckRollup"`

	Repo  string `json:"-"`
	Queue string `json:"-"` // "IN QUEUE #1", "AUTO-MERGE" or ""
	// MergeNow: the repo has no merge queue for this PR and it is ready, so it is merged directly.
	MergeNow bool `json:"-"`
}

// Stats is the org-wide overview on the start page.
type Stats struct{ Open, Green, Failing, Pending, Queued, Renovate, Dependabot int }

// PRDetail feeds the side panel.
type PRDetail struct {
	Body           string                  `json:"body"`
	Additions      int                     `json:"additions"`
	Deletions      int                     `json:"deletions"`
	ChangedFiles   int                     `json:"changedFiles"`
	HeadRefName    string                  `json:"headRefName"`
	BaseRefName    string                  `json:"baseRefName"`
	Labels         []struct{ Name string } `json:"labels"`
	ReviewRequests []struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	} `json:"reviewRequests"`
	LatestReviews []struct {
		Author struct{ Login string } `json:"author"`
		State  string                 `json:"state"`
	} `json:"latestReviews"`
	StatusCheckRollup []Check `json:"statusCheckRollup"`

	Err string `json:"-"`
}

// Clean removes control characters (terminal escape sequences, bells, ...) from text written by other
// people – PR titles, descriptions, check names – so it can never drive the user's terminal.
// Newlines are kept, tabs become spaces.
func Clean(s string) string {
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

// CleanLine is Clean for single-line text.
func CleanLine(s string) string { return strings.ReplaceAll(Clean(s), "\n", " ") }

// Classify maps one check to "fail", "pending", "pass" or "none".
func Classify(c Check) string {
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

// CheckState summarises the checks of a PR: "fail" > "pending" > "pass"; "none" if there are none.
func CheckState(p PR) string {
	state := "none"
	for _, c := range p.StatusCheckRollup {
		switch Classify(c) {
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
