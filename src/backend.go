package main

// Backend is the port between the user interface and "the outside world" (GitHub). The interface never
// talks to gh or to any data source directly; it only calls these methods. There are two adapters:
// ghBackend (the real thing, below) and demoBackend (demo.go, fake data in memory).
//
// Keeping this boundary clean is what lets the program move to a ports-and-adapters layout later
// (domain types and this interface in the middle, adapters around it) without touching the UI logic.
type Backend interface {
	// Name identifies the adapter: "github" for the real one. Anything else is a stand-in and the UI
	// disables what must never run for real (login, update, uninstall).
	Name() string

	CurrentUser() (string, error) // an error means "not logged in"
	Orgs() ([]string, error)
	Repos(org string) ([]string, error)
	OpenPRs(org string, repos []string) (map[string][]PR, error)
	Stats(org string) (stats, error)
	Detail(org string, pr PR) prDetail

	// Actions that change something. Each returns a short human-readable result.
	Queue(org, method string, pr PR) (string, error)
	Approve(org string, pr PR) (string, error)
	MarkReady(org string, pr PR) (string, error)
	RerunFailed(org string, pr PR) (string, error)
	OpenInBrowser(org string, pr PR) error

	RenovateDashboards(org string, repos []string) []rvRepo
	TickRenovate(org string, items []rvItem) []string // one result line per item
}

// ghBackend is the real adapter: everything goes through the GitHub CLI.
type ghBackend struct{}

var _ Backend = ghBackend{}

func (ghBackend) Name() string                          { return "github" }
func (ghBackend) CurrentUser() (string, error)          { return currentUser() }
func (ghBackend) Orgs() ([]string, error)               { return fetchOrgs() }
func (ghBackend) Repos(org string) ([]string, error)    { return fetchRepos(org) }
func (ghBackend) Stats(org string) (stats, error)       { return fetchStats(org) }
func (ghBackend) Detail(org string, pr PR) prDetail     { return fetchDetail(org, pr) }
func (ghBackend) OpenInBrowser(org string, pr PR) error { return openPRInBrowser(org, pr) }
func (ghBackend) OpenPRs(org string, repos []string) (map[string][]PR, error) {
	return fetchPRs(org, repos)
}
func (ghBackend) Queue(org, method string, pr PR) (string, error) { return queuePR(org, method, pr) }
func (ghBackend) Approve(org string, pr PR) (string, error)       { return approvePR(org, pr) }
func (ghBackend) MarkReady(org string, pr PR) (string, error)     { return readyPR(org, pr) }
func (ghBackend) RerunFailed(org string, pr PR) (string, error)   { return rerunFailed(org, pr) }
func (ghBackend) RenovateDashboards(org string, repos []string) []rvRepo {
	return fetchRenovate(org, repos)
}
func (ghBackend) TickRenovate(org string, items []rvItem) []string {
	return triggerRenovate(org, items)
}
