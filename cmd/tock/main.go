// Command tock is a terminal cockpit for Hackatime.
package main

import (
	"os"

	"github.com/fbisingh/tock/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
