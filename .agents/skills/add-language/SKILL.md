---
name: add-language
description: Add a language to Bangzi (console dictionary, detection, status-page catalog), or localize/translate existing strings. Use whenever adding a new locale/language pack (新增语种/语言包/翻译/本地化）, converting a script variant such as zh-TW/zh-HK, or when editing strings in web/src/lib/i18n.ts or internal/statuspage/i18n.go. Covers the full touchpoint checklist across the TypeScript console and the Go status-page catalog, terminology rules, and verification.
---

# Add a Language to Bangzi

Bangzi has **two independent i18n implementations** that must mirror each other:

- the console SPA dictionary in `web/src/lib/i18n.ts` (TypeScript, ~680 keys per language);
- the public status-page catalog in `internal/statuspage/i18n.go` (Go, 26 keys, server-rendered so it cannot share the TS dictionary).

Adding a language touches both. There is **no database migration**: a status page's pinned language is a text column validated only by `ParseLanguage`.

## Touchpoints (checklist)

Console (`web/`):

1. `web/src/lib/i18n.ts` — add the dictionary object; extend the `Language` union; add the entry to `LANGUAGE_LOCALES` (Intl locale) and `LANGUAGES` (menu, name written in its own language); register it in `DICTIONARIES`. TypeScript's `Record<TranslationKey, string>` enforces key completeness — a missing key is a type error.
2. `web/src/lib/i18n.ts` `detectLanguage` — resolution order matters: **script before region before base** (`zh-Hant*` / `zh-TW` / `zh-HK` / `zh-MO` beat generic `zh`; first *supported* language in `navigator.languages` wins). Never let a Traditional tag fall through to the Simplified dictionary.
3. `web/src/lib/use-i18n.tsx` — the stored-value whitelist must accept the new code (the `locale` and `document.lang` already read `LANGUAGE_LOCALES`).
4. `web/src/pages/status-page-editor.tsx` — add a `SelectItem` for the pinned page language, plus a `statusPageEditor.languageXX` label key in **every** dictionary.

Status pages (`internal/statuspage/i18n.go`):

5. Add the `LanguageXX` constant and include it in `Languages()`.
6. Add the full catalog entry (same 26 keys as `en`).
7. `ParseLanguage` compares case-insensitively and returns the canonical constant — a mixed-case value like `zh-TW` lowercased must still match.
8. `negotiateLanguage`: mirror the TS order — script/region tags for the same family must resolve to that family's own catalog, never a sibling script.

Tests: extend `web/src/test/i18n.test.ts` (lookup, terminology, detection) and `internal/statuspage/i18n_test.go` (negotiation, parse, rendered page). The Go test `TestCatalogCoversEveryTemplateString` already fails if a catalog is missing a template key, including the new language.

Plugin strings need nothing: `web/src/lib/plugin-i18n.ts` resolves any locale generically, so a plugin's `i18n` block for the new locale starts working as soon as the console can select it.

## Invariants

- **Placeholders are part of the contract.** `{name}`, `{count}`, `{status}`… must appear in every language with the same names. `translate()` leaves an unknown `{param}` literal in the output, so a dropped placeholder ships visibly broken text. `web/src/test/i18n.test.ts` checks placeholder parity across all keys and languages — keep it green.
- **Plurals are still binary.** Keys come in `.one`/`.other` pairs selected by `count === 1` at the call site. Languages with richer plural rules (Russian, Polish, Czech, Arabic…) need an `Intl.PluralRules`-based key selection refactor *before* they are added — flag it, don't fake it with the binary pair.
- **RTL is a separate project.** There is no `dir` handling anywhere in the web UI. Arabic/Persian/Hebrew/Urdu wait for a layout audit (logical CSS properties); do not add an RTL catalog on its own.
- **Dates/numbers are free**: `web/src/lib/format.ts` already goes through `Intl.*` with the selected locale. Don't add per-language formatting code.
- **Long names overflow menus.** The language menu is anchored to an icon button; dropdown content defaults to the anchor width. Give it an explicit `min-w-44` and `whitespace-nowrap` items (already done for the current menu — keep that pattern).

## Translating

Never ship a purely mechanical conversion.

1. For a script variant of an existing language (e.g. zh-HK from zh-TW), a character conversion (OpenCC `s2twp` for Chinese) is a fine *draft*, then apply a terminology override table and per-key fixes, then diff placeholders against the source dictionary.
2. Vocabulary differs where characters don't: mainland terms converted character-by-character read wrong in Taiwan, and vice versa. Record every non-obvious choice in the terminology log below so the next variant stays consistent.
3. Keep the other dictionaries' display names correct: the label for the new language, written in each existing language, in that language's own script where applicable.
4. UI text is short and telegraphic in Bangzi — match the existing dictionaries' brevity and punctuation (full-width CJK punctuation, `「」` quoting in zh-TW hints), don't translate into prose.

## Verify (all of it, in order)

```sh
cd web && bun run typecheck && bun test && bun run lint && bun run format:check
go test ./internal/statuspage/
gofmt -l internal/statuspage   # must print nothing
```

(`make check` also runs `internal/integration`, which needs a sibling `plugins` checkout at a particular layout and fails locally without one — it skips in CI. That failure is environmental, not yours.)

Then **click through it in a real browser**: open the app, open the language menu from the sidebar footer, click every entry, and confirm the UI, `localStorage` (`bangzi.lang`), and `document.documentElement.lang` all follow. Screenshot the open menu to check for truncation. This step is not optional: Base UI menu items invoke `onClick`, not Radix-style `onSelect` — the `DropdownMenuItem` wrapper maps `onSelect` to click, but only a real click proves a new menu actually fires (this exact bug shipped once and unit tests did not catch it).

## Terminology log

Append a table per language as terms are decided. Decisions made for zh-TW (PR #67):

| Concept | zh-TW | Not |
|---|---|---|
| monitor | 監控項目 | 監控項 |
| plugin / uninstall | 外掛 / 解除安裝 | 插件 / 卸載 |
| token (API/probe) | 權杖 | 令牌 |
| certificate | 憑證 | 證書 |
| domain | 網域 | 域名 |
| byte / packet | 位元組 / 封包 | 字節 / 包 |
| notification channel | 通知管道 | 通知渠道 |
| maintenance window | 維護時段 | 維護窗口/視窗 |
| detection location | 偵測地點 | 檢測地點 |
| downtime | 停機時間 | 宕機時長 |
| rollback | 還原 | 回滾 |
| response (HTTP) | 回應 | 響應/反應 |
| save | 儲存 | 保存 |
| field | 欄位 | 字段 |
| timeout | 超時 | 超時 (same — listed so nobody "fixes" it) |
| status page | 狀態頁面 | 狀態頁 |
| repository (GitHub) | 儲存庫 | 倉庫 |
| registry (npm) | 註冊表 | 倉庫 |
| custom | 自訂 | 自定義 |
| declared permissions | 宣告的權限 | 聲明的許可權 |
| scheduled maintenance | 排定的維護 | 計劃維護 |
| no data yet | 尚無資料 | 暫無資料 |

Decisions made for ja:

| Concept | ja | Not |
|---|---|---|
| monitor | 監視項目 | モニター, 監視対象 |
| status page / status | ステータスページ / ステータス | 状態ページ (mixed use) |
| detection location | 検出地点 | 検知地点 |
| probe (remote/new) | プローブ | 探針 |
| availability / uptime | 可用性 / 稼働率 | 稼働時間率 |
| pending (status) | 保留中 (console) / 確認中 (status page) | 保留 |
| at least (quorum prefix) | 少なくとも | 以上 (suffix — never before a number) |
| checked every … | {interval} ごとにチェック | 毎 {interval} チェック |
| updated / last updated | 更新日時 | 最終更新 (used for `lastUpdated` label instead) |
| incident fragment (status page) | 継続 / ダウン中 / 開始 | 継続時間 / ダウン継続中 / 開始日時 (template fragments before a value — keep them short prepositions, not noun phrases) |
| incident | インシデント | 障害 (reserved for announcements) |
| maintenance window | メンテナンス期間 | 定期メンテナンス枠 |
| token | トークン | 権杖 |
| certificate | 証明書 | 証書 |
| domain | ドメイン | 域名 |
| field | フィールド | 欄 |
| repository | リポジトリ | 倉庫 |
| registry | レジストリ | 登録表 |
| currently up for | 稼働継続時間 | 継続稼働中 |
| rollback | ロールバック | 巻き戻し |
| delete / remove (destructive) | 削除 | 削除しますか？ form |

Decisions made for pt-BR:

| Concept | pt-BR | Not |
|---|---|---|
| monitor | Monitores | Monitoramento programado |
| status page | Páginas de status | Página de estado |
| detection location | Locais de detecção | Pontos de verificação |
| probe (remote/new) | Sonda | Sensor (probe) |
| availability / uptime | Disponibilidade / Tempo de atividade | Uptime |
| up / down (status) | Ativo / Inativo | Online / Offline in menus |
| incident | Incidente | Ocorrência |
| sentence fragment (status page) | desde / durou / Inativo há | Início / Duração (template fragments before a value — keep them prepositions) |
| token | Token | Ficha |
| certificate | Certificado | — |
| domain | Domínio | — |
| field | Campo | — |
| repository | Repositório | — |
| registry | Registro | — |
| scheduled maintenance | Manutenção programada | — |
| currently up for | Ativo há | Atualmente ativo |
| rollback | Restaurar | Reversão |
| delete (destructive) | Excluir | Apagar |
| sign in / out | Entrar / Sair | Acessar / Encerrar sessão |
| European tags (pt-PT, pt-AO, pt-MZ) | English fallback | pt-BR (never serve Brazilian wording to a European reader) |

ko / de / fr / es tables go here when those languages land.
