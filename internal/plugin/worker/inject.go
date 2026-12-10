package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/ipc"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

// hostObject builds the `host` global without the capabilities the manifest did not declare.
func (w *worker) hostObject(vm *goja.Runtime, man manifest.Manifest) (*goja.Object, error) {
	b := &objBuilder{vm: vm}
	host := b.obj(map[string]any{
		"crypto": b.obj(map[string]any{
			"hmacSha256":   w.bind(vm, ipc.APIHMACSHA256),
			"sha256":       w.bind(vm, ipc.APISHA256),
			"sha1":         w.bind(vm, ipc.APISHA1),
			"md5":          w.bind(vm, ipc.APIMD5),
			"randomBytes":  w.bind(vm, ipc.APIRandomBytes),
			"rsaEncrypt":   w.bind(vm, ipc.APIRSAEncrypt),
			"base64encode": w.bind(vm, ipc.APIBase64Encode),
			"base64decode": w.bind(vm, ipc.APIBase64Decode),
			"urlEncode":    w.bind(vm, ipc.APIURLEncode),
		}),
		"config": b.obj(map[string]any{"get": w.bind(vm, ipc.APIConfigGet)}),
		"kv": b.obj(map[string]any{
			"get": w.bind(vm, ipc.APIKVGet),
			"set": w.bind(vm, ipc.APIKVSet),
			"del": w.bind(vm, ipc.APIKVDel),
		}),
		"log": b.obj(map[string]any{
			"info":  w.bind(vm, ipc.APILogInfo),
			"warn":  w.bind(vm, ipc.APILogWarn),
			"error": w.bind(vm, ipc.APILogError),
		}),
		"util":  b.obj(map[string]any{"now": w.bind(vm, ipc.APINow)}),
		"sleep": w.bind(vm, ipc.APISleep),
	})

	if len(man.Permissions.Network) > 0 {
		b.set(host, "http", b.obj(map[string]any{
			"get":  w.bind(vm, ipc.APIHTTPGet),
			"post": w.bind(vm, ipc.APIHTTPPost),
		}))
	}
	// A check plugin declares no hosts because its destination is the monitor
	// target, and an endpoint-scoped notifier declares none because its
	// destination is the configured endpoint, so host.net is injected for
	// both regardless of the manifest whitelist. The host still restricts
	// where either may connect, and neither gains host.http from this.
	if man.Kind == model.PluginCheck || len(man.Permissions.Network) > 0 || man.Permissions.EndpointFields != nil {
		b.set(host, "net", b.obj(map[string]any{
			"connect": w.netConnect(vm),
			"udp":     w.bind(vm, ipc.APINetUDP),
		}))
	}
	return host, b.err
}

func (w *worker) console(vm *goja.Runtime) (*goja.Object, error) {
	b := &objBuilder{vm: vm}
	obj := b.obj(map[string]any{
		"log":   w.logFn(vm, ipc.APILogInfo),
		"warn":  w.logFn(vm, ipc.APILogWarn),
		"error": w.logFn(vm, ipc.APILogError),
	})
	return obj, b.err
}

// requireStub denies module loading, which keeps a plugin away from the filesystem.
func requireStub(vm *goja.Runtime) func(goja.FunctionCall) goja.Value {
	return func(goja.FunctionCall) goja.Value {
		// A panic carrying a goja value is a JavaScript throw, not a crash.
		panic(vm.NewTypeError("require is not available: plugins must be self-contained"))
	}
}

// bind turns one hostcall into a JavaScript function.
func (w *worker) bind(vm *goja.Runtime, api string) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		args, err := jsArgs(vm, call.Arguments)
		if err != nil {
			return throw(vm, err)
		}
		raw, err := w.hostcall(api, args)
		if err != nil {
			return throw(vm, err)
		}
		v, err := parseJSON(vm, raw)
		if err != nil {
			return throw(vm, err)
		}
		return v
	}
}

func (w *worker) logFn(vm *goja.Runtime, api string) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, arg := range call.Arguments {
			parts = append(parts, jsString(vm, arg))
		}
		// A logging failure must never break the plugin, so the answer of the host is deliberately ignored.
		w.hostcall(api, []any{strings.Join(parts, " ")})
		return goja.Undefined()
	}
}

// netConnect returns the plugin-facing handle object; the socket itself stays on the host side.
func (w *worker) netConnect(vm *goja.Runtime) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		args, err := jsArgs(vm, call.Arguments)
		if err != nil {
			return throw(vm, err)
		}
		raw, err := w.hostcall(ipc.APINetConnect, args)
		if err != nil {
			return throw(vm, err)
		}
		var res struct {
			Handle string `json:"handle"`
		}
		if err := json.Unmarshal(raw, &res); err != nil || res.Handle == "" {
			return throw(vm, errors.New("net.connect returned no handle"))
		}
		return w.handleObject(vm, res.Handle)
	}
}

func (w *worker) handleObject(vm *goja.Runtime, handle string) *goja.Object {
	obj := vm.NewObject()
	withHandle := func(call goja.FunctionCall) ([]any, error) {
		args, err := jsArgs(vm, call.Arguments)
		if err != nil {
			return nil, err
		}
		return append([]any{handle}, args...), nil
	}

	obj.Set("read", func(call goja.FunctionCall) goja.Value {
		args, err := withHandle(call)
		if err != nil {
			return throw(vm, err)
		}
		raw, err := w.hostcall(ipc.APINetRead, args)
		if err != nil {
			return throw(vm, err)
		}
		var out struct {
			Data *string `json:"data"`
			EOF  bool    `json:"eof"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return throw(vm, err)
		}
		if out.EOF || out.Data == nil {
			return goja.Null()
		}
		return vm.ToValue(*out.Data)
	})

	// startTls upgrades this same socket to TLS whenever the plugin is ready,
	// which is how a protocol that negotiates encryption in band gets it: the
	// plugin writes the request, the host wraps the connection, and every later
	// read and write goes through the record layer. The handle survives.
	obj.Set("startTls", func(call goja.FunctionCall) goja.Value {
		args, err := withHandle(call)
		if err != nil {
			return throw(vm, err)
		}
		raw, err := w.hostcall(ipc.APINetStartTLS, args)
		if err != nil {
			return throw(vm, err)
		}
		v, err := parseJSON(vm, raw)
		if err != nil {
			return throw(vm, err)
		}
		return v
	})

	obj.Set("write", func(call goja.FunctionCall) goja.Value {
		args, err := withHandle(call)
		if err != nil {
			return throw(vm, err)
		}
		raw, err := w.hostcall(ipc.APINetWrite, args)
		if err != nil {
			return throw(vm, err)
		}
		var out struct {
			Written int `json:"written"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return throw(vm, err)
		}
		return vm.ToValue(out.Written)
	})

	obj.Set("close", func(call goja.FunctionCall) goja.Value {
		if _, err := w.hostcall(ipc.APINetClose, []any{handle}); err != nil {
			return throw(vm, err)
		}
		return goja.Undefined()
	})
	return obj
}

// hostcall performs one round trip to the host and blocks until the answer.
func (w *worker) hostcall(api string, args []any) (json.RawMessage, error) {
	if err := w.guard.exceeded(); err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.nextID++
	id := w.nextID
	w.mu.Unlock()

	if err := w.conn.SendHostCall(id, api, args); err != nil {
		return nil, err
	}
	env, err := w.conn.Recv()
	if err != nil {
		return nil, err
	}
	if env.ID != id {
		return nil, fmt.Errorf("hostcall %d: unexpected reply id %d", id, env.ID)
	}
	switch env.Type {
	case ipc.TypeHostResult:
		return env.Value, nil
	case ipc.TypeHostError:
		return nil, errors.New(env.Message)
	default:
		return nil, fmt.Errorf("hostcall %d: unexpected reply type %q", id, env.Type)
	}
}

// objBuilder collects injection failures instead of aborting halfway.
type objBuilder struct {
	vm  *goja.Runtime
	err error
}

func (b *objBuilder) set(obj *goja.Object, name string, value any) {
	if err := obj.Set(name, value); err != nil && b.err == nil {
		b.err = fmt.Errorf("inject %q: %w", name, err)
	}
}

func (b *objBuilder) obj(props map[string]any) *goja.Object {
	obj := b.vm.NewObject()
	for name, value := range props {
		b.set(obj, name, value)
	}
	return obj
}

// throw raises a JavaScript exception: panicking with a goja value is how a native function unwinds.
func throw(vm *goja.Runtime, err error) goja.Value {
	panic(vm.NewGoError(err))
}

func jsArgs(vm *goja.Runtime, vals []goja.Value) ([]any, error) {
	out := make([]any, 0, len(vals))
	for _, v := range vals {
		raw, err := stringify(vm, v)
		if err != nil {
			return nil, err
		}
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, err
		}
		out = append(out, decoded)
	}
	return out, nil
}

func jsString(vm *goja.Runtime, v goja.Value) string {
	if v == nil {
		return ""
	}
	if _, ok := v.Export().(string); ok {
		return v.String()
	}
	raw, err := stringify(vm, v)
	if err != nil {
		return v.String()
	}
	return string(raw)
}

func parseJSON(vm *goja.Runtime, raw json.RawMessage) (goja.Value, error) {
	if len(raw) == 0 {
		return goja.Undefined(), nil
	}
	parse, ok := goja.AssertFunction(jsonObject(vm).Get("parse"))
	if !ok {
		return nil, errors.New("JSON.parse is unavailable")
	}
	return parse(goja.Undefined(), vm.ToValue(string(raw)))
}

func stringify(vm *goja.Runtime, v goja.Value) (json.RawMessage, error) {
	if v == nil {
		return json.RawMessage("null"), nil
	}
	fn, ok := goja.AssertFunction(jsonObject(vm).Get("stringify"))
	if !ok {
		return nil, errors.New("JSON.stringify is unavailable")
	}
	res, err := fn(goja.Undefined(), v)
	if err != nil {
		return nil, err
	}
	if goja.IsUndefined(res) || goja.IsNull(res) {
		return json.RawMessage("null"), nil
	}
	return json.RawMessage(res.String()), nil
}

func jsonObject(vm *goja.Runtime) *goja.Object {
	obj, _ := vm.Get("JSON").(*goja.Object)
	return obj
}
