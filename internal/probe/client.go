package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Client talks to a Bangzi server from a probe. Every request carries the
// probe token, and the probe never listens for inbound connections.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
	logger  *slog.Logger
}

// NewClient builds a client for a server base URL and a probe token.
func NewClient(baseURL, token string, logger *slog.Logger) *Client {
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 60 * time.Second},
		logger:  logger,
	}
}

// Handshake registers this probe and reports the protocol it speaks.
func (c *Client) Handshake(ctx context.Context, req HandshakeRequest) (HandshakeResponse, error) {
	var out HandshakeResponse
	status, err := c.do(ctx, http.MethodPost, PathHandshake, req, &out, nil)
	if err != nil {
		return HandshakeResponse{}, err
	}
	if status == http.StatusUpgradeRequired {
		return out, fmt.Errorf("%s", out.Message)
	}
	if status != http.StatusOK {
		return out, fmt.Errorf("handshake failed with status %d", status)
	}
	return out, nil
}

// Config fetches the monitors and plugins assigned to this probe.
func (c *Client) Config(ctx context.Context) (ConfigResponse, error) {
	var out ConfigResponse
	status, err := c.do(ctx, http.MethodGet, PathConfig, nil, &out, nil)
	if err != nil {
		return ConfigResponse{}, err
	}
	if status != http.StatusOK {
		return ConfigResponse{}, fmt.Errorf("fetching the assignment failed with status %d", status)
	}
	return out, nil
}

// SubmitResults uploads a batch of outcomes and reports how many were accepted.
func (c *Client) SubmitResults(ctx context.Context, results []Result) (int, error) {
	var out ResultsResponse
	status, err := c.do(ctx, http.MethodPost, PathResults, ResultsRequest{Results: results}, &out, nil)
	if err != nil {
		return 0, err
	}
	if status != http.StatusOK {
		return 0, fmt.Errorf("submitting results failed with status %d", status)
	}
	return out.Accepted, nil
}

// FetchPlugin downloads a plugin package together with the integrity hash the
// server published for it.
func (c *Client) FetchPlugin(ctx context.Context, id string) ([]byte, string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+PathPlugin+id, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", "", fmt.Errorf("download plugin %s: %w", id, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("download plugin %s: status %d", id, resp.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, "", "", fmt.Errorf("read plugin %s: %w", id, err)
	}
	return payload, resp.Header.Get("X-Plugin-Version"), resp.Header.Get("X-Plugin-Integrity"), nil
}

// Stream holds the server event stream open and calls onRevision whenever the
// assignment changes. It returns when the context ends or the stream breaks,
// which is the probe's signal to fall back to polling.
func (c *Client) Stream(ctx context.Context, onRevision func(string)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+PathStream, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "text/event-stream")

	streamClient := &http.Client{}
	resp, err := streamClient.Do(req)
	if err != nil {
		return fmt.Errorf("open event stream: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("event stream returned status %d", resp.StatusCode)
	}

	reader := newEventReader(resp.Body)
	for {
		event, err := reader.next()
		if err != nil {
			return err
		}
		if event.name == "config" {
			onRevision(event.data)
		}
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any, headers map[string]string) (int, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("read response: %w", err)
	}
	if out != nil && len(payload) > 0 && resp.StatusCode < 400 {
		if err := json.Unmarshal(payload, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}
	if resp.StatusCode >= 400 {
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(payload, &failure) == nil && failure.Error != "" {
			return resp.StatusCode, fmt.Errorf("%s %s: %s", method, path, failure.Error)
		}
	}
	return resp.StatusCode, nil
}
