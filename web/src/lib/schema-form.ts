import { headerRowsFromValue, headerValueFromRows, validateHeaderRows } from "./form-validation";

export type FieldType = "string" | "number" | "integer" | "boolean" | "array" | "object" | "json" | "headers";

export type FieldError = "required" | "number" | "integer" | "enum" | "json" | "headers" | "pattern";

export type FormField = {
  /** Dot path into the config object, e.g. `auth.token`. */
  path: string;
  name: string;
  type: FieldType;
  title: string;
  description?: string;
  /** Display-only hint taken from the first string/number schema example. */
  placeholder?: string;
  required: boolean;
  enum?: Array<string | number>;
  enumLabels?: Record<string, string>;
  default?: unknown;
  secret: boolean;
  /** Whether a value is already stored for a secret, and whether it can be read. */
  configured?: "set" | "unreadable";
  itemType?: FieldType;
  itemPlaceholder?: string;
  fields?: FormField[];
  /** A numeric field declared with `format: "duration"`: edited as amount+unit, stored as seconds. */
  duration?: boolean;
  /** Declared with `"x-advanced": true`: grouped under a collapsed "Advanced options" section. */
  advanced?: boolean;
  /** `"x-show-when": {"<sibling>": "<value>"}`: rendered only while that sibling holds the value. */
  visibleWhen?: FieldCondition;
  /** `"x-required-when": {"<sibling>": "<value>"}`: required only while that sibling holds the value. */
  requiredWhen?: FieldCondition;
  /** JSON Schema `pattern` for a string field, or `items.pattern` for an array of strings. */
  pattern?: string;
  itemPattern?: string;
};

export type FieldCondition = { path: string; equals: string };

export type FormValues = Record<string, unknown>;

/** The state the API reports for each stored secret path. */
export type SecretStates = Record<string, "set" | "unreadable">;

export type JsonSchema = Record<string, unknown>;

function assign(target: Record<string, unknown>, key: string, value: unknown): void {
  // A property literally named "__proto__" in a plugin schema must not reach the prototype chain.
  Object.defineProperty(target, key, { value, enumerable: true, writable: true, configurable: true });
}

const PRIMITIVE_ITEM_TYPES: ReadonlyArray<FieldType> = ["string", "number", "integer", "boolean"];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function humanize(name: string): string {
  return name
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/[_-]+/g, " ")
    .replace(/^./, (char) => char.toUpperCase());
}

function itemFieldType(schema: JsonSchema): FieldType {
  const items = isRecord(schema.items) ? schema.items : {};
  const type = items.type;
  if (typeof type === "string" && (PRIMITIVE_ITEM_TYPES as string[]).includes(type)) return type as FieldType;
  if (Array.isArray(items.enum)) return "string";
  return "json";
}

// The placeholder is the first string or number in the schema's examples:
// a standard JSON Schema keyword the validator ignores, so an example can
// illustrate the field without ever seeding or constraining its value.
function placeholderFromExamples(schema: JsonSchema): string | undefined {
  if (!Array.isArray(schema.examples)) return undefined;
  for (const example of schema.examples) {
    if (typeof example === "string" && example.length > 0) return example;
    if (typeof example === "number") return String(example);
  }
  return undefined;
}

// A JSON field's example is the whole value, stringified: an object example
// is exactly the shape the raw editor wants to show.
function jsonPlaceholderFromExamples(schema: JsonSchema): string | undefined {
  if (!Array.isArray(schema.examples)) return undefined;
  for (const example of schema.examples) {
    if (typeof example === "string" && example.length > 0) return example;
    if (example !== undefined && example !== null) return JSON.stringify(example);
  }
  return undefined;
}

function fieldType(schema: JsonSchema): FieldType {
  // A headers object gets the key-value row editor instead of raw JSON.
  if (schema.format === "headers") return "headers";
  const type = schema.type;
  if (type === "string") return "string";
  if (type === "number") return "number";
  if (type === "integer") return "integer";
  if (type === "boolean") return "boolean";
  // Arrays of objects have no list editor, so they fall back to raw JSON like any other opaque value.
  if (type === "array") return itemFieldType(schema) === "json" ? "json" : "array";
  if (type === "object")
    return isRecord(schema.properties) && Object.keys(schema.properties).length > 0 ? "object" : "json";
  // An enum without a declared type is still a usable select; anything else stays opaque.
  if (Array.isArray(schema.enum)) return "string";
  return "json";
}

function parseCondition(raw: unknown, siblingPath: (key: string) => string): FieldCondition | undefined {
  if (!isRecord(raw)) return undefined;
  const entries = Object.entries(raw);
  if (entries.length !== 1) return undefined;
  const [[key, value]] = entries;
  if (typeof value !== "string") return undefined;
  return { path: siblingPath(key), equals: value };
}

function conditionHolds(condition: FieldCondition, values: FormValues): boolean {
  return String(values[condition.path] ?? "") === condition.equals;
}

/** A field without a condition is always visible; seeded legacy values stay put until its controller changes. */
export function isFieldVisible(field: FormField, values: FormValues): boolean {
  return !field.visibleWhen || conditionHolds(field.visibleWhen, values);
}

function matchesPattern(pattern: string, value: string): boolean {
  try {
    return new RegExp(pattern).test(value);
  } catch {
    return true;
  }
}

/**
 * Mirrors Uptime Kuma's mentioning switch: when a controlling field changes,
 * every field it governs that is now hidden is cleared, so a stale list from
 * the previous mode is never saved alongside the new one. Seeding alone does
 * not clear — a legacy config whose controller was never set keeps its lists
 * until the operator actually switches.
 */
export function clearHiddenFields(fields: FormField[], values: FormValues, changedPath: string): FormValues {
  const govern = (list: FormField[]) => {
    for (const field of list) {
      if (field.fields) govern(field.fields);
      const condition = field.visibleWhen ?? field.requiredWhen;
      if (!condition || condition.path !== changedPath) continue;
      if (isFieldVisible(field, values)) continue;
      values[field.path] = field.type === "array" ? [] : undefined;
    }
  };
  govern(fields);
  return values;
}

function toField(name: string, path: string, raw: unknown, required: boolean, secrets: SecretStates): FormField {
  const schema = isRecord(raw) ? raw : {};
  const type = fieldType(schema);
  const field: FormField = {
    path,
    name,
    type,
    title: typeof schema.title === "string" && schema.title.length > 0 ? schema.title : humanize(name),
    required,
    secret: schema.format === "password" || schema.writeOnly === true,
  };
  if (field.secret && secrets[path]) field.configured = secrets[path];
  // A secret never gets an example placeholder: suggesting a sample secret
  // in the field that is about to hold the real one invites pasting it in.
  if (!field.secret) {
    const placeholder = field.type === "json" ? jsonPlaceholderFromExamples(schema) : placeholderFromExamples(schema);
    if (placeholder !== undefined) field.placeholder = placeholder;
  }
  if (typeof schema.description === "string" && schema.description.length > 0) field.description = schema.description;
  if (schema.format === "duration" && (field.type === "integer" || field.type === "number")) field.duration = true;
  if (schema["x-advanced"] === true) field.advanced = true;
  const siblingPath = (key: string) => {
    const dot = path.lastIndexOf(".");
    return dot >= 0 ? path.slice(0, dot + 1) + key : key;
  };
  const visibleWhen = parseCondition(schema["x-show-when"], siblingPath);
  if (visibleWhen) field.visibleWhen = visibleWhen;
  const requiredWhen = parseCondition(schema["x-required-when"], siblingPath);
  if (requiredWhen) field.requiredWhen = requiredWhen;
  if (typeof schema.pattern === "string" && schema.pattern !== "") field.pattern = schema.pattern;
  if (isRecord(schema.items) && typeof schema.items.pattern === "string" && schema.items.pattern !== "") {
    field.itemPattern = schema.items.pattern;
  }
  if (Array.isArray(schema.enum)) {
    const options = schema.enum.filter(
      (value): value is string | number => typeof value === "string" || typeof value === "number",
    );
    if (options.length > 0) field.enum = options;
  }
  if (field.enum && isRecord(schema.enumLabels)) {
    // Null-prototype: an enum value like "toString" must read as a plain
    // entry (or miss), never as an inherited Object member at render time.
    const labels: Record<string, string> = Object.create(null);
    for (const [key, value] of Object.entries(schema.enumLabels)) {
      if (typeof value === "string" && value.trim() !== "" && [...value].length <= 80) labels[key] = value;
    }
    field.enumLabels = labels;
  }
  if (schema.default !== undefined) field.default = schema.default;
  if (field.type === "array") {
    field.itemType = itemFieldType(schema);
    const itemPlaceholder = isRecord(schema.items) ? placeholderFromExamples(schema.items) : undefined;
    if (itemPlaceholder !== undefined) field.itemPlaceholder = itemPlaceholder;
  }
  if (type === "object") {
    const properties = isRecord(schema.properties) ? schema.properties : {};
    const nested = Array.isArray(schema.required)
      ? schema.required.filter((value): value is string => typeof value === "string")
      : [];
    field.fields = Object.entries(properties).map(([childName, childSchema]) =>
      toField(childName, `${path}.${childName}`, childSchema, nested.includes(childName), secrets),
    );
  }
  return field;
}

export function fieldsFromSchema(schema: JsonSchema | undefined, secrets: SecretStates = {}): FormField[] {
  if (!schema || !isRecord(schema.properties)) return [];
  const properties = schema.properties;
  const required = Array.isArray(schema.required)
    ? schema.required.filter((value): value is string => typeof value === "string")
    : [];
  return Object.entries(properties).map(([name, raw]) => toField(name, name, raw, required.includes(name), secrets));
}

function isEmpty(value: unknown): boolean {
  return value === undefined || value === null || value === "" || (Array.isArray(value) && value.length === 0);
}

export function defaultValues(fields: FormField[]): FormValues {
  const values: FormValues = {};
  for (const field of fields) {
    if (field.type === "object") {
      for (const [path, value] of Object.entries(defaultValues(field.fields ?? []))) assign(values, path, value);
      continue;
    }
    if (field.default !== undefined) {
      assign(values, field.path, field.default);
      continue;
    }
    if (field.type === "boolean") assign(values, field.path, false);
    if (field.type === "array") assign(values, field.path, []);
  }
  return values;
}

function readPath(config: Record<string, unknown>, path: string): unknown {
  let current: unknown = config;
  for (const segment of path.split(".")) {
    if (!isRecord(current)) return undefined;
    current = current[segment];
  }
  return current;
}

export function valuesFromConfig(fields: FormField[], config: Record<string, unknown> | undefined): FormValues {
  const values: FormValues = defaultValues(fields);
  if (!config) return values;
  for (const field of fields) {
    if (field.type === "object") {
      for (const [path, value] of Object.entries(valuesFromConfig(field.fields ?? [], config)))
        assign(values, path, value);
      continue;
    }
    const existing = readPath(config, field.path);
    if (existing !== undefined) assign(values, field.path, existing);
    // Secrets never come back from the API, so an empty field means "unchanged" rather than "unset".
    if (field.secret && existing === undefined) assign(values, field.path, "");
  }
  return values;
}

function validateField(field: FormField, value: unknown, values: FormValues): FieldError | undefined {
  if (field.type === "object") return undefined;
  // A blank secret keeps what is stored, so it only fails when nothing is
  // stored or when the stored value can no longer be read.
  if (field.secret && isEmpty(value) && value !== null && field.configured === "set") return undefined;
  if (field.secret && isEmpty(value) && value !== null && field.configured === "unreadable") return "required";
  if (!isFieldVisible(field, values)) return undefined;
  const requiredNow =
    field.required || (field.requiredWhen !== undefined && conditionHolds(field.requiredWhen, values));
  if (requiredNow && isEmpty(value)) return "required";
  if (isEmpty(value)) return undefined;
  if (field.type === "number" || field.type === "integer") {
    const parsed = typeof value === "number" ? value : Number(value);
    if (Number.isNaN(parsed)) return field.type === "integer" ? "integer" : "number";
    if (field.type === "integer" && !Number.isInteger(parsed)) return "integer";
  }
  if (field.type === "headers") {
    if (!validateHeaderRows(headerRowsFromValue(value)).isValid) return "headers";
  }
  if (field.type === "json" && typeof value === "string") {
    try {
      JSON.parse(value);
    } catch {
      return "json";
    }
  }
  if (field.enum && !field.enum.includes(value as string | number)) return "enum";
  if (field.pattern && typeof value === "string" && !matchesPattern(field.pattern, value)) return "pattern";
  if (field.itemPattern && Array.isArray(value)) {
    for (const item of value) {
      if (typeof item === "string" && item.trim() !== "" && !matchesPattern(field.itemPattern, item)) return "pattern";
    }
  }
  return undefined;
}

export function validateFields(fields: FormField[], values: FormValues): Record<string, FieldError> {
  const errors: Record<string, FieldError> = {};
  for (const field of fields) {
    if (field.type === "object") {
      for (const [path, error] of Object.entries(validateFields(field.fields ?? [], values)))
        assign(errors, path, error);
      continue;
    }
    const error = validateField(field, values[field.path], values);
    if (error) assign(errors, field.path, error);
  }
  return errors;
}

function coerce(field: FormField, value: unknown): unknown {
  if (value === undefined || value === null) return undefined;
  if (field.type === "number" || field.type === "integer") {
    if (value === "") return undefined;
    const parsed = typeof value === "number" ? value : Number(value);
    return Number.isNaN(parsed) ? undefined : parsed;
  }
  if (field.type === "headers") {
    const headers = headerValueFromRows(headerRowsFromValue(value));
    return Object.keys(headers).length > 0 ? headers : undefined;
  }
  if (field.type === "boolean") return Boolean(value);
  if (field.type === "json") {
    if (typeof value !== "string") return value;
    if (value.trim() === "") return undefined;
    try {
      return JSON.parse(value) as unknown;
    } catch {
      return undefined;
    }
  }
  return value;
}

export function buildConfig(fields: FormField[], values: FormValues): Record<string, unknown> {
  const root: Record<string, unknown> = {};
  for (const field of fields) {
    if (field.type === "object") {
      const nested = buildConfig(field.fields ?? [], values);
      if (Object.keys(nested).length > 0) assign(root, field.name, nested);
      continue;
    }
    if (field.secret) {
      // Absent keeps the stored secret and null clears it, which is exactly
      // what the API reads from the submitted document.
      const raw = values[field.path];
      if (raw === null) assign(root, field.name, null);
      else if (typeof raw === "string" && raw !== "") assign(root, field.name, raw);
      continue;
    }
    const value = coerce(field, values[field.path]);
    if (value !== undefined) assign(root, field.name, value);
  }
  return root;
}
