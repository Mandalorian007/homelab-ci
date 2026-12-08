// Command hl is the homelab-ci CLI and device agent.
package main

import (
	"os"

	"github.com/Mandalorian007/homelab-ci/cli/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
