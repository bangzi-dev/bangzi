package statuspage

import (
	"fmt"
	"html/template"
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
	LanguageZHTW Language = "zh-TW"
	LanguageJA   Language = "ja"
	LanguagePTBR Language = "pt-BR"
	LanguageDE   Language = "de"
	LanguageFR   Language = "fr"
	LanguageES   Language = "es"
	LanguageKO   Language = "ko"
	LanguageRU   Language = "ru"
)

// Languages lists the values the console offers for a page, "auto" first.
func Languages() []Language {
	return []Language{LanguageAuto, LanguageEN, LanguageZH, LanguageZHTW, LanguageJA, LanguagePTBR, LanguageDE, LanguageFR, LanguageES, LanguageKO, LanguageRU}
}

// ParseLanguage validates a stored or submitted language setting.
func ParseLanguage(value string) (Language, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return LanguageAuto, nil
	}
	// EqualFold, not equality: zh-TW carries its region in capitals, and the
	// lowercased input must still return the canonical constant.
	for _, language := range Languages() {
		if strings.EqualFold(string(language), trimmed) {
			return language, nil
		}
	}
	return "", fmt.Errorf("language %q must be auto, en, zh, zh-TW, ja, pt-BR, de, fr, es, ko or ru", value)
}

// languageNames is how each language names itself, for the visitor-facing
// switcher. It mirrors the console's language list (web/src/lib/i18n.ts);
// a JS-free page cannot share that dictionary, so the names are copied here.
var languageNames = map[Language]string{
	LanguageEN:   "English",
	LanguageZH:   "简体中文",
	LanguageZHTW: "繁體中文（台灣）",
	LanguageJA:   "日本語",
	LanguagePTBR: "Português (Brasil)",
	LanguageDE:   "Deutsch",
	LanguageFR:   "Français",
	LanguageES:   "Español",
	LanguageKO:   "한국어",
	LanguageRU:   "Русский",
}

// resolveLanguageForRequest decides what one request renders in. An explicit
// visitor choice (?lang= or the remembered cookie) wins over the page's own
// setting, so a visitor can always leave the language an operator pinned;
// anything unreadable falls back to the setting-based resolution.
func resolveLanguageForRequest(setting, requested, acceptLanguage string) Language {
	if language, err := ParseLanguage(requested); err == nil && language != LanguageAuto {
		return language
	}
	return resolveLanguage(setting, acceptLanguage)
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
		// family: zh-CN lands on zh, while zh-TW, zh-HK and zh-MO land on the
		// Traditional catalog. The two scripts must never share a fallback.
		lower := strings.ToLower(tag)
		parts := strings.Split(lower, "-")
		base := parts[0]
		region := ""
		if len(parts) > 1 {
			region = parts[1]
		}
		switch {
		case base == "zh" && (region == "tw" || region == "hk" || region == "mo" || strings.Contains(lower, "hant")):
			best, bestQ = LanguageZHTW, q
		case base == "zh":
			best, bestQ = LanguageZH, q
		case base == "ja":
			best, bestQ = LanguageJA, q
		case base == "pt" && (region == "" || region == "br"):
			best, bestQ = LanguagePTBR, q
		case base == "de":
			best, bestQ = LanguageDE, q
		case base == "fr":
			best, bestQ = LanguageFR, q
		case base == "es":
			best, bestQ = LanguageES, q
		case base == "ko":
			best, bestQ = LanguageKO, q
		case base == "ru":
			best, bestQ = LanguageRU, q
		case base == "en":
			best, bestQ = LanguageEN, q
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
		"poweredBy":         "Powered by %s",
		"refreshedEvery":    "Refreshed every %ds",
		"statusUp":          "up",
		"statusDown":        "down",
		"statusDegraded":    "degraded",
		"statusPending":     "pending",
		"statusMaintenance": "maintenance",
		"statusPaused":      "paused",
		"language":          "Language",
		"languageAuto":      "Auto (browser)",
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
		"poweredBy":         "由 %s 提供",
		"refreshedEvery":    "每 %d 秒刷新",
		"statusUp":          "正常",
		"statusDown":        "故障",
		"statusDegraded":    "降级",
		"statusPending":     "待定",
		"statusMaintenance": "维护中",
		"statusPaused":      "已暂停",
		"language":          "语言",
		"languageAuto":      "自动（浏览器）",
	},
	LanguageZHTW: {
		"bannerDown":        "部分系統不可用",
		"bannerMaintenance": "維護進行中",
		"bannerPending":     "偵測系統中",
		"bannerEmpty":       "這個頁面還沒有監控項目",
		"bannerUp":          "所有系統運行正常",
		"updated":           "更新於",
		"skipToContent":     "跳到主要內容",
		"scheduled":         "排定的維護",
		"ongoing":           "進行中的故障",
		"past":              "過去的故障",
		"older":             "更早的故障",
		"downFor":           "已故障",
		"started":           "開始於",
		"lasted":            "持續",
		"uptime24h":         "過去 24 小時可用率 %s",
		"noData":            "尚無資料",
		"certificate":       "憑證",
		"domain":            "網域",
		"certExpiredDays":   "已於 %d 天前過期",
		"certExpiresInDays": "將在 %d 天後到期",
		"poweredBy":         "由 %s 提供",
		"refreshedEvery":    "每 %d 秒重新整理",
		"statusUp":          "正常",
		"statusDown":        "故障",
		"statusDegraded":    "降級",
		"statusPending":     "待偵測",
		"statusMaintenance": "維護中",
		"statusPaused":      "已暫停",
		"language":          "語言",
		"languageAuto":      "自動（瀏覽器）",
	},
	LanguageJA: {
		"bannerDown":        "一部のシステムがダウンしています",
		"bannerMaintenance": "メンテナンス中",
		"bannerPending":     "システムを確認中",
		"bannerEmpty":       "このページにはまだ監視項目がありません",
		"bannerUp":          "すべてのシステムが正常に稼働しています",
		"updated":           "更新日時",
		"skipToContent":     "メインコンテンツへスキップ",
		"scheduled":         "予定されたメンテナンス",
		"ongoing":           "進行中のインシデント",
		"past":              "過去のインシデント",
		"older":             "それ以前のインシデント",
		"downFor":           "ダウン中",
		"started":           "開始",
		"lasted":            "継続",
		"uptime24h":         "過去24時間の可用性 %s",
		"noData":            "データはまだありません",
		"certificate":       "証明書",
		"domain":            "ドメイン",
		"certExpiredDays":   "%d 日前に期限切れ",
		"certExpiresInDays": "%d 日後に期限切れ",
		"poweredBy":         "%s によって提供",
		"refreshedEvery":    "%d 秒ごとに更新",
		"statusUp":          "正常",
		"statusDown":        "ダウン",
		"statusDegraded":    "劣化",
		"statusPending":     "確認中",
		"statusMaintenance": "メンテナンス中",
		"statusPaused":      "一時停止中",
		"language":          "言語",
		"languageAuto":      "自動（ブラウザ）",
	},
	LanguagePTBR: {
		"bannerDown":        "Alguns sistemas estão inativos",
		"bannerMaintenance": "Manutenção em andamento",
		"bannerPending":     "Verificando sistemas",
		"bannerEmpty":       "Nenhum monitor nesta página ainda",
		"bannerUp":          "Todos os sistemas operacionais",
		"updated":           "Atualizado às",
		"skipToContent":     "Pular para o conteúdo",
		"scheduled":         "Manutenção programada",
		"ongoing":           "Incidentes em andamento",
		"past":              "Incidentes anteriores",
		"older":             "Incidentes mais antigos",
		"downFor":           "Inativo há",
		"started":           "desde",
		"lasted":            "durou",
		"uptime24h":         "%s de disponibilidade nas últimas 24 horas",
		"noData":            "sem dados ainda",
		"certificate":       "Certificado",
		"domain":            "Domínio",
		"certExpiredDays":   "venceu há %d dias",
		"certExpiresInDays": "vence em %d dia(s)",
		"poweredBy":         "Desenvolvido por %s",
		"refreshedEvery":    "Atualizado a cada %ds",
		"statusUp":          "ativo",
		"statusDown":        "inativo",
		"statusDegraded":    "degradado",
		"statusPending":     "pendente",
		"statusMaintenance": "em manutenção",
		"statusPaused":      "pausado",
		"language":          "Idioma",
		"languageAuto":      "Automático (navegador)",
	},
	LanguageDE: {
		"bannerDown":        "Einige Systeme sind inaktiv",
		"bannerMaintenance": "Wartung läuft",
		"bannerPending":     "Systeme werden geprüft",
		"bannerEmpty":       "Noch keine Monitore auf dieser Seite",
		"bannerUp":          "Alle Systeme sind in Betrieb",
		"updated":           "Aktualisiert um",
		"skipToContent":     "Zum Hauptinhalt springen",
		"scheduled":         "Geplante Wartung",
		"ongoing":           "Laufende Vorfälle",
		"past":              "Vergangene Vorfälle",
		"older":             "Ältere Vorfälle",
		"downFor":           "Inaktiv seit",
		"started":           "begonnen",
		"lasted":            "dauerte",
		"uptime24h":         "%s Verfügbarkeit in den letzten 24 Stunden",
		"noData":            "noch keine Daten",
		"certificate":       "Zertifikat",
		"domain":            "Domain",
		"certExpiredDays":   "vor %d Tagen abgelaufen",
		"certExpiresInDays": "läuft in %d Tag(en) ab",
		"poweredBy":         "Bereitgestellt von %s",
		"refreshedEvery":    "Alle %d s aktualisiert",
		"statusUp":          "aktiv",
		"statusDown":        "inaktiv",
		"statusDegraded":    "beeinträchtigt",
		"statusPending":     "ausstehend",
		"statusMaintenance": "in Wartung",
		"statusPaused":      "pausiert",
		"language":          "Sprache",
		"languageAuto":      "Automatisch (Browser)",
	},
	LanguageFR: {
		"bannerDown":        "Certains systèmes sont inactifs",
		"bannerMaintenance": "Maintenance en cours",
		"bannerPending":     "Vérification des systèmes",
		"bannerEmpty":       "Aucun moniteur sur cette page pour l’instant",
		"bannerUp":          "Tous les systèmes sont opérationnels",
		"updated":           "Mis à jour le",
		"skipToContent":     "Aller au contenu principal",
		"scheduled":         "Maintenance planifiée",
		"ongoing":           "Incidents en cours",
		"past":              "Incidents passés",
		"older":             "Incidents plus anciens",
		"downFor":           "Inactif depuis",
		"started":           "commencé le",
		"lasted":            "a duré",
		"uptime24h":         "%s de disponibilité sur les dernières 24 heures",
		"noData":            "pas encore de données",
		"certificate":       "Certificat",
		"domain":            "Domaine",
		"certExpiredDays":   "expiré il y a %d jours",
		"certExpiresInDays": "expire dans %d jour(s)",
		"poweredBy":         "Propulsé par %s",
		"refreshedEvery":    "Actualisé toutes les %d s",
		"statusUp":          "actif",
		"statusDown":        "inactif",
		"statusDegraded":    "dégradé",
		"statusPending":     "en attente",
		"statusMaintenance": "en maintenance",
		"statusPaused":      "en pause",
		"language":          "Langue",
		"languageAuto":      "Automatique (navigateur)",
	},
	LanguageES: {
		"bannerDown":        "Algunos sistemas están inactivos",
		"bannerMaintenance": "Mantenimiento en curso",
		"bannerPending":     "Comprobando sistemas",
		"bannerEmpty":       "Aún no hay monitores en esta página",
		"bannerUp":          "Todos los sistemas están operativos",
		"updated":           "Actualizado el",
		"skipToContent":     "Saltar al contenido principal",
		"scheduled":         "Mantenimiento programado",
		"ongoing":           "Incidentes en curso",
		"past":              "Incidentes anteriores",
		"older":             "Incidentes más antiguos",
		"downFor":           "Inactivo desde hace",
		"started":           "comenzó el",
		"lasted":            "duró",
		"uptime24h":         "%s de disponibilidad en las últimas 24 horas",
		"noData":            "aún sin datos",
		"certificate":       "Certificado",
		"domain":            "Dominio",
		"certExpiredDays":   "caducó hace %d días",
		"certExpiresInDays": "caduca en %d día(s)",
		"poweredBy":         "Con tecnología de %s",
		"refreshedEvery":    "Actualizado cada %d s",
		"statusUp":          "activo",
		"statusDown":        "inactivo",
		"statusDegraded":    "degradado",
		"statusPending":     "pendiente",
		"statusMaintenance": "en mantenimiento",
		"statusPaused":      "en pausa",
		"language":          "Idioma",
		"languageAuto":      "Automático (navegador)",
	},
	LanguageKO: {
		"bannerDown":        "일부 시스템에 장애가 있어요",
		"bannerMaintenance": "유지 관리 진행 중",
		"bannerPending":     "시스템 확인 중",
		"bannerEmpty":       "이 페이지에는 아직 모니터가 없어요",
		"bannerUp":          "모든 시스템이 정상 작동 중이에요",
		"updated":           "업데이트 시간",
		"skipToContent":     "본문으로 건너뛰기",
		"scheduled":         "예정된 유지 관리",
		"ongoing":           "진행 중인 장애",
		"past":              "이전 장애",
		"older":             "더 이전 장애",
		"downFor":           "장애 지속",
		"started":           "시작 시간",
		"lasted":            "지속 시간",
		"uptime24h":         "최근 24시간 가용성 %s",
		"noData":            "아직 데이터가 없어요",
		"certificate":       "인증서",
		"domain":            "도메인",
		"certExpiredDays":   "%d일 전에 만료됐어요",
		"certExpiresInDays": "%d일 후 만료돼요",
		"poweredBy":         "%s 제공",
		"refreshedEvery":    "%d초마다 새로 고침",
		"statusUp":          "정상",
		"statusDown":        "장애",
		"statusDegraded":    "지연",
		"statusPending":     "대기 중",
		"statusMaintenance": "유지 관리 중",
		"statusPaused":      "일시 중지됨",
		"language":          "언어",
		"languageAuto":      "자동 (브라우저)",
	},
	LanguageRU: {
		"bannerDown":        "Некоторые системы недоступны",
		"bannerMaintenance": "Идёт обслуживание",
		"bannerPending":     "Проверка систем",
		"bannerEmpty":       "На этой странице пока нет мониторов",
		"bannerUp":          "Все системы работают нормально",
		"updated":           "Обновлено",
		"skipToContent":     "Перейти к основному содержимому",
		"scheduled":         "Запланированное обслуживание",
		"ongoing":           "Текущие инциденты",
		"past":              "Прошлые инциденты",
		"older":             "Более ранние инциденты",
		"downFor":           "Недоступен уже",
		"started":           "начался",
		"lasted":            "длился",
		"uptime24h":         "%s доступности за последние 24 часа",
		"noData":            "данных пока нет",
		"certificate":       "Сертификат",
		"domain":            "Домен",
		"certExpiredDays":   "истёк %d дн. назад",
		"certExpiresInDays": "истекает через %d дн.",
		"poweredBy":         "Работает на %s",
		"refreshedEvery":    "Обновляется каждые %d с",
		"statusUp":          "активен",
		"statusDown":        "недоступен",
		"statusDegraded":    "снижена производительность",
		"statusPending":     "ожидание",
		"statusMaintenance": "на обслуживании",
		"statusPaused":      "приостановлен",
		"language":          "Язык",
		"languageAuto":      "Авто (браузер)",
	},
}

// translations is embedded in pageData so a template can call Text: a method is
// callable from a template, a function-valued field is not.
type translations struct{ language Language }

// Text is the catalog lookup a template makes.
func (t translations) Text(key string, args ...any) string {
	return t.language.text(key, args...)
}

// poweredByLink is the brand credit every language's poweredBy sentence
// names; the catalog string carries a %s where it belongs in that
// language's word order (由 %s 提供, not %s 由提供).
const poweredByLink = `<a href="https://github.com/bangzi-dev/bangzi" rel="noopener noreferrer">Bangzi</a>`

// PoweredBy renders the footer credit with the brand as a link.
func (t translations) PoweredBy() template.HTML {
	value := t.language.text("poweredBy")
	if strings.Contains(value, "%s") {
		return template.HTML(fmt.Sprintf(value, poweredByLink))
	}
	return template.HTML(value + " " + poweredByLink)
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
