// Command procare-cli is an agent-friendly CLI for ProCare Connect parent accounts.
package main

import (
	"fmt"
	"os"

	"github.com/stozo04/procare-cli/internal/cli"
	"github.com/stozo04/procare-cli/internal/version"
)

// Stamped by GoReleaser via -ldflags.
var (
	versionString = "dev"
	commit        = "none"
	date          = "unknown"
)

func main() {
	version.Version = versionString
	version.Commit = commit
	version.Date = date

	cmd := cli.NewRootCmd()
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(cli.ExitCode(err))
	}
}
