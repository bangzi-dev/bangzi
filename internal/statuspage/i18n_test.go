package statuspage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestNegotiateLanguage(t *testing.T) {
	cases := []struct {
		header string
		want   Language
	}{
		{"", LanguageEN},
		{"zh-CN,zh;q=0.9,en;q=0.8", LanguageZH},
		{"zh-TW", LanguageZHTW},
		{"zh-HK,zh;q=0.9", LanguageZHTW},
		{"zh-MO", LanguageZHTW},
		{"zh-Hant-TW", LanguageZHTW},
		{"zh-SG", LanguageZH},
		{"ja-JP", LanguageJA},
		{"ja", LanguageJA},
		{"ja;q=0.1,en;q=0.9", LanguageEN},
		{"de;q=0.7,ja;q=0.8", LanguageJA},
		{"pt-BR", LanguagePTBR},
		{"pt", LanguagePTBR},
		{"pt-BR,pt;q=0.9,en;q=0.5", LanguagePTBR},
		{"pt-PT", LanguageEN},
		{"pt-AO", LanguageEN},
		{"pt-AO,pt;q=0.9", LanguagePTBR},
		{"pt;q=0.1,en;q=0.9", LanguageEN},
		{"de-DE", LanguageDE},
		{"de", LanguageDE},
		{"de-AT,de;q=0.9,en;q=0.5", LanguageDE},
		{"de;q=0.1,en;q=0.9", LanguageEN},
		{"fr", LanguageFR},
		{"fr-CA,fr;q=0.9,en;q=0.5", LanguageFR},
		{"fr;q=0.1,en;q=0.9", LanguageEN},
		{"ar-EG", LanguageEN},
		{"en;q=0.9,zh-TW;q=0.8", LanguageEN},
		{"en-US,en;q=0.9", LanguageEN},
		{"fr-FR,fr;q=0.9", LanguageFR},
		{"es-ES", LanguageES},
		{"es", LanguageES},
		{"es-MX,es;q=0.9,en;q=0.5", LanguageES},
		{"es;q=0.1,en;q=0.9", LanguageEN},
		{"ko-KR", LanguageKO},
		{"ko", LanguageKO},
		{"ko;q=0.1,en;q=0.9", LanguageEN},
		{"ru-RU", LanguageRU},
		{"ru", LanguageRU},
		{"ru;q=0.1,en;q=0.9", LanguageEN},
		{"zh;q=0.1,en;q=0.9", LanguageEN},
		{"de;q=0.7,zh;q=0.8", LanguageZH},
		{"*", LanguageEN},
		{";;;q=nope", LanguageEN},
		{"zh;q=0.0", LanguageEN},
	}
	for _, tc := range cases {
		if got := negotiateLanguage(tc.header); got != tc.want {
			t.Errorf("Accept-Language %q = %s, want %s", tc.header, got, tc.want)
		}
	}
}

func TestResolveLanguage(t *testing.T) {
	if got := resolveLanguage("en", "zh-CN"); got != LanguageEN {
		t.Errorf("a pinned page must ignore the visitor, got %s", got)
	}
	if got := resolveLanguage("", "zh-CN"); got != LanguageZH {
		t.Errorf("an unset page follows the visitor, got %s", got)
	}
	if got := resolveLanguage("auto", "zh-CN"); got != LanguageZH {
		t.Errorf("auto follows the visitor, got %s", got)
	}
	if got := resolveLanguage("bad-value", "zh-CN"); got != LanguageZH {
		t.Errorf("an unreadable setting falls back to negotiation, got %s", got)
	}
}

func TestResolveLanguageForRequest(t *testing.T) {
	// An explicit visitor choice beats even a pinned page setting.
	if got := resolveLanguageForRequest("en", "ja", "en"); got != LanguageJA {
		t.Errorf("explicit choice must win over the pinned setting, got %s", got)
	}
	if got := resolveLanguageForRequest("en", " JA ", "en"); got != LanguageJA {
		t.Errorf("explicit choice must be case-insensitive, got %s", got)
	}
	if got := resolveLanguageForRequest("auto", "zh-tw", "en"); got != LanguageZHTW {
		t.Errorf("explicit zh-tw must resolve to the Traditional catalog, got %s", got)
	}
	// Empty, auto, unknown, and unreadable choices fall back to the old rules.
	for _, requested := range []string{"", "auto", " AUTO ", "xx", "ar-EG"} {
		if got := resolveLanguageForRequest("en", requested, "ja"); got != LanguageEN {
			t.Errorf("requested %q must fall back to the pinned setting, got %s", requested, got)
		}
		if got := resolveLanguageForRequest("auto", requested, "ja"); got != LanguageJA {
			t.Errorf("requested %q must fall back to negotiation, got %s", requested, got)
		}
	}
}

func TestParseLanguage(t *testing.T) {
	for _, value := range []string{"auto", "en", "zh", " ZH ", "zh-TW", " ZH-tw ", "ja", " JA ", "pt-BR", " PT-br ", "de", " DE ", "fr", " FR ", "es", " ES ", "ko", " KO ", "ru", " RU "} {
		if _, err := ParseLanguage(value); err != nil {
			t.Errorf("%q should be accepted: %v", value, err)
		}
	}
	if _, err := ParseLanguage("ar"); err == nil {
		t.Error("an unavailable language must be rejected")
	}
}

// A key the template asks for but the catalog does not carry would render as the
// key itself in front of a customer.
func TestCatalogCoversEveryTemplateString(t *testing.T) {
	keyPattern := regexp.MustCompile(`\$\.Text\s+"([A-Za-z0-9]+)"|statusKey`)
	if !keyPattern.MatchString(defaultTemplate) {
		t.Fatal("the template scanning regexp no longer matches the template")
	}

	used := map[string]bool{"statusKey": false}
	for _, match := range regexp.MustCompile(`\$\.Text\s+"([A-Za-z0-9]+)"`).FindAllStringSubmatch(defaultTemplate, -1) {
		used[match[1]] = true
	}
	// The status words are reached through statusKey, so they are in the
	// catalog without appearing as literals; poweredBy is likewise reached
	// through the PoweredBy method, which inserts the brand link.
	// languageAuto never appears in the template either: languageOptions
	// labels the switcher's auto entry from the current catalog in Go.
	for _, key := range []string{"statusUp", "statusDown", "statusDegraded", "statusPending", "statusMaintenance", "statusPaused", "poweredBy", "languageAuto"} {
		used[key] = true
	}

	for _, language := range Languages() {
		if language == LanguageAuto {
			continue
		}
		for key := range used {
			if key == "statusKey" {
				continue
			}
			if _, ok := catalog[language][key]; !ok {
				t.Errorf("language %s is missing %q", language, key)
			}
		}
	}
	// And the catalog carries nothing the template cannot use, so a removed
	// string does not linger as a dead translation.
	for key := range catalog[LanguageEN] {
		if !used[key] {
			t.Errorf("catalog key %q is not used by the template", key)
		}
	}
}

func fetchWithLanguage(t *testing.T, handler http.Handler, path, acceptLanguage string) (string, int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if acceptLanguage != "" {
		req.Header.Set("Accept-Language", acceptLanguage)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Body.String(), rec.Code
}

func fetchWithRaw(t *testing.T, handler http.Handler, path, acceptLanguage string, cookies ...*http.Cookie) (*httptest.ResponseRecorder, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if acceptLanguage != "" {
		req.Header.Set("Accept-Language", acceptLanguage)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec, rec.Body.String()
}

func TestPageLanguageSwitcher(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "auto", nil)
	f.page(t, "pinned", func(p *model.StatusPage) { p.Language = "en" })

	// An explicit ?lang=ja beats an English Accept-Language, renders the
	// switcher with ja selected, and is remembered in a cookie.
	rec, body := fetchWithRaw(t, f.handler, "/status/auto?lang=ja", "en-US,en;q=0.9")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(body, `lang="ja"`) || !strings.Contains(body, "すべてのシステムが正常に稼働しています") {
		t.Errorf("?lang=ja should render Japanese: %s", body[:min(len(body), 1200)])
	}
	// The switcher is a disclosure of plain links: no form, no script, so
	// it works exactly the same with JavaScript off.
	if !strings.Contains(body, `<details class="status-languages-details">`) {
		t.Errorf("the language switcher should render as a disclosure: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "<form") || strings.Contains(body, "<script") {
		t.Errorf("the switcher should need neither a form nor a script: %s", body[:min(len(body), 1200)])
	}
	if !strings.Contains(body, `<a href="?lang=ja" lang="ja" aria-current="true">日本語</a>`) {
		t.Errorf("the current language should be marked current: %s", body[:min(len(body), 1200)])
	}
	// All ten switchable languages are offered, each under its own name.
	for _, option := range []string{
		`<a href="?lang=en" lang="en">English</a>`,
		`<a href="?lang=zh" lang="zh">简体中文</a>`,
		`<a href="?lang=zh-TW" lang="zh-TW">繁體中文（台灣）</a>`,
		`<a href="?lang=pt-BR" lang="pt-BR">Português (Brasil)</a>`,
		`<a href="?lang=de" lang="de">Deutsch</a>`,
		`<a href="?lang=fr" lang="fr">Français</a>`,
		`<a href="?lang=es" lang="es">Español</a>`,
		`<a href="?lang=ko" lang="ko">한국어</a>`,
		`<a href="?lang=ru" lang="ru">Русский</a>`,
	} {
		if !strings.Contains(body, option) {
			t.Errorf("the switcher is missing %s", option)
		}
	}
	// The switcher leads with auto, labelled in the language this response
	// renders in (Japanese here), ahead of every concrete language.
	if !strings.Contains(body, `<a href="?lang=auto" lang="auto">ブラウザに合わせる</a>`) {
		t.Errorf("the switcher should offer auto back to the browser language: %s", body[:min(len(body), 1200)])
	}
	if auto, en := strings.Index(body, `href="?lang=auto"`), strings.Index(body, `href="?lang=en"`); auto < 0 || en < 0 || auto > en {
		t.Errorf("auto should precede the concrete languages in the switcher")
	}
	cookie := ""
	for _, raw := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(raw, "bangzi_status_lang=ja") {
			cookie = raw
		}
	}
	if cookie == "" {
		t.Errorf("an explicit choice must be remembered: %v", rec.Header().Values("Set-Cookie"))
	}
	if !strings.Contains(cookie, "Path=/") || !strings.Contains(cookie, "Max-Age=") || !strings.Contains(cookie, "HttpOnly") {
		t.Errorf("the language cookie should be long-lived and site-wide: %s", cookie)
	}
	if vary := rec.Header().Get("Vary"); !strings.Contains(vary, "Accept-Language") || !strings.Contains(vary, "Cookie") {
		t.Errorf("the response must declare its language inputs: %q", vary)
	}
	if policy := rec.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "form-action 'none'") || strings.Contains(policy, "script-src") {
		t.Errorf("a page without analytics must allow neither forms nor scripts: %q", policy)
	}

	// The remembered cookie alone keeps the page in Japanese on the next
	// visit, without any query parameter, and is not refreshed on the way.
	rec, body = fetchWithRaw(t, f.handler, "/status/auto", "en-US,en;q=0.9",
		&http.Cookie{Name: "bangzi_status_lang", Value: "ja"})
	if !strings.Contains(body, `lang="ja"`) || !strings.Contains(body, "すべてのシステムが正常に稼働しています") {
		t.Errorf("the cookie should keep the page Japanese: %s", body[:min(len(body), 1200)])
	}
	for _, raw := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(raw, "bangzi_status_lang=") {
			t.Errorf("a cookie-only visit must not rewrite the remembered choice: %s", raw)
		}
	}

	// ?lang=auto hands the choice back: it ignores the remembered cookie for
	// this request and clears it, so later visits negotiate again. On a
	// pinned page that means returning to the pinned language.
	cleared := func(rec *httptest.ResponseRecorder) bool {
		for _, raw := range rec.Header().Values("Set-Cookie") {
			if strings.HasPrefix(raw, "bangzi_status_lang=;") && strings.Contains(raw, "Max-Age=0") {
				return true
			}
		}
		return false
	}
	rec, body = fetchWithRaw(t, f.handler, "/status/auto?lang=auto", "en-US,en;q=0.9",
		&http.Cookie{Name: "bangzi_status_lang", Value: "ja"})
	if !strings.Contains(body, `lang="en"`) || !strings.Contains(body, "All systems operational") {
		t.Errorf("?lang=auto should ignore the remembered cookie: %s", body[:min(len(body), 1200)])
	}
	if !cleared(rec) {
		t.Errorf("?lang=auto should clear the remembered choice: %v", rec.Header().Values("Set-Cookie"))
	}
	rec, body = fetchWithRaw(t, f.handler, "/status/pinned?lang=auto", "ja-JP",
		&http.Cookie{Name: "bangzi_status_lang", Value: "ja"})
	if !strings.Contains(body, `lang="en"`) || !strings.Contains(body, "All systems operational") {
		t.Errorf("?lang=auto on a pinned page should return to the pinned language: %s", body[:min(len(body), 1200)])
	}
	if !cleared(rec) {
		t.Errorf("?lang=auto on a pinned page should clear the remembered choice: %v", rec.Header().Values("Set-Cookie"))
	}

	// An explicit choice also beats a page pinned to English, while the
	// pinned page without a choice stays English.
	_, body = fetchWithRaw(t, f.handler, "/status/pinned?lang=ja", "")
	if !strings.Contains(body, `lang="ja"`) {
		t.Errorf("an explicit choice should override a pinned page: %s", body[:min(len(body), 1200)])
	}
	_, body = fetchWithRaw(t, f.handler, "/status/pinned", "ja-JP")
	if !strings.Contains(body, `lang="en"`) || !strings.Contains(body, "All systems operational") {
		t.Errorf("a pinned page without a choice should stay English: %s", body[:min(len(body), 1200)])
	}

	// An unreadable choice is ignored and not remembered.
	rec, body = fetchWithRaw(t, f.handler, "/status/auto?lang=xx", "ja-JP,ja;q=0.9")
	if !strings.Contains(body, `lang="ja"`) {
		t.Errorf("an unreadable choice should fall back to negotiation: %s", body[:min(len(body), 1200)])
	}
	for _, raw := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(raw, "bangzi_status_lang=") {
			t.Errorf("an unreadable choice must not be remembered: %s", raw)
		}
	}

	// A history cursor rides along in the switcher links, so switching
	// language does not jump back to the newest incidents.
	before := "2026-01-02T15%3A04%3A05Z"
	_, body = fetchWithRaw(t, f.handler, "/status/auto?before="+before, "en-US")
	if !strings.Contains(body, `href="?before=2026-01-02T15%3A04%3A05Z&amp;lang=en"`) {
		t.Errorf("the switcher should carry the history cursor: %s", body[:min(len(body), 1200)])
	}

	// The footer credit puts the brand link where each language's word
	// order wants it, so no language repeats the brand, truncates its
	// sentence, or is left rendering the English one.
	brandLink := `<a href="https://github.com/bangzi-dev/bangzi" rel="noopener noreferrer">Bangzi</a>`
	for lang, want := range map[string]string{
		"en":    "Powered by " + brandLink,
		"zh":    "由 " + brandLink + " 提供",
		"zh-TW": "由 " + brandLink + " 提供",
		"ja":    brandLink + " によって提供",
		"pt-BR": "Desenvolvido por " + brandLink,
		"ko":    brandLink + " 제공",
	} {
		_, body = fetchWithRaw(t, f.handler, "/status/auto?lang="+lang, "")
		if !strings.Contains(body, want) {
			t.Errorf("the %s footer credit should read %s: %s", lang, want, body[:min(len(body), 1200)])
		}
		if strings.Contains(body, "%s") {
			t.Errorf("the %s footer credit leaked its placeholder", lang)
		}
	}

	// The JSON document follows the same choice and exposes the same
	// switcher list, and it declares the same cache inputs and remembers
	// the choice just like the HTML page.
	rec, body = fetchWithRaw(t, f.handler, "/status/auto/data.json?lang=ja", "en-US")
	if !strings.Contains(body, `"lang":"ja"`) {
		t.Errorf("data.json should report the chosen language: %s", body[:min(len(body), 800)])
	}
	if !strings.Contains(body, `"languages":[`) || !strings.Contains(body, `"code":"ja","name":"日本語","current":true`) {
		t.Errorf("data.json should expose the switcher options: %s", body[:min(len(body), 800)])
	}
	if vary := rec.Header().Get("Vary"); !strings.Contains(vary, "Accept-Language") || !strings.Contains(vary, "Cookie") {
		t.Errorf("data.json must declare its language inputs: %q", vary)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("data.json must not be stored by shared caches: %q", cc)
	}
	remembered := false
	for _, raw := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(raw, "bangzi_status_lang=ja") {
			remembered = true
		}
	}
	if !remembered {
		t.Errorf("data.json should remember an explicit choice like the page does: %v", rec.Header().Values("Set-Cookie"))
	}
}

func TestPageLanguageCacheIsPerLanguage(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "auto", nil)

	_, japanese := fetchWithRaw(t, f.handler, "/status/auto?lang=ja", "")
	_, english := fetchWithRaw(t, f.handler, "/status/auto", "en-US,en;q=0.9")
	if !strings.Contains(japanese, `lang="ja"`) {
		t.Fatalf("the Japanese render should be Japanese: %s", japanese[:min(len(japanese), 400)])
	}
	if !strings.Contains(english, `lang="en"`) || !strings.Contains(english, "All systems operational") {
		t.Errorf("the default render must not reuse the Japanese cache entry: %s", english[:min(len(english), 1200)])
	}
}

// An explicit ?lang= render stamps the choice into its history links, a
// cookie-only render does not; the cache must keep the two documents apart
// whichever of them arrives first.
func TestPageLanguageCacheSeparatesExplicitChoice(t *testing.T) {
	seedHistory := func(t *testing.T, f *fixture) {
		t.Helper()
		ctx := context.Background()
		now := time.Now().UTC()
		for i := 0; i < historyPageSize+2; i++ {
			started := now.Add(-time.Duration(i+1) * time.Hour)
			id, err := f.store.CreateIncident(ctx, model.Incident{
				MonitorID: f.monitorID, ProbeID: model.LocalProbeID, StartedAt: started, LastError: "timeout",
			})
			if err != nil {
				t.Fatalf("create incident: %v", err)
			}
			if err := f.store.ResolveIncident(ctx, id, started.Add(time.Minute)); err != nil {
				t.Fatalf("resolve incident: %v", err)
			}
		}
	}

	f := newFixture(t, false)
	f.page(t, "auto", nil)
	seedHistory(t, f)
	_, explicit := fetchWithRaw(t, f.handler, "/status/auto?lang=ja", "")
	if !strings.Contains(explicit, "&amp;lang=ja") {
		t.Fatalf("an explicit render should stamp the choice into its older link: %s", explicit[:min(len(explicit), 1200)])
	}
	_, remembered := fetchWithRaw(t, f.handler, "/status/auto", "", &http.Cookie{Name: "bangzi_status_lang", Value: "ja"})
	if strings.Contains(remembered, "&amp;lang=ja") {
		t.Errorf("a cookie-only render must not inherit the explicit render's older link from the cache")
	}

	// Reverse order, fresh cache: the cookie render arrives first.
	g := newFixture(t, false)
	g.page(t, "auto", nil)
	seedHistory(t, g)
	fetchWithRaw(t, g.handler, "/status/auto", "", &http.Cookie{Name: "bangzi_status_lang", Value: "ja"})
	_, explicit = fetchWithRaw(t, g.handler, "/status/auto?lang=ja", "")
	if !strings.Contains(explicit, "&amp;lang=ja") {
		t.Errorf("an explicit render must stamp its older link even when a cookie render filled the cache first")
	}
}

// With analytics configured, the page policy must carry exactly one
// script-src directive for the provider: browsers honour only the first
// directive of a kind, so a second one would silently shadow the first.
func TestPagePolicyMergesAnalyticsIntoOneScriptSrc(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "umami", func(p *model.StatusPage) {
		p.AnalyticsType = "umami"
		p.AnalyticsID = "site-1"
		p.AnalyticsScriptURL = "https://analytics.example.com/script.js"
	})

	rec, _ := fetchWithRaw(t, f.handler, "/status/umami", "")
	policy := rec.Header().Get("Content-Security-Policy")
	var scriptSrc []string
	for _, directive := range strings.Split(policy, ";") {
		if strings.HasPrefix(strings.TrimSpace(directive), "script-src") {
			scriptSrc = append(scriptSrc, directive)
		}
	}
	if len(scriptSrc) != 1 {
		t.Fatalf("the policy must carry one script-src directive: %q", policy)
	}
	if !strings.Contains(scriptSrc[0], "'self'") || !strings.Contains(scriptSrc[0], "https://analytics.example.com") {
		t.Errorf("the merged script-src must allow the provider: %q", policy)
	}
	if strings.Count(scriptSrc[0], "'self'") != 1 {
		t.Errorf("the merged script-src must not repeat a source: %q", policy)
	}
	if strings.Contains(scriptSrc[0], "'unsafe-inline'") {
		t.Errorf("a provider that needs no inline script must not be granted one: %q", policy)
	}
}

func TestPageLanguageFollowsTheVisitor(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "auto", nil)
	f.page(t, "pinned", func(p *model.StatusPage) { p.Language = "en" })

	body, code := fetchWithLanguage(t, f.handler, "/status/auto", "zh-CN,zh;q=0.9")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="zh"`) {
		t.Errorf("the html element should declare zh: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "所有系统运行正常") {
		t.Errorf("the banner should be Chinese: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}

	body, code = fetchWithLanguage(t, f.handler, "/status/pinned", "zh-CN,zh;q=0.9")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="en"`) || !strings.Contains(body, "All systems operational") {
		t.Errorf("a pinned page must stay English: %s", body[:min(len(body), 1200)])
	}

	body, _ = fetchWithLanguage(t, f.handler, "/status/auto", "")
	if !strings.Contains(body, `lang="en"`) || !strings.Contains(body, "All systems operational") {
		t.Errorf("no header must fall back to English: %s", body[:min(len(body), 1200)])
	}

	// A Traditional-Chinese visitor must get the Traditional catalog, in
	// Taiwan terms, never the Simplified one.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "zh-HK,zh;q=0.9")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="zh-TW"`) {
		t.Errorf("the html element should declare zh-TW: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "所有系統運行正常") {
		t.Errorf("the banner should be Traditional Chinese: %s", body[:min(len(body), 1200)])
	}
	if !strings.Contains(body, "監控項目") && !strings.Contains(body, "尚無資料") {
		t.Errorf("the page should use Taiwan terms: %s", body[:min(len(body), 1200)])
	}

	// A Brazilian-Portuguese visitor must get the Brazilian catalog.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "pt-BR,pt;q=0.9,en;q=0.5")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="pt-BR"`) {
		t.Errorf("the html element should declare pt-BR: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "Todos os sistemas operacionais") {
		t.Errorf("the banner should be Brazilian Portuguese: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}

	// A European-Portuguese visitor must get the English fallback, never
	// Brazilian wording.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "pt-PT")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="en"`) || !strings.Contains(body, "All systems operational") {
		t.Errorf("a European tag must fall back to English: %s", body[:min(len(body), 1200)])
	}

	// A German visitor must get the German catalog.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "de-DE,de;q=0.9,en;q=0.5")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="de"`) {
		t.Errorf("the html element should declare de: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "Alle Systeme sind in Betrieb") {
		t.Errorf("the banner should be German: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}

	// A French visitor must get the French catalog.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "fr-FR,fr;q=0.9,en;q=0.5")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="fr"`) {
		t.Errorf("the html element should declare fr: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "Tous les systèmes sont opérationnels") {
		t.Errorf("the banner should be French: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}

	// A Japanese visitor must get the Japanese catalog, never a fallback.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "ja-JP,ja;q=0.9,en;q=0.5")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="ja"`) {
		t.Errorf("the html element should declare ja: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "すべてのシステムが正常に稼働しています") {
		t.Errorf("the banner should be Japanese: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}

	// A Spanish visitor must get the Spanish catalog.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "es-ES,es;q=0.9,en;q=0.5")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="es"`) {
		t.Errorf("the html element should declare es: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "Todos los sistemas están operativos") {
		t.Errorf("the banner should be Spanish: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}

	// A Korean visitor must get the Korean catalog.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "ko-KR,ko;q=0.9,en;q=0.5")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="ko"`) {
		t.Errorf("the html element should declare ko: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "모든 시스템이 정상 작동 중이에요") {
		t.Errorf("the banner should be Korean: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}

	// A Russian visitor must get the Russian catalog.
	body, code = fetchWithLanguage(t, f.handler, "/status/auto", "ru-RU,ru;q=0.9,en;q=0.5")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, `lang="ru"`) {
		t.Errorf("the html element should declare ru: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, "Все системы работают нормально") {
		t.Errorf("the banner should be Russian: %s", body[:min(len(body), 1200)])
	}
	if strings.Contains(body, "All systems operational") {
		t.Errorf("no English banner should remain: %s", body[:min(len(body), 1200)])
	}
}
