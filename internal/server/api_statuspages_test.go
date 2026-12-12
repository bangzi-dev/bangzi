package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/statuspage"
)

func statusPageBody(mutate func(map[string]any)) map[string]any {
	body := map[string]any{
		"slug":                  "public",
		"title":                 "Public status",
		"description":           "",
		"footerText":            "",
		"themeId":               "",
		"colorScheme":           "auto",
		"published":             true,
		"searchEngineIndex":     false,
		"showTags":              false,
		"showPoweredBy":         true,
		"showCertificateExpiry": false,
		"showOnlyLastHeartbeat": false,
		"barMode":               "daily",
		"barDays":               30,
		"probeScope":            "local",
		"autoRefreshSec":        60,
		"customCss":             "",
		"analyticsType":         "",
		"analyticsId":           "",
		"analyticsScriptUrl":    "",
		"rssTitle":              "",
		"groups":                []any{},
		"domains":               []any{},
	}
	if mutate != nil {
		mutate(body)
	}
	return body
}

func call(t *testing.T, s *Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	out := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s %s: %v (%s)", method, path, err, rec.Body.String())
		}
	}
	return rec.Code, out
}

// callRaw answers a request whose body is not a JSON object, which is what the
// list routes return.
func callRaw(t *testing.T, s *Server, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(method, path, reader))
	return rec.Code, rec.Body.Bytes()
}

func seedMonitor(t *testing.T, s *Server, name string) int64 {
	t.Helper()
	id, err := s.deps.Store.CreateMonitor(context.Background(), model.Monitor{
		Name: name, Kind: model.KindHTTP, Target: "https://" + name + ".example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	return id
}

func TestStatusPageCrud(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	monitorID := seedMonitor(t, s, "api")

	code, created := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(func(b map[string]any) {
		b["groups"] = []any{map[string]any{
			"name":    "Core",
			"visible": true,
			"monitors": []any{map[string]any{
				"monitorId": monitorID, "customName": "API", "linkUrl": "https://api.example.com",
			}},
		}}
		b["domains"] = []any{"Status.Example.com"}
	}))
	if code != http.StatusCreated {
		t.Fatalf("create = %d (%v)", code, created)
	}
	if created["url"] != "/status/public" {
		t.Errorf("url = %v", created["url"])
	}
	if created["hasPassword"] != false {
		t.Errorf("a page without a password must say so: %v", created["hasPassword"])
	}
	domains, _ := created["domains"].([]any)
	if len(domains) != 1 || domains[0] != "status.example.com" {
		t.Errorf("domains = %v, want the lowercased host", domains)
	}

	id := int64(created["id"].(float64))
	code, fetched := call(t, s, http.MethodGet, "/api/v1/status-pages/"+itoa64(id), nil)
	if code != http.StatusOK || fetched["slug"] != "public" {
		t.Fatalf("get = %d %v", code, fetched)
	}

	code, raw := callRaw(t, s, http.MethodGet, "/api/v1/status-pages", nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	var listed []map[string]any
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatalf("decode list: %v (%s)", err, raw)
	}
	if len(listed) != 1 || listed[0]["slug"] != "public" {
		t.Errorf("list = %s", raw)
	}

	// Saving reorders: the second group becomes the first.
	code, updated := call(t, s, http.MethodPut, "/api/v1/status-pages/"+itoa64(id), statusPageBody(func(b map[string]any) {
		b["title"] = "Renamed"
		b["groups"] = []any{
			map[string]any{"name": "Second", "visible": true, "monitors": []any{}},
			map[string]any{"name": "Core", "visible": true, "monitors": []any{map[string]any{"monitorId": monitorID}}},
		}
	}))
	if code != http.StatusOK {
		t.Fatalf("update = %d (%v)", code, updated)
	}
	if updated["title"] != "Renamed" {
		t.Errorf("title = %v", updated["title"])
	}
	groups, _ := updated["groups"].([]any)
	first, _ := groups[0].(map[string]any)
	if first["name"] != "Second" {
		t.Errorf("the saved order was not kept: %v", groups)
	}

	if code, _ := call(t, s, http.MethodDelete, "/api/v1/status-pages/"+itoa64(id), nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := call(t, s, http.MethodGet, "/api/v1/status-pages/"+itoa64(id), nil); code != http.StatusNotFound {
		t.Errorf("get after delete = %d, want 404", code)
	}
}

func TestStatusPageValidation(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	monitorID := seedMonitor(t, s, "api")

	cases := map[string]func(map[string]any){
		"reserved slug":   func(b map[string]any) { b["slug"] = "badge" },
		"slug with space": func(b map[string]any) { b["slug"] = "two words" },
		"missing title":   func(b map[string]any) { b["title"] = "  " },
		"bad scheme":      func(b map[string]any) { b["colorScheme"] = "sepia" },
		"bad bar mode":    func(b map[string]any) { b["barMode"] = "hourly" },
		"bar days zero":   func(b map[string]any) { b["barDays"] = 0 },
		"refresh too low": func(b map[string]any) { b["autoRefreshSec"] = 1 },
		"unknown probe":   func(b map[string]any) { b["probeScope"] = "mars" },
		"bad analytics":   func(b map[string]any) { b["analyticsType"] = "piwik" },
		"analytics no id": func(b map[string]any) { b["analyticsType"] = "umami" },
		"bad domain":      func(b map[string]any) { b["domains"] = []any{"https://status.example.com"} },
		"unknown monitor": func(b map[string]any) {
			b["groups"] = []any{map[string]any{"name": "", "monitors": []any{map[string]any{"monitorId": 9999}}}}
		},
		"monitor twice": func(b map[string]any) {
			entry := map[string]any{"monitorId": monitorID}
			b["groups"] = []any{
				map[string]any{"name": "A", "monitors": []any{entry}},
				map[string]any{"name": "B", "monitors": []any{entry}},
			}
		},
		"bad link": func(b map[string]any) {
			b["groups"] = []any{map[string]any{"name": "", "monitors": []any{
				map[string]any{"monitorId": monitorID, "linkUrl": "javascript:alert(1)"},
			}}}
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			code, body := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(mutate))
			if code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (%v)", code, body)
			}
		})
	}
}

// A slug typed with capitals is normalised rather than rejected, which is what
// keeps a copied link from failing on a case difference.
func TestStatusPageSlugIsNormalised(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	code, created := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(func(b map[string]any) {
		b["slug"] = "  Prod-EU  "
	}))
	if code != http.StatusCreated {
		t.Fatalf("create = %d (%v)", code, created)
	}
	if created["slug"] != "prod-eu" || created["url"] != "/status/prod-eu" {
		t.Errorf("slug = %v, url = %v", created["slug"], created["url"])
	}
}

func TestStatusPageSlugConflict(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	if code, _ := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(nil)); code != http.StatusCreated {
		t.Fatalf("first create = %d", code)
	}
	code, body := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(func(b map[string]any) {
		b["title"] = "Another"
	}))
	if code != http.StatusConflict {
		t.Fatalf("second create = %d, want 409 (%v)", code, body)
	}
}

func TestStatusPagePasswordIsWriteOnly(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	code, created := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(func(b map[string]any) {
		b["password"] = "letmein"
	}))
	if code != http.StatusCreated {
		t.Fatalf("create = %d (%v)", code, created)
	}
	if created["hasPassword"] != true {
		t.Fatalf("hasPassword = %v", created["hasPassword"])
	}
	if _, echoed := created["password"]; echoed {
		t.Error("the password must never be echoed back")
	}
	id := int64(created["id"].(float64))

	// An empty password on save keeps the stored one.
	code, updated := call(t, s, http.MethodPut, "/api/v1/status-pages/"+itoa64(id), statusPageBody(func(b map[string]any) {
		b["password"] = ""
	}))
	if code != http.StatusOK || updated["hasPassword"] != true {
		t.Fatalf("update = %d %v", code, updated)
	}

	code, cleared := call(t, s, http.MethodPut, "/api/v1/status-pages/"+itoa64(id), statusPageBody(func(b map[string]any) {
		b["clearPassword"] = true
	}))
	if code != http.StatusOK || cleared["hasPassword"] != false {
		t.Fatalf("clear = %d %v", code, cleared)
	}
}

func TestStatusPageLogoUpload(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	_, created := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(nil))
	id := int64(created["id"].(float64))
	path := "/api/v1/status-pages/" + itoa64(id) + "/logo"

	png := []byte("\x89PNG\r\n\x1a\n" + "not really a png but enough to sniff")
	if code, body := upload(t, s, path, png); code != http.StatusOK || body["hasLogo"] != true {
		t.Fatalf("upload = %d %v", code, body)
	}

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("fetch logo = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Errorf("logo csp = %q", got)
	}

	if code, body := upload(t, s, path, []byte("just some text")); code != http.StatusBadRequest {
		t.Errorf("a non-image upload = %d %v, want 400", code, body)
	}

	if code, _ := call(t, s, http.MethodDelete, path, nil); code != http.StatusNoContent {
		t.Fatalf("delete logo = %d", code)
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("logo after delete = %d, want 404", rec.Code)
	}
}

func TestStatusPageRoutesNeedASession(t *testing.T) {
	s := newDevAuthServer(t, true, false)
	if code, _ := call(t, s, http.MethodGet, "/api/v1/status-pages", nil); code != http.StatusUnauthorized {
		t.Errorf("list without a session = %d, want 401", code)
	}
}

func upload(t *testing.T, s *Server, path string, payload []byte) (int, map[string]any) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, err := writer.CreateFormFile("logo", "logo.png")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, path, &buffer)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	out := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode upload: %v (%s)", err, rec.Body.String())
		}
	}
	return rec.Code, out
}

func itoa64(value int64) string {
	return strconv.FormatInt(value, 10)
}

func TestAnnouncementCrud(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	_, created := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(nil))
	pageID := int64(created["id"].(float64))
	base := "/api/v1/status-pages/" + itoa64(pageID) + "/incidents"

	code, announcement := call(t, s, http.MethodPost, base, map[string]any{
		"title": "Database upgrade", "content": "**soon**", "style": "warning", "pinned": true, "active": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create = %d (%v)", code, announcement)
	}
	if announcement["pinned"] != true || announcement["style"] != "warning" {
		t.Errorf("announcement = %v", announcement)
	}
	announcementID := int64(announcement["id"].(float64))

	code, updated := call(t, s, http.MethodPut, base+"/"+itoa64(announcementID), map[string]any{
		"title": "Database upgrade", "content": "done", "style": "success", "pinned": false, "active": false,
	})
	if code != http.StatusOK || updated["active"] != false {
		t.Fatalf("update = %d %v", code, updated)
	}

	code, _ = callRaw(t, s, http.MethodGet, base, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}

	if code, _ := call(t, s, http.MethodDelete, base+"/"+itoa64(announcementID), nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := call(t, s, http.MethodPut, base+"/"+itoa64(announcementID), map[string]any{"title": "gone"}); code != http.StatusNotFound {
		t.Errorf("update after delete = %d, want 404", code)
	}
}

func TestAnnouncementValidation(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	_, created := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(nil))
	base := "/api/v1/status-pages/" + itoa64(int64(created["id"].(float64))) + "/incidents"

	for name, body := range map[string]map[string]any{
		"no title":   {"title": "  "},
		"bad style":  {"title": "x", "style": "panic"},
		"long title": {"title": strings.Repeat("x", 201)},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _ := call(t, s, http.MethodPost, base, body); code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", code)
			}
		})
	}
}

func TestMaintenanceCrud(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	monitorID := seedMonitor(t, s, "api")
	_, page := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(nil))
	pageID := int64(page["id"].(float64))

	code, created := call(t, s, http.MethodPost, "/api/v1/maintenances", map[string]any{
		"title": "Upgrade", "strategy": "manual", "active": true,
		"monitorIds": []any{monitorID}, "statusPageIds": []any{pageID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create = %d (%v)", code, created)
	}
	if created["running"] != true {
		t.Errorf("a manual window that is active must be running: %v", created)
	}
	id := int64(created["id"].(float64))

	code, updated := call(t, s, http.MethodPut, "/api/v1/maintenances/"+itoa64(id), map[string]any{
		"title": "Upgrade", "strategy": "manual", "active": false,
	})
	if code != http.StatusOK || updated["running"] != false {
		t.Fatalf("update = %d %v", code, updated)
	}

	if code, _ := call(t, s, http.MethodDelete, "/api/v1/maintenances/"+itoa64(id), nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
}

// The console sends an empty window as null, and reads it back as absent.
func TestMaintenanceWithoutWindow(t *testing.T) {
	s := newDevAuthServer(t, true, true)

	code, created := call(t, s, http.MethodPost, "/api/v1/maintenances", map[string]any{
		"title": "Upgrade", "strategy": "manual", "active": true,
		"startAt": nil, "endAt": nil,
	})
	if code != http.StatusCreated {
		t.Fatalf("create = %d (%v)", code, created)
	}
	if _, ok := created["startAt"]; ok {
		t.Errorf("a window without a start must not report one: %v", created)
	}
}

func TestMaintenanceValidation(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	monitorID := seedMonitor(t, s, "api")

	cases := map[string]map[string]any{
		"no title":        {"title": " ", "strategy": "manual"},
		"bad strategy":    {"title": "x", "strategy": "sometimes"},
		"single no times": {"title": "x", "strategy": "single"},
		"weekly no days":  {"title": "x", "strategy": "recurring", "recurrence": "weekly", "windowStart": "01:00", "windowEnd": "02:00", "timezone": "UTC"},
		"bad window":      {"title": "x", "strategy": "recurring", "recurrence": "daily", "windowStart": "25:00", "windowEnd": "02:00", "timezone": "UTC"},
		"bad timezone":    {"title": "x", "strategy": "recurring", "recurrence": "daily", "windowStart": "01:00", "windowEnd": "02:00", "timezone": "Mars/Olympus"},
		"unknown monitor": {"title": "x", "strategy": "manual", "monitorIds": []any{9999}},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if code, _ := call(t, s, http.MethodPost, "/api/v1/maintenances", body); code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", code)
			}
		})
	}

	// A recurring window that is valid must be accepted.
	code, created := call(t, s, http.MethodPost, "/api/v1/maintenances", map[string]any{
		"title": "Nightly", "strategy": "recurring", "active": true, "recurrence": "weekly",
		"weekdays": []any{1, 3}, "windowStart": "01:00", "windowEnd": "03:00", "timezone": "Europe/Berlin",
		"monitorIds": []any{monitorID},
	})
	if code != http.StatusCreated {
		t.Fatalf("valid recurring window = %d (%v)", code, created)
	}
}

// A custom domain answers with its page whatever path the visitor asked for,
// and a host nobody configured falls through to the console.
func TestCustomDomainServesItsPage(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	monitorID := seedMonitor(t, s, "api")

	_, created := call(t, s, http.MethodPost, "/api/v1/status-pages", statusPageBody(func(b map[string]any) {
		b["slug"] = "public"
		b["domains"] = []any{"status.example.com"}
		b["groups"] = []any{map[string]any{"name": "Core", "visible": true, "monitors": []any{
			map[string]any{"monitorId": monitorID},
		}}}
	}))
	if created["id"] == nil {
		t.Fatalf("create page: %v", created)
	}

	renderer := statuspage.New(s.deps.Store, t.TempDir(), statuspage.Options{})
	s.deps.StatusPage = renderer.Handler()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "status.example.com"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>Public status</title>") {
		t.Fatalf("custom domain root = %d %s", rec.Code, rec.Body.String()[:min(len(rec.Body.String()), 200)])
	}

	req = httptest.NewRequest(http.MethodGet, "/data.json", nil)
	req.Host = "status.example.com"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title"`) {
		t.Fatalf("custom domain data = %d", rec.Code)
	}

	// The absolute asset URLs a page links to itself (here the language
	// switcher's script) must be answered on the custom domain too, not
	// rewritten into a doubled slug that misses every route.
	req = httptest.NewRequest(http.MethodGet, "/status/public/switcher.js", nil)
	req.Host = "status.example.com"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data-switcher") {
		t.Fatalf("custom domain switcher script = %d %s", rec.Code, rec.Body.String()[:min(len(rec.Body.String()), 200)])
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "console.example.com"
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "<title>Public status</title>") {
		t.Error("an unknown host must not be answered with a status page")
	}
}
