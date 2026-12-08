package host

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/bangzi-dev/bangzi/internal/plugin/ipc"
)

// Dispatch executes one hostcall on behalf of a worker and returns the hostresult payload.
func Dispatch(ctx context.Context, c *Capabilities, api string, args json.RawMessage) (any, error) {
	if c == nil {
		return nil, errors.New("host: no capabilities for this call")
	}
	switch api {
	case ipc.APIHTTPGet:
		url, opts, err := httpArgs(args)
		if err != nil {
			return nil, err
		}
		return c.HTTPGet(ctx, url, opts)

	case ipc.APIHTTPPost:
		url, opts, err := httpArgs(args)
		if err != nil {
			return nil, err
		}
		return c.HTTPPost(ctx, url, opts)

	case ipc.APIHMACSHA256:
		parts, err := decodeArgs(args, 2, 3)
		if err != nil {
			return nil, err
		}
		key, data, err := twoStrings(parts, "key", "data")
		if err != nil {
			return nil, err
		}
		encoding, err := optionalString(parts, 2, "encoding")
		if err != nil {
			return nil, err
		}
		return c.HMACSHA256(key, data, encoding)

	case ipc.APISHA256:
		parts, err := decodeArgs(args, 1, 2)
		if err != nil {
			return nil, err
		}
		data, err := stringAt(parts, 0, "data")
		if err != nil {
			return nil, err
		}
		encoding, err := optionalString(parts, 1, "encoding")
		if err != nil {
			return nil, err
		}
		return c.SHA256(data, encoding)

	case ipc.APISHA1:
		parts, err := decodeArgs(args, 1, 2)
		if err != nil {
			return nil, err
		}
		data, err := stringAt(parts, 0, "data")
		if err != nil {
			return nil, err
		}
		encoding, err := optionalString(parts, 1, "encoding")
		if err != nil {
			return nil, err
		}
		return c.SHA1(data, encoding)

	case ipc.APIMD5:
		parts, err := decodeArgs(args, 1, 2)
		if err != nil {
			return nil, err
		}
		data, err := stringAt(parts, 0, "data")
		if err != nil {
			return nil, err
		}
		encoding, err := optionalString(parts, 1, "encoding")
		if err != nil {
			return nil, err
		}
		return c.MD5(data, encoding)

	case ipc.APIRandomBytes:
		parts, err := decodeArgs(args, 1, 2)
		if err != nil {
			return nil, err
		}
		var n int
		if err := json.Unmarshal(parts[0], &n); err != nil {
			return nil, fmt.Errorf("host: random length must be a number: %w", err)
		}
		encoding, err := optionalString(parts, 1, "encoding")
		if err != nil {
			return nil, err
		}
		return c.RandomBytes(n, encoding)

	case ipc.APIRSAEncrypt:
		parts, err := decodeArgs(args, 2, 4)
		if err != nil {
			return nil, err
		}
		keyPEM, data, err := twoStrings(parts, "publicKey", "data")
		if err != nil {
			return nil, err
		}
		hash, err := optionalString(parts, 2, "hash")
		if err != nil {
			return nil, err
		}
		encoding, err := optionalString(parts, 3, "encoding")
		if err != nil {
			return nil, err
		}
		return c.RSAEncrypt(keyPEM, data, hash, encoding)

	case ipc.APIBase64Encode:
		s, err := stringArg(args, "data")
		if err != nil {
			return nil, err
		}
		return c.Base64Encode(s)

	case ipc.APIBase64Decode:
		s, err := stringArg(args, "data")
		if err != nil {
			return nil, err
		}
		return c.Base64Decode(s)

	case ipc.APIURLEncode:
		s, err := stringArg(args, "data")
		if err != nil {
			return nil, err
		}
		return c.URLEncode(s)

	case ipc.APIConfigGet:
		key, err := stringArg(args, "key")
		if err != nil {
			return nil, err
		}
		return c.ConfigGet(ctx, key)

	case ipc.APIKVGet:
		key, err := stringArg(args, "key")
		if err != nil {
			return nil, err
		}
		return c.KVGet(ctx, key)

	case ipc.APIKVSet:
		parts, err := stringArgs(args, "key", "value")
		if err != nil {
			return nil, err
		}
		return nil, c.KVSet(ctx, parts[0], parts[1])

	case ipc.APIKVDel:
		key, err := stringArg(args, "key")
		if err != nil {
			return nil, err
		}
		return nil, c.KVDel(ctx, key)

	case ipc.APILogInfo, ipc.APILogWarn, ipc.APILogError:
		msg, err := stringArg(args, "message")
		if err != nil {
			return nil, err
		}
		level := "info"
		switch api {
		case ipc.APILogWarn:
			level = "warn"
		case ipc.APILogError:
			level = "error"
		}
		c.Log(level, msg)
		return nil, nil

	case ipc.APINow:
		return c.Now(), nil

	case ipc.APISleep:
		parts, err := decodeArgs(args, 1, 1)
		if err != nil {
			return nil, err
		}
		var ms int
		if err := json.Unmarshal(parts[0], &ms); err != nil {
			return nil, fmt.Errorf("host: sleep duration must be a number: %w", err)
		}
		return nil, c.Sleep(ctx, ms)

	case ipc.APINetConnect:
		var opts NetConnectOptions
		if err := json.Unmarshal(rawArg(args, 1, 1), &opts); err != nil {
			return nil, fmt.Errorf("host: net.connect options: %w", err)
		}
		handle, err := c.NetConnect(ctx, opts)
		if err != nil {
			return nil, err
		}
		return map[string]any{"handle": handle}, nil

	case ipc.APINetRead:
		parts, err := decodeArgs(args, 2, 3)
		if err != nil {
			return nil, err
		}
		var handle string
		var n, timeoutMs int
		if err := json.Unmarshal(parts[0], &handle); err != nil {
			return nil, fmt.Errorf("host: net.read handle: %w", err)
		}
		if err := json.Unmarshal(parts[1], &n); err != nil {
			return nil, fmt.Errorf("host: net.read length: %w", err)
		}
		if len(parts) > 2 {
			if err := json.Unmarshal(parts[2], &timeoutMs); err != nil {
				return nil, fmt.Errorf("host: net.read timeout: %w", err)
			}
		}
		data, eof, err := c.NetRead(ctx, handle, n, timeoutMs)
		if err != nil {
			return nil, err
		}
		if eof {
			return map[string]any{"data": nil, "eof": true}, nil
		}
		return map[string]any{"data": base64.StdEncoding.EncodeToString(data)}, nil

	case ipc.APINetStartTLS:
		parts, err := decodeArgs(args, 1, 2)
		if err != nil {
			return nil, err
		}
		var handle string
		if err := json.Unmarshal(parts[0], &handle); err != nil {
			return nil, fmt.Errorf("host: net.starttls handle: %w", err)
		}
		var opts NetStartTLSOptions
		if len(parts) > 1 && !isNull(parts[1]) {
			if err := json.Unmarshal(parts[1], &opts); err != nil {
				return nil, fmt.Errorf("host: net.starttls options: %w", err)
			}
		}
		return c.NetStartTLS(ctx, handle, opts)

	case ipc.APINetWrite:
		parts, err := decodeArgs(args, 2, 3)
		if err != nil {
			return nil, err
		}
		var handle, payload string
		var timeoutMs int
		if err := json.Unmarshal(parts[0], &handle); err != nil {
			return nil, fmt.Errorf("host: net.write handle: %w", err)
		}
		if err := json.Unmarshal(parts[1], &payload); err != nil {
			return nil, fmt.Errorf("host: net.write payload: %w", err)
		}
		if len(parts) > 2 {
			if err := json.Unmarshal(parts[2], &timeoutMs); err != nil {
				return nil, fmt.Errorf("host: net.write timeout: %w", err)
			}
		}
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, fmt.Errorf("host: net.write payload is not base64: %w", err)
		}
		n, err := c.NetWrite(ctx, handle, raw, timeoutMs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"written": n}, nil

	case ipc.APINetClose:
		handle, err := stringArg(args, "handle")
		if err != nil {
			return nil, err
		}
		return nil, c.NetClose(handle)

	case ipc.APINetUDP:
		var opts NetUDPOptions
		if err := json.Unmarshal(rawArg(args, 1, 1), &opts); err != nil {
			return nil, fmt.Errorf("host: net.udp options: %w", err)
		}
		return c.NetUDP(ctx, opts)

	default:
		return nil, fmt.Errorf("host: unknown hostcall api %q", api)
	}
}

// httpArgs decodes host.http.get(url, options) and host.http.post(url,
// options), where options carries the headers, the body and a per-request
// timeout.
func httpArgs(args json.RawMessage) (string, HTTPOptions, error) {
	parts, err := decodeArgs(args, 1, 2)
	if err != nil {
		return "", HTTPOptions{}, err
	}
	var rawURL string
	if err := json.Unmarshal(parts[0], &rawURL); err != nil {
		return "", HTTPOptions{}, fmt.Errorf("host: url must be a string: %w", err)
	}
	var opts HTTPOptions
	if len(parts) > 1 && !isNull(parts[1]) {
		if err := json.Unmarshal(parts[1], &opts); err != nil {
			return "", HTTPOptions{}, fmt.Errorf("host: options must be an object: %w", err)
		}
	}
	return rawURL, opts, nil
}

func decodeArgs(args json.RawMessage, min, max int) ([]json.RawMessage, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(args, &parts); err != nil {
		return nil, fmt.Errorf("host: args must be a JSON array: %w", err)
	}
	if len(parts) < min || len(parts) > max {
		return nil, fmt.Errorf("host: expected between %d and %d arguments, got %d", min, max, len(parts))
	}
	return parts, nil
}

func rawArg(args json.RawMessage, min, max int) json.RawMessage {
	parts, err := decodeArgs(args, min, max)
	if err != nil || len(parts) == 0 {
		return json.RawMessage("null")
	}
	return parts[0]
}

func stringArg(args json.RawMessage, name string) (string, error) {
	parts, err := stringArgs(args, name)
	if err != nil {
		return "", err
	}
	return parts[0], nil
}

func stringArgs(args json.RawMessage, names ...string) ([]string, error) {
	parts, err := decodeArgs(args, len(names), len(names))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(names))
	for i, part := range parts {
		var s string
		if err := json.Unmarshal(part, &s); err != nil {
			return nil, fmt.Errorf("host: %s must be a string: %w", names[i], err)
		}
		out = append(out, s)
	}
	return out, nil
}

func isNull(raw json.RawMessage) bool {
	return string(raw) == "null"
}

func stringAt(parts []json.RawMessage, index int, name string) (string, error) {
	if index >= len(parts) {
		return "", fmt.Errorf("host: %s is missing", name)
	}
	var s string
	if err := json.Unmarshal(parts[index], &s); err != nil {
		return "", fmt.Errorf("host: %s must be a string: %w", name, err)
	}
	return s, nil
}

func twoStrings(parts []json.RawMessage, first, second string) (string, string, error) {
	a, err := stringAt(parts, 0, first)
	if err != nil {
		return "", "", err
	}
	b, err := stringAt(parts, 1, second)
	if err != nil {
		return "", "", err
	}
	return a, b, nil
}

// optionalString reads an argument that may be absent or null, which is how a
// plugin says "use the default".
func optionalString(parts []json.RawMessage, index int, name string) (string, error) {
	if index >= len(parts) || isNull(parts[index]) {
		return "", nil
	}
	return stringAt(parts, index, name)
}
