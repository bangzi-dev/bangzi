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
3. `web/src/lib/use-i18n.tsx` — the stored-value whitelist must accept the new code (it lives in `parseLanguagePreference` in `web/src/lib/i18n.ts`, which derives the concrete codes from `LANGUAGES` and also accepts the `auto` pseudo-preference; the `locale` and `document.lang` already read `LANGUAGE_LOCALES`). The provider stores the *preference* (`auto` included), never the resolved language — persisting the resolution would freeze first detection as a fixed choice. `languagechange` re-resolves while `auto` is selected.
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

One file per language under `glossary/` — **never append a table to this file**. Inline tables were the original layout (#67–#71) and every new language touched the same tail block, so parallel language branches conflicted on the same lines and the whole log inflated the skill's context on every trigger. The fix: a new language adds `glossary/<code>.md` plus one index line below. Nothing else in this file changes, so language branches stop colliding.

| Language | Glossary |
|---|---|
| zh-TW | [glossary/zh-TW.md](glossary/zh-TW.md) |
| ja | [glossary/ja.md](glossary/ja.md) |
| pt-BR | [glossary/pt-BR.md](glossary/pt-BR.md) |
| de | [glossary/de.md](glossary/de.md) |
| fr | [glossary/fr.md](glossary/fr.md) |
| es | [glossary/es.md](glossary/es.md) |
| ko | [glossary/ko.md](glossary/ko.md) |
| ru | [glossary/ru.md](glossary/ru.md) |
