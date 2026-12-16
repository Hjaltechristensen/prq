# prtui (Go + Bubble Tea)

A terminal UI for working through pull requests across the repos of a GitHub org: queue them for
merge, approve, re-run failed checks, and make Renovate create the PRs it is holding back.
Requires [`gh`](https://cli.github.com/) (you can log in from inside the program).

    ./build.sh          # build ./prtui
    ./prtui [org]       # run (org defaults to your first org; switch on the start page)

On a machine without the bundled toolchain, `build.sh` uses the `go` on your PATH. Any Go 1.21+ works:
`go.mod` asks for Go 1.27.5, which Go downloads automatically on the first build (together with the
dependencies).

## Pages

Move between pages with **Tab** / **Shift+Tab**, inside a page with **↑/↓**. Press **?** for all keys.

| Page          | What it does |
|---------------|--------------|
| Start         | Login/logout through `gh`, org picker, overview cards (open, passing, failing, pending, queued, Renovate). |
| Repositories  | Select the repos to work on. |
| Pull requests | Open PRs of the selected repos with check status, age and comments. Queue, approve, mark ready, re-run failed checks. `/` filters, `f` shows passing only, `t` sorts, `d` opens a detail panel. Refreshes itself every 30 seconds. |
| Renovate      | Reads each repo's *Dependency Dashboard* issue and lists updates Renovate is holding back (rate-limited, pending approval, scheduled, blocked). Enter ticks their boxes so Renovate creates the PRs. |
| Queue         | PRs that are in a merge queue or have auto-merge enabled. |

Every change (queue, approve, ready, re-run, Renovate) asks for confirmation first, defaulting to *No*.
`T` cycles colour themes; `o` opens a PR in the browser, or copies its URL when there is none (`y` copies directly).

## Layout

    src/         the program
    env.sh       points Go at toolchain/ and home/ (only used when toolchain/ exists)
    toolchain/   optional self-contained Go toolchain (not in git)
    home/        Go caches for that toolchain (not in git)
    prtui        the built binary (not in git)

## Uninstall (Pi setup)

Nothing is installed outside this directory:

    rm -rf ~/prtui-go
