package core

// Backend is the port between the user interface and "the outside world" (GitHub). The interface never
// talks to gh or to any data source directly; it only calls these methods. There are two adapters:
// adapter/ghcli (the real thing) and adapter/demo (fake data in memory). Both depend on this package
// and nothing else of the program; nothing in core depends on them.
type Backend interface {
	// Name identifies the adapter: "github" for the real one. Anything else is a stand-in and the UI
	// disables what must never run for real (login, update, uninstall).
	Name() string

	CurrentUser() (string, error) // an error means "not logged in"
	Orgs() ([]string, error)
	Repos(org string) ([]string, error)
	// OpenPRs also reports what the repos use (config files, merge queue); see Tools.WithPRs.
	OpenPRs(org string, repos []string) (map[string][]PR, Tools, error)
	Stats(org string) (Stats, error)
	Detail(org string, pr PR) PRDetail

	// Actions that change something. Each returns a short human-readable result.
	Queue(org, method string, pr PR) (string, error)
	// Merge merges at once. admin skips branch protection and merge queues (needs admin rights).
	Merge(org, method string, pr PR, admin bool) (string, error)
	Approve(org string, pr PR) (string, error)
	MarkReady(org string, pr PR) (string, error)
	RerunFailed(org string, pr PR) (string, error)
	OpenInBrowser(org string, pr PR) error
	RebaseDependabot(org string, pr PR) (string, error)

	RenovateDashboards(org string, repos []string) []RenovateRepo
	TickRenovate(org string, items []RenovateItem) []string // one result line per item
}

// GitHubName is what Backend.Name returns for the real adapter.
const GitHubName = "github"
