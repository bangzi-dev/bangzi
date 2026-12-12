// Command bangzi-worker is the plugin worker subprocess. The host spawns
// it next to the server (or probe) executable and speaks the IPC protocol
// over stdin and stdout, so nothing else may ever write to stdout here.
//
// It is built as its own small binary — goja and the worker harness only,
// no server, database or embedded UI — because every running plugin keeps
// one of these processes resident, and the full host binary's startup
// footprint (package init, text pages) would be paid per plugin.
package main

import (
	"fmt"
	"os"

	"github.com/bangzi-dev/bangzi/internal/plugin/worker"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "plugin-worker" {
		fmt.Fprintln(os.Stderr, "usage: bangzi-worker plugin-worker")
		os.Exit(2)
	}
	if err := worker.Run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "bangzi-worker:", err)
		os.Exit(1)
	}
}
