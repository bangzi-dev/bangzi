// Package worker runs inside the `bangzi plugin-worker` subprocess and forwards every privileged operation to the host.
package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/dop251/goja"

	"github.com/bangzi-dev/bangzi/internal/plugin/ipc"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/textutil"
)

const (
	// MaxEntryBytes bounds the plugin source read at load time.
	MaxEntryBytes = 4 << 20
	// MaxErrorMessageBytes keeps a hostile stack trace from bloating the protocol.
	MaxErrorMessageBytes = 8 << 10
)

// fnArgOrder fixes the positional order of the well-known functions, which a JSON object cannot carry.
var fnArgOrder = map[string][]string{
	"notify": {"event", "config"},
	"test":   {"config"},
	"check":  {"ctx"},
}

type worker struct {
	conn  *ipc.Conn
	guard *memoryGuard

	mu     sync.Mutex
	vm     *goja.Runtime
	prg    *goja.Program
	man    manifest.Manifest
	nextID uint64
}

// Run serves the worker protocol until stdin closes or the host asks to shut down.
func Run(stdin io.Reader, stdout io.Writer) error {
	w := &worker{conn: ipc.NewConn(stdin, stdout), guard: startMemoryGuard()}
	defer w.guard.stop()

	for {
		env, err := w.conn.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		switch env.Type {
		case ipc.TypeLoad:
			w.handle(env.ID, func() (json.RawMessage, error) { return w.load(env) })
		case ipc.TypeCall:
			w.handle(env.ID, func() (json.RawMessage, error) { return w.call(env) })
		case ipc.TypeShutdown:
			w.handle(env.ID, func() (json.RawMessage, error) { return json.RawMessage("null"), nil })
			return nil
		default:
			w.handle(env.ID, func() (json.RawMessage, error) {
				return nil, fmt.Errorf("unsupported message type %q", env.Type)
			})
		}
		// A worker that outgrew its memory budget must not keep serving: the host respawns a fresh process on the next call.
		if err := w.guard.exceeded(); err != nil {
			return err
		}
		// Every call builds a fresh goja runtime, so the heap between calls
		// is mostly transient. Calls are infrequent (check intervals, rare
		// notifications), so hand that memory back to the OS now instead of
		// letting an idle worker sit on its last call's peak.
		debug.FreeOSMemory()
	}
}

func (w *worker) handle(id uint64, fn func() (json.RawMessage, error)) {
	raw, err := safeCall(fn)
	if err != nil {
		w.conn.SendError(id, textutil.Truncate(describe(err), MaxErrorMessageBytes))
		return
	}
	w.conn.Send(ipc.Envelope{ID: id, Type: ipc.TypeResult, OK: true, Value: raw})
}

func (w *worker) load(env ipc.Envelope) (json.RawMessage, error) {
	var man manifest.Manifest
	if err := json.Unmarshal(env.Manifest, &man); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	if env.Entry == "" {
		return nil, errors.New("load: entry is required")
	}

	src, err := readEntry(env.Entry)
	if err != nil {
		return nil, err
	}
	prg, err := goja.Compile(man.Entry, src, false)
	if err != nil {
		return nil, fmt.Errorf("compile: %w", err)
	}

	w.mu.Lock()
	w.man, w.prg = man, prg
	w.mu.Unlock()

	vm, exports, timer, err := w.evaluate()
	if err != nil {
		return nil, err
	}
	defer timer.Stop()
	defer w.releaseVM(vm)
	return json.Marshal(map[string]any{"exports": exportNames(exports)})
}

func (w *worker) call(env ipc.Envelope) (json.RawMessage, error) {
	vm, exports, timer, err := w.evaluate()
	if err != nil {
		return nil, err
	}
	// The budget covers the whole call, not just the module evaluation.
	defer timer.Stop()
	defer w.releaseVM(vm)

	fn, ok := goja.AssertFunction(exports.Get(env.Fn))
	if !ok {
		return nil, fmt.Errorf("plugin does not export a %q function", env.Fn)
	}
	args, err := positionalArgs(vm, env)
	if err != nil {
		return nil, err
	}
	res, err := fn(goja.Undefined(), args...)
	if err != nil {
		return nil, err
	}
	return stringify(vm, res)
}

// releaseVM drops the finished call's runtime from both the worker and the
// memory guard, so neither pins it alive (or keeps sampling) until the next
// call builds a fresh one.
func (w *worker) releaseVM(vm *goja.Runtime) {
	w.guard.unwatch(vm)
	w.mu.Lock()
	if w.vm == vm {
		w.vm = nil
	}
	w.mu.Unlock()
}

// evaluate builds a fresh runtime per call and returns the exports plus the timer the caller must stop.
func (w *worker) evaluate() (*goja.Runtime, *goja.Object, *time.Timer, error) {
	w.mu.Lock()
	prg, man := w.prg, w.man
	w.mu.Unlock()
	if prg == nil {
		return nil, nil, nil, errors.New("plugin is not loaded")
	}

	vm := goja.New()
	w.mu.Lock()
	w.vm = vm
	w.mu.Unlock()
	w.guard.watch(vm)

	module := vm.NewObject()
	exports := vm.NewObject()
	if err := module.Set("exports", exports); err != nil {
		return nil, nil, nil, err
	}
	for name, value := range map[string]any{"module": module, "exports": exports} {
		if err := vm.Set(name, value); err != nil {
			return nil, nil, nil, err
		}
	}
	if err := vm.Set("require", requireStub(vm)); err != nil {
		return nil, nil, nil, err
	}
	console, err := w.console(vm)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := vm.Set("console", console); err != nil {
		return nil, nil, nil, err
	}
	hostObj, err := w.hostObject(vm, man)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := vm.Set("host", hostObj); err != nil {
		return nil, nil, nil, err
	}

	timer := time.AfterFunc(man.Timeout(), func() {
		vm.Interrupt(fmt.Sprintf("plugin call exceeded %s", man.Timeout()))
	})

	if _, err := vm.RunProgram(prg); err != nil {
		timer.Stop()
		return nil, nil, nil, err
	}
	out, ok := module.Get("exports").(*goja.Object)
	if !ok {
		timer.Stop()
		return nil, nil, nil, errors.New("plugin did not export an object")
	}
	return vm, out, timer, nil
}

func positionalArgs(vm *goja.Runtime, env ipc.Envelope) ([]goja.Value, error) {
	var named map[string]json.RawMessage
	if len(env.Args) > 0 {
		if err := json.Unmarshal(env.Args, &named); err != nil {
			return nil, fmt.Errorf("call: args must be an object: %w", err)
		}
	}
	order, known := fnArgOrder[env.Fn]
	if !known {
		// An unknown function receives the whole argument object.
		v, err := parseJSON(vm, env.Args)
		if err != nil {
			return nil, err
		}
		return []goja.Value{v}, nil
	}
	args := make([]goja.Value, 0, len(order))
	for _, name := range order {
		raw, ok := named[name]
		if !ok {
			args = append(args, goja.Undefined())
			continue
		}
		v, err := parseJSON(vm, raw)
		if err != nil {
			return nil, fmt.Errorf("call: argument %q: %w", name, err)
		}
		args = append(args, v)
	}
	return args, nil
}

func readEntry(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open entry: %w", err)
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, MaxEntryBytes+1))
	if err != nil {
		return "", fmt.Errorf("read entry: %w", err)
	}
	if len(raw) > MaxEntryBytes {
		return "", fmt.Errorf("entry exceeds %d bytes", MaxEntryBytes)
	}
	return string(raw), nil
}

func exportNames(exports *goja.Object) []string {
	names := []string{}
	for _, key := range exports.Keys() {
		if _, ok := goja.AssertFunction(exports.Get(key)); ok {
			names = append(names, key)
		}
	}
	return names
}

func safeCall(fn func() (json.RawMessage, error)) (raw json.RawMessage, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("plugin panicked: %v", r)
		}
	}()
	return fn()
}

func describe(err error) string {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		return fmt.Sprintf("interrupted: %v", interrupted.Value())
	}
	var exc *goja.Exception
	if errors.As(err, &exc) {
		return exc.Error()
	}
	return err.Error()
}
