import type { JsonSchema } from "./schema-form";
import type { PluginI18n } from "./types";

// The console half of a plugin's optional `i18n` table. The host stores the table
// and forwards it untouched — a label is not a capability, so nothing in the
// runtime needs to read it — which leaves resolution here, where the language
// setting lives. These semantics are the contract in plugins/devkit/i18n.js; a
// change has to be made in both, or an author's table means two things.

/** Fields a locale block may localize on a config property. */
const FORM_FIELDS = ["title", "description"] as const;

/** What a locale resolved to, field by field: null means no translation applied. */
export type LocalizedLabels = {
  name: string | null;
  description: string | null;
  config: Record<
    string,
    Partial<Record<(typeof FORM_FIELDS)[number], string>> & { enumLabels?: Record<string, string> }
  >;
};

/** Whatever carries plugin labels: an installed manifest or a market entry. */
export type Localizable = {
  name?: string;
  description?: string;
  i18n?: PluginI18n;
  configSchema?: JsonSchema;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Text only: the table is plugin author input, and a label reaches the DOM. */
function text(value: unknown): string | null {
  return typeof value === "string" && value !== "" ? value : null;
}

/** An option label: same non-blank rule, plus the 80-code-point cap the validators enforce. */
function enumLabelText(value: unknown): string | null {
  if (typeof value !== "string" || value.trim() === "") return null;
  return [...value].length <= 80 ? value : null;
}

/**
 * `zh-CN` reads `zh-CN`, then `zh`, then the English root fields. Dropping one
 * subtag at a time from the right is what keeps a region-mismatched sibling out of
 * the chain: `zh-CN` text is a wrong answer for a `zh-TW` reader, English is not.
 */
export function localeChain(locale: string): string[] {
  const parts = locale.split("-").filter(Boolean);
  const chain: string[] = [];
  while (parts.length > 0) {
    chain.push(parts.join("-"));
    parts.pop();
  }
  return chain;
}

/**
 * Overlay `i18n` for `locale`. Resolution is per field rather than per block: a
 * table that carries only a name still gets it, and the description falls back on
 * its own. A whole-block fallback would throw away the one translation that exists.
 */
export function pickLocalized(i18n: PluginI18n | undefined | null, locale: string): LocalizedLabels {
  const picked: LocalizedLabels = { name: null, description: null, config: Object.create(null) };
  if (!isRecord(i18n)) return picked;
  const chain = localeChain(locale);

  for (const field of ["name", "description"] as const) {
    for (const tag of chain) {
      const block = i18n[tag];
      if (!isRecord(block)) continue;
      const value = text(block[field]);
      if (value !== null) {
        picked[field] = value;
        break;
      }
    }
  }

  for (const tag of chain) {
    const config = isRecord(i18n[tag]) ? i18n[tag].config : undefined;
    if (!isRecord(config)) continue;
    for (const [property, local] of Object.entries(config)) {
      if (!isRecord(local)) continue;
      // hasOwn, not ??: a property named __proto__ must not resolve to Object.prototype.
      if (!Object.hasOwn(picked.config, property)) picked.config[property] = {};
      const target = picked.config[property];
      for (const field of FORM_FIELDS) {
        if (target[field] === undefined) {
          const value = text(local[field]);
          if (value !== null) target[field] = value;
        }
      }
      if (isRecord(local.enumLabels)) {
        let labels = target.enumLabels;
        if (!labels) {
          labels = Object.create(null) as Record<string, string>;
          target.enumLabels = labels;
        }
        for (const [key, raw] of Object.entries(local.enumLabels)) {
          if (Object.hasOwn(labels, key)) continue;
          const value = enumLabelText(raw);
          if (value !== null) labels[key] = value;
        }
      }
    }
  }

  return picked;
}

/**
 * A config schema with its field labels localized, shaped for `fieldsFromSchema`.
 * Only `title`, `description` and `enumLabels` are copied; every other keyword, and the schema
 * itself when nothing applies, come back by reference.
 */
export function localizeSchema(
  schema: JsonSchema | undefined,
  i18n: PluginI18n | undefined,
  locale: string,
): JsonSchema | undefined {
  return localizeSchemaPicked(schema, pickLocalized(i18n, locale));
}

function localizeSchemaPicked(schema: JsonSchema | undefined, picked: LocalizedLabels): JsonSchema | undefined {
  if (!schema || !isRecord(schema)) return schema;
  if (Object.keys(picked.config).length === 0) return schema;
  const properties = isRecord(schema.properties) ? schema.properties : null;
  if (!properties) return schema;

  const merged: Record<string, unknown> = {};
  for (const [name, definition] of Object.entries(properties)) {
    const overlay = Object.hasOwn(picked.config, name) ? picked.config[name] : undefined;
    if (!overlay || !isRecord(definition)) {
      merged[name] = definition;
      continue;
    }
    merged[name] = { ...definition };
    for (const field of FORM_FIELDS) {
      if (overlay[field] !== undefined) (merged[name] as Record<string, unknown>)[field] = overlay[field];
    }
    if (overlay.enumLabels !== undefined) {
      const root = isRecord(definition.enumLabels) ? definition.enumLabels : {};
      const labels: Record<string, string> = Object.create(null);
      Object.assign(labels, root, overlay.enumLabels);
      (merged[name] as Record<string, unknown>).enumLabels = labels;
    }
  }
  return { ...schema, properties: merged };
}

/**
 * Labels for the reader's language, with the document's own fields underneath them:
 * an installed plugin passes its manifest, a market row its index entry. Fields
 * other than these three are the caller's to read from the source, which is why an
 * untranslated plugin comes back with exactly the names and descriptions it had.
 */
export function localizeDocument(document: Localizable, locale: string): Localizable {
  const picked = pickLocalized(document.i18n, locale);
  return {
    name: picked.name ?? document.name,
    description: picked.description ?? document.description,
    configSchema: localizeSchemaPicked(document.configSchema, picked),
  };
}
