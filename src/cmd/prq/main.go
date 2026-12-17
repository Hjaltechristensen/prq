// Command prq queues PRs, approves them and triggers Renovate across a GitHub org.
//
// This is the composition root: it reads the command line, picks the adapter (GitHub or demo) and hands
// everything to the user interface. It is the only place that knows about all the parts.
package main

import (
	"fmt"
	"os"
	"strings"

	"prq/internal/adapter/demo"
	"prq/internal/adapter/ghcli"
	"prq/internal/core"
	"prq/internal/selfmanage"
	"prq/internal/ui"
)

// version is set at release time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

const usage = `usage: prq [--readonly] [--demo] [org]
       prq update               update to the newest version
       prq uninstall [--yes]    remove prq from this computer
       prq --version

Queue PRs, approve, and trigger Renovate across a GitHub org. Needs the gh CLI.
--readonly (or PRQ_READONLY=1) turns off every action that changes something on GitHub.
--demo runs with made-up organisations and PRs: no GitHub, no login, nothing is changed anywhere.
Press ? inside the program for all keys.`

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func main() {
	cfg := ui.Config{Version: version, ReadOnly: os.Getenv("PRQ_READONLY") != ""}
	var be core.Backend = ghcli.Backend{}
	args := os.Args[1:]
	for i, a := range args {
		switch a {
		case "-v", "--version", "version":
			fmt.Println("prq", version)
			return
		case "-h", "--help", "help":
			fmt.Println(usage)
			return
		case "--readonly", "-r":
			cfg.ReadOnly = true
		case "--demo":
			be = demo.New()
		case "update":
			tag, err := selfmanage.LatestVersion()
			switch {
			case err != nil:
				fail(err)
			case !selfmanage.IsNewer(tag, version):
				fmt.Println("prq", version, "is up to date")
			default:
				if err := selfmanage.SelfUpdate(tag); err != nil {
					fail(err)
				}
				fmt.Println("Updated", version, "->", tag)
			}
			return
		case "uninstall":
			if err := selfmanage.UninstallCLI(args[i+1:]); err != nil {
				fail(err)
			}
			return
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintln(os.Stderr, "unknown option:", a)
				fmt.Fprintln(os.Stderr, usage)
				os.Exit(2)
			}
			cfg.Org = a
		}
	}
	cfg.Backend = be

	farewell, err := ui.Run(cfg)
	if err != nil {
		fail(err)
	}
	if farewell != "" { // printed after the screen is restored
		fmt.Println(farewell)
	}
}
