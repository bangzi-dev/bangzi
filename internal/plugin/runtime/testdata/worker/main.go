// Command worker is the plugin worker binary used by the runtime tests; it
// mirrors the `bangzi plugin-worker` subcommand.
package main

import (
	"fmt"
	"os"

	"github.com/bangzi-dev/bangzi/internal/plugin/worker"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "plugin-worker" {
		fmt.Fprintln(os.Stderr, "usage: worker plugin-worker")
		os.Exit(2)
	}
	if err := worker.Run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "plugin worker:", err)
		os.Exit(1)
	}
}
