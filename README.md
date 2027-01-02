# prq (Go + Bubble Tea)

A terminal UI for working through pull requests across the repos of a GitHub org: queue them for
merge, approve, re-run failed checks, and make Renovate create the PRs it is holding back.
Requires [`gh`](https://cli.github.com/) (you can log in from inside the program).

## Install

You only need the [GitHub CLI](https://cli.github.com/) (`gh auth login`). The program is a single
file with everything built in, so no Go and no other dependencies are needed.

**Linux and macOS** (finds your system itself, checks the checksum, installs to `~/.local/bin`):

    curl -fsSL https://raw.githubusercontent.com/Hjaltechristensen/prq/main/install.sh | sh

**Windows** (PowerShell):

    irm https://raw.githubusercontent.com/Hjaltechristensen/prq/main/install.ps1 | iex

**WSL and Git Bash on Windows:** use the same `curl … | sh` line as for Linux. WSL installs the Linux
version, Git Bash installs `prq.exe` into `~/bin`.

Then run `prq`. Prefer to read a script before running it? Download `install.sh` / `install.ps1`
from this repository, read it, and run it yourself. You can also download a file by hand from the
[latest release](../../releases/latest) (`prq_<os>_<arch>`, with `checksums.txt` to verify it).

### Updating

When a new version is out, prq tells you with a message and a badge in the bottom bar; press **U**
to update. It checks when it starts and then once an hour. `prq update` does the same from the command
line, and running the install script again works too. Set `PRQ_NO_UPDATE_CHECK=1` to switch the check
off. The running version is always shown in the bottom bar, and `prq --version` prints it.

### Privacy and safety

See [SECURITY.md](SECURITY.md) for the details, including how to verify a download.

- prq never reads or stores your GitHub token. It only runs `gh`, which owns the login, and it can
  never do more than your own `gh` login is allowed to do.
- Downloads (installers and self-update) are checked against the release's `checksums.txt`, and the
  files carry signed build provenance. The installers and `prq update` verify the provenance
  automatically when your `gh` is logged in and recent enough (2.49 or newer), and refuse to install
  if it does not match; with an older `gh` they say that only the checksum was checked. You can also
  check a downloaded file yourself: `gh attestation verify <file> -R Hjaltechristensen/prq` (it prints
  nothing outside a terminal, so check the exit code there). Releases before v0.2.1 have no provenance.
- Text written by other people (PR titles, descriptions, check names) is stripped of terminal
  control codes before it is shown.
- A PR is only merged directly when its repo has no merge queue for it and it is ready, and the
  confirmation says **MERGE** and names the target branch. `A` turns on admin bypass, which merges past
  branch protection and merge queues (needs admin rights); the bottom bar shows ADMIN BYPASS while it
  is on, and it is always off when prq starts.
- Every change (queue, merge, approve, ready, re-run, Renovate, update) asks for confirmation first.
  `prq --readonly` (or the environment variable `PRQ_READONLY=1`) switches all changes off, for
  browsing only; the bottom bar then shows READ-ONLY.

## Try it without GitHub

`prq --demo` runs with made-up organisations, repositories, PRs and Renovate dashboards. It never
starts `gh`, needs no login and contacts nothing, so it is safe for trying things out and for
screenshots. Actions work on the fake data (an approved or queued PR shows up as such), and the
bottom bar shows DEMO. Login, update and uninstall are switched off in demo mode.

## Uninstall

Run `prq uninstall` (add `--yes` to skip the question), or choose **Uninstall prq** on the start page.
It removes only prq's own program file (on Windows also its entry in your PATH) and nothing else: not
`gh`, not your GitHub login. prq keeps no settings or data, so there is nothing more to clean up.

## Build from source

    ./build.sh          # build ./prq
    ./prq [org]         # run (org defaults to your first org; switch on the start page)

On a machine without the bundled toolchain, `build.sh` uses the `go` on your PATH. Any Go 1.21+ works:
`go.mod` asks for Go 1.27.5, which Go downloads automatically on the first build (together with the
dependencies).

## Pages

Move between pages with **Tab** / **Shift+Tab**, inside a page with **↑/↓**. Press **?** for all keys.

| Page          | What it does |
|---------------|--------------|
| Start         | Login/logout through `gh`, org picker, overview cards (open, passing, failing, pending, queued, Renovate and Dependabot PRs). |
| Repositories  | Select the repos to work on. |
| Pull requests | Open PRs of the selected repos with check status, age and comments. Queue (or merge a ready PR in a repo without a merge queue), approve, mark ready, re-run failed checks. `/` filters, `f` shows passing only, `t` sorts, `d` opens a detail panel. `S` sweeps: it approves and queues every Renovate and Dependabot PR in the selected repos that has green checks, is not a draft, has no conflict, no requested changes and is not queued yet (the confirmation lists them all first). Refreshes itself every 30 seconds. |
| Renovate      | Reads each repo's *Dependency Dashboard* issue and lists updates Renovate is holding back (rate-limited, pending approval, scheduled, blocked), plus a *rebase* box for each open Renovate PR. Enter ticks the selected boxes: Renovate then creates the PRs or rebases them on its next run. |
| Queue         | PRs that are in a merge queue or have auto-merge enabled. Only shown when a selected repo has a merge queue or such a PR. |
| Dependabot    | Open Dependabot PRs of the selected repos. Enter asks Dependabot to rebase the selected ones, `S` sweeps. Only shown when a selected repo uses Dependabot (config file or open PR); the Renovate tab follows the same rule. |

Every change (queue, merge, approve, ready, re-run, Renovate) asks for confirmation first, defaulting to *No*.
`T` cycles colour themes; `o` opens a PR in the browser, or copies its URL when there is none (`y` copies directly).

The terminal tab title shows the org or repo you are working on. On the Pull requests and Queue pages it
starts with the check status: `✗2 ●1` (two failing, one running) or `✓` (all passing). It counts the
selected PRs, or every PR in the selected repos when none are selected. Some terminals ignore titles set
by programs: in VS Code set `terminal.integrated.tabs.title` to `${sequence}`, and in tmux use
`set -g set-titles on`.

## Layout

    src/         the program (Go module `prq`), laid out as ports and adapters:
      cmd/prq/             composition root: command line, picks the adapter, starts the UI
      internal/core/       the middle: domain types, rules (checks, Renovate dashboard, sweep) and the
                           `Backend` port. Imports nothing else from the program.
      internal/adapter/ghcli/   Backend implementation on the GitHub CLI
      internal/adapter/demo/    Backend implementation with fake data (`--demo`)
      internal/ui/         terminal interface (Bubble Tea); only knows the `Backend` port
      internal/selfmanage/ update and uninstall of prq itself
    env.sh       points Go at toolchain/ and home/ (only used when toolchain/ exists)
    toolchain/   optional self-contained Go toolchain (not in git)
    home/        Go caches for that toolchain (not in git)
    prq          the built binary (not in git)

## Removing a source checkout

Built in a self-contained checkout (the Raspberry Pi setup): `prq uninstall` removes the built
program, and nothing is installed outside that directory, so deleting the directory removes everything.
