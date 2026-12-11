package statuspage

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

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
	// catalog without appearing as literals.
	for _, key := range []string{"statusUp", "statusDown", "statusDegraded", "statusPending", "statusMaintenance", "statusPaused"} {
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
