package worker

import (
	"fmt"
	"os"
)

// inheritedEnv is the short list of host variables a worker may keep. The worker
// runs the same executable as the same user, so anything it inherits is within
// reach of plugin code that escapes the engine: the host's signing keys, database
// credentials and proxy URLs all arrive as environment variables, and none of them
// belong in a plugin sandbox.
//
// TZ is here because a plugin's dates render in the local zone; the worker does no
// I/O of its own, so it needs nothing else.
var inheritedEnv = []string{"TZ"}

// Env returns the environment to start a plugin worker with.
func Env(memoryMB int) []string {
	env := make([]string, 0, len(inheritedEnv)+1)
	env = append(env, fmt.Sprintf("%s=%d", MemoryLimitEnv, memoryMB))
	for _, name := range inheritedEnv {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}
