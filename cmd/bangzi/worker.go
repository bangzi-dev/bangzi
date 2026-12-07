package main

import (
	"fmt"
	"os"

	"github.com/bangzi-dev/bangzi/internal/plugin/worker"
)

// runPluginWorker is the entry point of the plugin worker subprocess. The host
// spawns this command and speaks the IPC protocol over stdin and stdout, so
// nothing else may ever write to stdout here.
func runPluginWorker() error {
	if err := worker.Run(os.Stdin, os.Stdout); err != nil {
		return fmt.Errorf("worker stopped: %w", err)
	}
	return nil
}
