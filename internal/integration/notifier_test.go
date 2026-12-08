package integration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

func mustTime() time.Time { return time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC) }

// rawQueryValue reads a parameter without decoding it.
func rawQueryValue(rawQuery, key string) string {
	for _, pair := range strings.Split(rawQuery, "&") {
		name, value, ok := strings.Cut(pair, "=")
		if ok && name == key {
			return value
		}
	}
	return ""
}

// redirectTransport sends every outbound request to a fixed address while
// keeping the original host, so a plugin that posts to a real third-party API
// can be exercised without leaving the machine.
type redirectTransport struct {
	target string
	inner  http.RoundTripper
}

func (t redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	parsed, err := url.Parse(t.target)
	if err != nil {
		return nil, err
	}
	clone.URL.Scheme = parsed.Scheme
	clone.URL.Host = parsed.Host
	clone.Host = req.URL.Host
	return t.inner.RoundTrip(clone)
}

type capturedRequest struct {
	host     string
	path     string
	query    url.Values
	rawQuery string
	body     string
	header   http.Header
}

func newCapturingHost(t *testing.T, response string) (*httptest.Server, *[]capturedRequest) {
	t.Helper()
	var captured []capturedRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		captured = append(captured, capturedRequest{
			host:     r.Host,
			path:     r.URL.Path,
			query:    r.URL.Query(),
			rawQuery: r.URL.RawQuery,
			body:     string(payload),
			header:   r.Header.Clone(),
		})
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	return server, &captured
}

func TestDingTalkNotifierSignsAndPosts(t *testing.T) {
	e := newEnv(t, "dingtalk")
	server, captured := newCapturingHost(t, `{"errcode":0,"errmsg":"ok"}`)
	e.manager.SetHTTPClient(&http.Client{Transport: redirectTransport{
		target: server.URL,
		inner:  http.DefaultTransport,
	}})

	secret := "SEC0123456789abcdef"
	cfg := json.RawMessage(`{"accessToken":"tok-123","secret":"` + secret + `","keyword":"监控"}`)

	event := model.Event{
		Type: model.EventDown,
		Monitor: model.EventMonitor{
			ID: 1, Name: "api", URL: "https://api.example.com", Kind: model.KindHTTP,
		},
		Check:      model.EventCheck{Status: "down", Error: "connection refused"},
		Incident:   &model.EventIncident{ConsecutiveFailures: 3},
		OccurredAt: mustTime(),
	}

	if err := e.manager.Notify(context.Background(), "dingtalk", event, cfg); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if len(*captured) != 1 {
		t.Fatalf("expected one request, got %d", len(*captured))
	}
	req := (*captured)[0]

	if req.host != "oapi.dingtalk.com" {
		t.Errorf("the plugin must post to the DingTalk host, got %q", req.host)
	}
	if req.path != "/robot/send" {
		t.Errorf("path = %q", req.path)
	}
	if got := req.query.Get("access_token"); got != "tok-123" {
		t.Errorf("access_token = %q", got)
	}

	timestamp := req.query.Get("timestamp")
	sign := req.query.Get("sign")
	if timestamp == "" || sign == "" {
		t.Fatalf("signing mode must send timestamp and sign, query = %v", req.query)
	}

	// DingTalk signs timestamp + "\n" + secret with HMAC-SHA256, base64.
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if sign != want {
		t.Errorf("signature mismatch:\n got  %s\n want %s", sign, want)
	}
	// The signature travels in a query string, so it must be percent-encoded;
	// an unencoded "+" would arrive as a space and break the signature.
	rawSign := rawQueryValue(req.rawQuery, "sign")
	if rawSign == "" {
		t.Fatal("no sign parameter in the raw query")
	}
	if strings.ContainsAny(rawSign, "+/") {
		t.Errorf("the signature must be percent-encoded in the query, got %q", rawSign)
	}
	if !strings.Contains(rawSign, "%2B") && !strings.Contains(rawSign, "%2F") && strings.ContainsAny(sign, "+/") {
		t.Errorf("expected an encoded signature, got %q", rawSign)
	}

	var body struct {
		MsgType  string `json:"msgtype"`
		Markdown struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"markdown"`
		At struct {
			AtMobiles []string `json:"atMobiles"`
			IsAtAll   bool     `json:"isAtAll"`
		} `json:"at"`
	}
	if err := json.Unmarshal([]byte(req.body), &body); err != nil {
		t.Fatalf("body is not JSON: %v (%s)", err, req.body)
	}
	if body.MsgType != "markdown" {
		t.Errorf("msgtype = %q", body.MsgType)
	}
	if !strings.Contains(body.Markdown.Text, "api") {
		t.Errorf("the message should name the monitor: %q", body.Markdown.Text)
	}
	if !strings.Contains(body.Markdown.Text, "监控") {
		t.Errorf("the keyword must be present for keyword mode: %q", body.Markdown.Text)
	}
	if !strings.Contains(body.Markdown.Text, "connection refused") {
		t.Errorf("the error should be included: %q", body.Markdown.Text)
	}
}

func TestDingTalkNotifierUsesKeywordModeWithoutSecret(t *testing.T) {
	e := newEnv(t, "dingtalk")
	server, captured := newCapturingHost(t, `{"errcode":0,"errmsg":"ok"}`)
	e.manager.SetHTTPClient(&http.Client{Transport: redirectTransport{
		target: server.URL,
		inner:  http.DefaultTransport,
	}})

	cfg := json.RawMessage(`{"accessToken":"tok-123","keyword":"监控"}`)
	event := model.Event{
		Type:       model.EventDown,
		Monitor:    model.EventMonitor{Name: "api", URL: "https://api.example.com"},
		Check:      model.EventCheck{Status: "down"},
		OccurredAt: mustTime(),
	}
	if err := e.manager.Notify(context.Background(), "dingtalk", event, cfg); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if len(*captured) != 1 {
		t.Fatalf("expected one request, got %d", len(*captured))
	}
	req := (*captured)[0]
	if req.query.Get("sign") != "" || req.query.Get("timestamp") != "" {
		t.Errorf("keyword mode must not sign, query = %v", req.query)
	}
}

func TestDingTalkNotifierReportsAPIRefusal(t *testing.T) {
	e := newEnv(t, "dingtalk")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"errcode":310000,"errmsg":"keywords not found"}`)
	}))
	defer server.Close()
	e.manager.SetHTTPClient(&http.Client{Transport: redirectTransport{
		target: server.URL,
		inner:  http.DefaultTransport,
	}})

	cfg := json.RawMessage(`{"accessToken":"tok-123","keyword":"missing"}`)
	event := model.Event{Type: model.EventDown, OccurredAt: mustTime()}
	err := e.manager.Notify(context.Background(), "dingtalk", event, cfg)
	if err == nil {
		t.Fatal("a non-zero errcode must surface as a failure")
	}
	if !strings.Contains(err.Error(), "keywords not found") {
		t.Errorf("the API message should be reported, got %v", err)
	}
}

func TestNotifierWhitelistRejectsLookalikeHosts(t *testing.T) {
	e := newEnv(t, "dingtalk")
	man, err := manifest.Load(filepath.Join(e.cfg.PluginsDir(), "dingtalk"))
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}

	allowed := []string{"oapi.dingtalk.com", "OAPI.DINGTALK.COM"}
	for _, host := range allowed {
		if !man.NetworkAllowed(host) {
			t.Errorf("%s should be allowed", host)
		}
	}

	// A whitelist that matched by substring or suffix would let a lookalike
	// domain through, which is the whole point of matching on label boundaries.
	denied := []string{
		"evil-oapi.dingtalk.com",
		"oapi.dingtalk.com.evil.test",
		"notoapi.dingtalk.com",
		"oapi.dingtalk.co",
	}
	for _, host := range denied {
		if man.NetworkAllowed(host) {
			t.Errorf("%s must not be allowed", host)
		}
	}
}

// TestEveryNotifierProducesARequest runs each official notifier through the
// real worker and host bridge and checks it reaches the endpoint it declares.
func TestEveryNotifierProducesARequest(t *testing.T) {
	cases := []struct {
		id       string
		config   string
		host     string
		path     string
		response string
	}{
		{"feishu", `{"token":"abc","secret":"s"}`, "open.feishu.cn", "/open-apis/bot/v2/hook/abc", `{"code":0,"msg":"success"}`},
		{"wecom", `{"key":"abc"}`, "qyapi.weixin.qq.com", "/cgi-bin/webhook/send", `{"errcode":0,"errmsg":"ok"}`},
		{"serverchan", `{"sendKey":"SCT123"}`, "sctapi.ftqq.com", "/SCT123.send", `{"code":0,"message":"ok"}`},
		{"bark", `{"deviceKey":"abc"}`, "api.day.app", "/push", `{"code":200,"message":"success"}`},
		{"telegram", `{"botToken":"123:ABC","chatId":"42"}`, "api.telegram.org", "/bot123:ABC/sendMessage", `{"ok":true}`},
		{"resend", `{"apiKey":"re_123","from":"a@example.com","to":"b@example.com"}`, "api.resend.com", "/emails", `{"id":"abc"}`},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			e := newEnv(t, tc.id)
			server, captured := newCapturingHost(t, tc.response)
			e.manager.SetHTTPClient(&http.Client{Transport: redirectTransport{
				target: server.URL,
				inner:  http.DefaultTransport,
			}})

			event := model.Event{
				Type: model.EventDown,
				Monitor: model.EventMonitor{
					ID: 1, Name: "api", URL: "https://api.example.com", Kind: model.KindHTTP,
				},
				Check:      model.EventCheck{Status: "down", Error: "timeout"},
				OccurredAt: mustTime(),
			}

			if err := e.manager.Notify(context.Background(), tc.id, event, json.RawMessage(tc.config)); err != nil {
				t.Fatalf("Notify: %v", err)
			}
			if len(*captured) == 0 {
				t.Fatal("the plugin made no request")
			}
			req := (*captured)[0]
			if req.host != tc.host {
				t.Errorf("host = %q, want %q", req.host, tc.host)
			}
			if !strings.HasPrefix(req.path, tc.path) {
				t.Errorf("path = %q, want prefix %q", req.path, tc.path)
			}
			if req.body == "" {
				t.Error("the request carried no body")
			}
			if !strings.Contains(req.body, "api") {
				t.Errorf("the body should mention the monitor: %s", req.body)
			}
		})
	}
}
