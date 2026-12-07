package main

import "fmt"

// runPluginWorker is the entry point of the plugin worker subprocess. The
// host spawns this command and speaks the IPC protocol over stdin/stdout.
func runPluginWorker() error {
	return fmt.Errorf("plugin worker is not wired into this build")
}
