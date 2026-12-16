# Security

prq works with your GitHub account (approving, queueing, editing issues), and it can update itself.
It is therefore built so that nobody but the owner can change what users download and run.

## Reporting a vulnerability

Please **do not open a public issue**. Use *Security → Report a vulnerability* on the GitHub
repository (private vulnerability reporting). You will get an answer as soon as possible.

## What prq can and cannot do

- prq has **no credentials of its own**. It runs the GitHub CLI (`gh`) and acts as whoever is logged
  in there, with exactly the permissions that person has. It can never do more than you could do in
  the browser, and it never reads or stores your token.
- Every change asks for confirmation, defaulting to *No*. `prq --readonly` (or `PRQ_READONLY=1`)
  switches all changes off.
- `prq uninstall` removes only prq's own file, and refuses to remove anything not named `prq`.
- It makes no network connections itself; everything goes through `gh`.
- Text written by other people (PR titles, descriptions, check names) has terminal control codes
  stripped before it is shown.

## How releases are protected

- Releases are built only by the release workflow, from a version tag, on GitHub's servers.
- The workflow first runs every check: `go vet`, tests with the race detector, `staticcheck`,
  `govulncheck` (known vulnerabilities), `gosec` (security mistakes), `go mod verify`, `shellcheck`.
  CodeQL analyses the code on every change and weekly.
- All GitHub Actions are pinned to full commit hashes; dependencies are updated through Dependabot
  pull requests that must pass the same checks.
- Every release file has a SHA-256 checksum in `checksums.txt` and signed build provenance.
- The installers and the built-in updater verify the checksum before installing anything.

### Verify a download yourself

    gh attestation verify prq_linux_amd64.tar.gz -R Hjaltechristensen/prq

This proves the file was built by this repository's release workflow and not by anyone else.

## Repository settings (maintainer checklist)

These are what stop others from pushing harmful code that would then reach users through the
installer or auto-update. They are set once the repository is public:

1. **Ruleset for `main`:** pull request required, 1 approval, review from Code Owners required,
   status checks `go` and `scripts` must pass, no force pushes, no deletion, no bypass.
2. **Ruleset for tags `v*`:** only the owner can create, update or delete them (the release
   workflow runs on tag push); tags cannot be moved or deleted.
3. **Actions:** default workflow permissions read-only; require approval for workflows from
   outside collaborators; allow only GitHub-owned actions and the ones pinned in the workflows.
4. **Secret scanning and push protection** on; **Dependabot alerts and updates** on;
   **private vulnerability reporting** on.
5. **Two-factor authentication** on every account with write access.
6. **Immutable releases** on, so published assets cannot be replaced afterwards.
7. Nobody but the owner has write access. Contributions arrive as pull requests from forks.
