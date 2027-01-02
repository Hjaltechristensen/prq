package core

import "strings"

// Tools says what the selected repos use. The interface only shows the Queue, Dependabot and Renovate
// pages when there can be something on them.
type Tools struct{ Renovate, Dependabot, MergeQueue bool }

// Merge combines what two repos use.
func (t Tools) Merge(o Tools) Tools {
	return Tools{t.Renovate || o.Renovate, t.Dependabot || o.Dependabot, t.MergeQueue || o.MergeQueue}
}

// WithPRs adds what the open PRs themselves reveal, for setups without a config file in the repo.
func (t Tools) WithPRs(byRepo map[string][]PR) Tools {
	for _, prs := range byRepo {
		for _, p := range prs {
			t.Renovate = t.Renovate || IsRenovate(p.Author.Login)
			t.Dependabot = t.Dependabot || IsDependabot(p.Author.Login)
		}
	}
	return t
}

// IsDependabot reports whether a PR author is the Dependabot app.
func IsDependabot(login string) bool {
	return strings.Contains(strings.ToLower(login), "dependabot")
}
