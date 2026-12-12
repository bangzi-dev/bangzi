package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func appListingBody(mutate func(map[string]any)) map[string]any {
	body := map[string]any{
		"name":           "Aurora Notes",
		"tagline":        "A calm notes app for HarmonyOS",
		"description":    strings.Repeat("A calm notes app for HarmonyOS phones and tablets. ", 8),
		"developer":      "Aurora Studio",
		"videoUrl":       "",
		"website":        "https://aurora.example.com",
		"appgalleryUrl":  "",
		"pricing":        "freemium",
		"languages":      []any{"English", "Chinese"},
		"devices":        []any{"phone", "tablet"},
		"isOpenSource":   false,
		"githubUrl":      "",
		"worksOffline":   true,
		"discountOffer":  "",
		"discountCode":   "",
		"discountEndsOn": "",
		"badgeEnabled":   true,
		"badgeTheme":     "auto",
		"categoryIds":    []any{},
		"mainCategoryId": float64(0),
		"alternativeIds": []any{},
		"socialLinks":    []any{},
	}
	if mutate != nil {
		mutate(body)
	}
	return body
}

// appCategoryIDs returns the first two seeded category ids, in picker order.
func appCategoryIDs(t *testing.T, s *Server) []int64 {
	t.Helper()
	code, raw := callRaw(t, s, http.MethodGet, "/api/v1/app-categories", nil)
	if code != http.StatusOK {
		t.Fatalf("list categories = %d: %s", code, raw)
	}
	var categories []map[string]any
	if err := json.Unmarshal(raw, &categories); err != nil {
		t.Fatalf("decode categories: %v", err)
	}
	if len(categories) < 2 {
		t.Fatalf("seeded categories = %d, want at least 2", len(categories))
	}
	ids := make([]int64, 0, 2)
	for _, category := range categories[:2] {
		ids = append(ids, int64(category["id"].(float64)))
	}
	return ids
}

func pngOf(width, height int) []byte {
	var buffer bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if err := png.Encode(&buffer, img); err != nil {
		panic(err)
	}
	return buffer.Bytes()
}

func uploadAppFile(t *testing.T, s *Server, path, field string, payload []byte) (int, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(field, field+".png")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(payload); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode upload response: %v (%s)", err, rec.Body.String())
		}
	}
	return rec.Code, out
}

func TestCreateAppListingDraftAndSlug(t *testing.T) {
	s := newDevAuthServer(t, true, true)

	code, body := call(t, s, http.MethodPost, "/api/v1/apps", appListingBody(func(m map[string]any) {
		m["name"] = "Aurora Notes 2.0!"
		m["tagline"] = ""
		m["description"] = "short"
	}))
	if code != http.StatusCreated {
		t.Fatalf("create = %d: %v", code, body)
	}
	if body["slug"] != "aurora-notes-2-0" {
		t.Errorf("slug = %v, want aurora-notes-2-0", body["slug"])
	}
	if body["status"] != "draft" {
		t.Errorf("status = %v, want draft", body["status"])
	}
	sections := body["sections"].(map[string]any)
	if sections["about"] != false {
		t.Errorf("short description must leave about incomplete: %v", sections)
	}
	if body["canPublish"] != false {
		t.Error("incomplete draft must not be publishable")
	}

	// A second listing with the same name gets the next free slug.
	code, body = call(t, s, http.MethodPost, "/api/v1/apps", appListingBody(func(m map[string]any) {
		m["name"] = "Aurora Notes 2.0!"
	}))
	if code != http.StatusCreated {
		t.Fatalf("second create = %d: %v", code, body)
	}
	if body["slug"] != "aurora-notes-2-0-2" {
		t.Errorf("second slug = %v, want aurora-notes-2-0-2", body["slug"])
	}
}

func TestCreateAppListingValidation(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	ids := appCategoryIDs(t, s)

	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"name too long", func(m map[string]any) { m["name"] = strings.Repeat("a", 41) }},
		{"tagline too long", func(m map[string]any) { m["tagline"] = strings.Repeat("a", 61) }},
		{"unknown pricing", func(m map[string]any) { m["pricing"] = "weekly" }},
		{"unknown device", func(m map[string]any) { m["devices"] = []any{"fridge"} }},
		{"website not a URL", func(m map[string]any) { m["website"] = "aurora.example.com" }},
		{"video not hosted", func(m map[string]any) { m["videoUrl"] = "https://example.com/clip" }},
		{"github not github", func(m map[string]any) { m["githubUrl"] = "https://example.com/x" }},
		{"offer without code", func(m map[string]any) { m["discountOffer"] = "20% off" }},
		{"code with spaces", func(m map[string]any) {
			m["discountOffer"] = "20% off"
			m["discountCode"] = "MAC BASE"
		}},
		{"ends without offer", func(m map[string]any) { m["discountEndsOn"] = "2026-12-31" }},
		{"too many categories", func(m map[string]any) {
			m["categoryIds"] = []any{float64(ids[0]), float64(ids[1]), float64(ids[0]) + 100, float64(ids[1]) + 100}
		}},
		{"unknown category", func(m map[string]any) { m["categoryIds"] = []any{float64(99999)} }},
		{"main not among categories", func(m map[string]any) {
			m["categoryIds"] = []any{float64(ids[0])}
			m["mainCategoryId"] = float64(ids[1])
		}},
		{"unknown social platform", func(m map[string]any) {
			m["socialLinks"] = []any{map[string]any{"platform": "myspace", "value": "@x"}}
		}},
		{"unknown badge theme", func(m map[string]any) { m["badgeTheme"] = "neon" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := call(t, s, http.MethodPost, "/api/v1/apps", appListingBody(tc.mutate))
			if code != http.StatusBadRequest {
				t.Errorf("create = %d (%v), want 400", code, body)
			}
		})
	}
}

func TestPublishAppListingGatesOnCompleteness(t *testing.T) {
	s := newDevAuthServer(t, true, true)
	ids := appCategoryIDs(t, s)

	// Complete copy, but no categories chosen yet: publish must refuse and
	// name the missing section.
	code, body := call(t, s, http.MethodPost, "/api/v1/apps", appListingBody(nil))
	if code != http.StatusCreated {
		t.Fatalf("create = %d: %v", code, body)
	}
	id := int64(body["id"].(float64))

	code, body = call(t, s, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/publish", id), nil)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("publish incomplete = %d (%v), want 422", code, body)
	}
	if !strings.Contains(body["error"].(string), "media") || !strings.Contains(body["error"].(string), "categories") {
		t.Errorf("publish error should name missing sections, got %v", body["error"])
	}

	// Fill the gaps: categories via update, media via uploads. The icon spec
	// is still enforced; screenshot dimensions are not policed at all.
	code, _ = call(t, s, http.MethodPut, fmt.Sprintf("/api/v1/apps/%d", id), appListingBody(func(m map[string]any) {
		m["categoryIds"] = []any{float64(ids[0]), float64(ids[1])}
		m["mainCategoryId"] = float64(ids[1])
		m["discountOffer"] = "20% off"
		m["discountCode"] = "harmony20"
		m["discountEndsOn"] = "2099-01-01"
		m["socialLinks"] = []any{map[string]any{"platform": "x", "value": "@aurora"}}
	}))
	if code != http.StatusOK {
		t.Fatalf("update = %d", code)
	}

	if code, body := uploadAppFile(t, s, fmt.Sprintf("/api/v1/apps/%d/icon", id), "icon", pngOf(256, 256)); code != http.StatusBadRequest {
		t.Errorf("small icon accepted: %d (%v)", code, body)
	}
	if code, body := uploadAppFile(t, s, fmt.Sprintf("/api/v1/apps/%d/icon", id), "icon", pngOf(1024, 512)); code != http.StatusBadRequest {
		t.Errorf("non-square icon accepted: %d (%v)", code, body)
	}
	if code, body := uploadAppFile(t, s, fmt.Sprintf("/api/v1/apps/%d/icon", id), "icon", pngOf(1024, 1024)); code != http.StatusOK {
		t.Fatalf("good icon = %d (%v)", code, body)
	}
	if code, body := uploadAppFile(t, s, fmt.Sprintf("/api/v1/apps/%d/screenshots", id), "screenshot", pngOf(1200, 900)); code != http.StatusOK {
		t.Errorf("landscape screenshot refused: %d (%v)", code, body)
	}
	code, body = uploadAppFile(t, s, fmt.Sprintf("/api/v1/apps/%d/screenshots", id), "screenshot", pngOf(1080, 2340))
	if code != http.StatusOK {
		t.Fatalf("good screenshot = %d (%v)", code, body)
	}
	if body["canPublish"] != true {
		t.Errorf("listing should be publishable after media: sections=%v", body["sections"])
	}
	if body["discountCode"] != "HARMONY20" {
		t.Errorf("discount code should be uppercased, got %v", body["discountCode"])
	}
	if body["discountActive"] != true {
		t.Error("discount should be active")
	}
	categories := body["categories"].([]any)
	mainCount := 0
	for _, raw := range categories {
		if raw.(map[string]any)["isMain"] == true {
			mainCount++
		}
	}
	if mainCount != 1 {
		t.Errorf("main categories = %d, want exactly 1", mainCount)
	}

	code, body = call(t, s, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/publish", id), nil)
	if code != http.StatusOK {
		t.Fatalf("publish = %d (%v)", code, body)
	}
	if body["status"] != "published" || body["publishedAt"] == nil {
		t.Errorf("published listing = status %v, publishedAt %v", body["status"], body["publishedAt"])
	}

	// An app cannot be an alternative to itself.
	code, _ = call(t, s, http.MethodPut, fmt.Sprintf("/api/v1/apps/%d", id), appListingBody(func(m map[string]any) {
		m["alternativeIds"] = []any{float64(id)}
	}))
	if code != http.StatusBadRequest {
		t.Errorf("self-alternative accepted: %d", code)
	}

	// Screenshots cap at ten: two are uploaded above, eight more fill the
	// listing, and the eleventh is refused.
	for range 8 {
		if code, body := uploadAppFile(t, s, fmt.Sprintf("/api/v1/apps/%d/screenshots", id), "screenshot", pngOf(8, 8)); code != http.StatusOK {
			t.Fatalf("fill screenshot = %d (%v)", code, body)
		}
	}
	if code, _ := uploadAppFile(t, s, fmt.Sprintf("/api/v1/apps/%d/screenshots", id), "screenshot", pngOf(8, 8)); code != http.StatusUnprocessableEntity {
		t.Errorf("eleventh screenshot accepted: %d", code)
	}
}
