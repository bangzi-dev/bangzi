package statuspage

import (
	"fmt"
	"strconv"
	"strings"
)

// A public status page is read by customers, not by engineers, so its strings
// are translated on the server: the page has to work with JavaScript disabled,
// which rules out sharing the console's TypeScript dictionary.

// Language is the language a page is rendered in.
type Language string

// The languages a status page can be pinned to.
const (
	LanguageAuto Language = "auto"
	LanguageEN   Language = "en"
	LanguageZH   Language = "zh"
)

// Languages lists the values the console offers for a page, "auto" first.
func Languages() []Language {
	return []Language{LanguageAuto, LanguageEN, LanguageZH}
}

// ParseLanguage validates a stored or submitted language setting.
func ParseLanguage(value string) (Language, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return LanguageAuto, nil
	}
	for _, language := range Languages() {
		if string(language) == trimmed {
			return language, nil
		}
	}
	return "", fmt.Errorf("language %q must be auto, en or zh", value)
}

// resolveLanguage decides what a page renders in: the page's own setting wins,
// and "auto" follows the visitor's Accept-Language header.
func resolveLanguage(setting string, acceptLanguage string) Language {
	language, err := ParseLanguage(setting)
	if err != nil || language == LanguageAuto {
		return negotiateLanguage(acceptLanguage)
	}
	return language
}

// negotiateLanguage reads an Accept-Language header. A malformed header is not
// an error: it simply falls back to English, which is the base language.
func negotiateLanguage(header string) Language {
	best, bestQ := LanguageEN, 0.0
	for _, part := range strings.Split(header, ",") {
		tag, q := parseLanguageRange(part)
		if tag == "" || q <= bestQ {
			continue
		}
		// A qualified tag gets its chance against the base language of the same
		// family: zh-CN and zh-TW both land on zh.
		base := strings.ToLower(strings.SplitN(tag, "-", 2)[0])
		if base == string(LanguageZH) || base == string(LanguageEN) {
			best, bestQ = Language(base), q
		}
	}
	return best
}

// parseLanguageRange splits one Accept-Language element into its tag and
// quality. Anything unreadable is ignored.
func parseLanguageRange(part string) (string, float64) {
	part = strings.TrimSpace(part)
	if part == "" {
		return "", 0
	}
	fields := strings.Split(part, ";")
	tag := strings.TrimSpace(fields[0])
	q := 1.0
	for _, field := range fields[1:] {
		key, value, ok := strings.Cut(strings.TrimSpace(field), "=")
		if !ok || strings.TrimSpace(key) != "q" {
			continue
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return "", 0
		}
		q = parsed
	}
	if tag == "" || tag == "*" {
		return "", q
	}
	return tag, q
}

// messages is one language's catalog. Values may carry fmt verbs, so a
// translation can put the number where its grammar wants it.
type messages map[string]string

var catalog = map[Language]messages{
	LanguageEN: {
		"bannerDown":        "Some systems are down",
		"bannerMaintenance": "Maintenance in progress",
		"bannerPending":     "Checking systems",
		"bannerEmpty":       "No monitors on this page yet",
		"bannerUp":          "All systems operational",
		"updated":           "Updated",
		"skipToContent":     "Skip to content",
		"scheduled":         "Scheduled maintenance",
		"ongoing":           "Ongoing incidents",
		"past":              "Past incidents",
		"older":             "Older incidents",
		"downFor":           "Down for",
		"started":           "started",
		"lasted":            "lasted",
		"uptime24h":         "%s uptime over the last 24 hours",
		"noData":            "no data yet",
		"certificate":       "Certificate",
		"domain":            "Domain",
		"certExpiredDays":   "expired %d days ago",
		"certExpiresInDays": "expires in %d day(s)",
		"poweredBy":         "Powered by",
		"refreshedEvery":    "Refreshed every %ds",
		"statusUp":          "up",
		"statusDown":        "down",
		"statusDegraded":    "degraded",
		"statusPending":     "pending",
		"statusMaintenance": "maintenance",
		"statusPaused":      "paused",
	},
	LanguageZH: {
		"bannerDown":        "部分系统不可用",
		"bannerMaintenance": "维护进行中",
		"bannerPending":     "正在检查系统",
		"bannerEmpty":       "这个页面还没有监控项",
		"bannerUp":          "所有系统运行正常",
		"updated":           "更新于",
		"skipToContent":     "跳到主要内容",
		"scheduled":         "计划维护",
		"ongoing":           "持续中的故障",
		"past":              "历史故障",
		"older":             "更早的故障",
		"downFor":           "已故障",
		"started":           "开始于",
		"lasted":            "持续",
		"uptime24h":         "过去 24 小时可用率 %s",
		"noData":            "暂无数据",
		"certificate":       "证书",
		"domain":            "域名",
		"certExpiredDays":   "已于 %d 天前过期",
		"certExpiresInDays": "将在 %d 天后到期",
		"poweredBy":         "由 Bangzi 提供",
		"refreshedEvery":    "每 %d 秒刷新",
		"statusUp":          "正常",
		"statusDown":        "故障",
		"statusDegraded":    "降级",
		"statusPending":     "待定",
		"statusMaintenance": "维护中",
		"statusPaused":      "已暂停",
	},
}

// translations is embedded in pageData so a template can call Text: a method is
// callable from a template, a function-valued field is not.
type translations struct{ language Language }

// Text is the catalog lookup a template makes.
func (t translations) Text(key string, args ...any) string {
	return t.language.text(key, args...)
}

// text looks a message up, falling back to the base language and then to the
// key itself, so a missing translation is visible rather than blank.
func (l Language) text(key string, args ...any) string {
	value, ok := catalog[l][key]
	if !ok {
		value, ok = catalog[LanguageEN][key]
	}
	if !ok {
		return key
	}
	if len(args) == 0 {
		return value
	}
	return fmt.Sprintf(value, args...)
}
