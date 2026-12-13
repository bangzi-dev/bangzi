import { expect, test } from "bun:test";
import {
  buildConfig,
  clearHiddenFields,
  isFieldVisible,
  defaultValues,
  fieldsFromSchema,
  validateFields,
  valuesFromConfig,
  type JsonSchema,
} from "@/lib/schema-form";

const schema: JsonSchema = {
  type: "object",
  required: ["url", "token"],
  properties: {
    url: { type: "string", title: "Endpoint", description: "Where to post" },
    token: { type: "string", format: "password" },
    retries: { type: "integer", default: 3 },
    ratio: { type: "number" },
    secure: { type: "boolean", default: true },
    mode: { type: "string", enum: ["fast", "slow"] },
    hosts: { type: "array", items: { type: "string" } },
    tags: { type: "array", items: { type: "object", properties: { key: { type: "string" } } } },
    auth: {
      type: "object",
      required: ["user"],
      properties: { user: { type: "string" }, pass: { type: "string", format: "password" } },
    },
    extra: { type: "object" },
    mystery: {},
  },
};

test("maps JSON Schema properties to form fields", () => {
  const fields = fieldsFromSchema(schema);
  expect(fields.map((field) => field.path)).toEqual([
    "url",
    "token",
    "retries",
    "ratio",
    "secure",
    "mode",
    "hosts",
    "tags",
    "auth",
    "extra",
    "mystery",
  ]);

  const byPath = new Map(fields.map((field) => [field.path, field]));
  expect(byPath.get("url")).toMatchObject({
    type: "string",
    title: "Endpoint",
    description: "Where to post",
    required: true,
    secret: false,
  });
  expect(byPath.get("token")).toMatchObject({ type: "string", secret: true, required: true });
  expect(byPath.get("retries")).toMatchObject({ type: "integer", default: 3 });
  expect(byPath.get("secure")).toMatchObject({ type: "boolean", default: true });
  expect(byPath.get("mode")).toMatchObject({ type: "string", enum: ["fast", "slow"] });
  expect(byPath.get("hosts")).toMatchObject({ type: "array", itemType: "string" });
  expect(byPath.get("tags")).toMatchObject({ type: "json" });
  expect(byPath.get("extra")).toMatchObject({ type: "json" });
  expect(byPath.get("mystery")).toMatchObject({ type: "json" });

  const auth = byPath.get("auth");
  expect(auth?.type).toBe("object");
  expect(auth?.fields?.map((field) => field.path)).toEqual(["auth.user", "auth.pass"]);
  expect(auth?.fields?.[0]?.required).toBe(true);
  expect(auth?.fields?.[1]?.secret).toBe(true);
});

test("takes the placeholder from the first string or number example", () => {
  const fields = fieldsFromSchema({
    type: "object",
    properties: {
      host: { type: "string", examples: ["smtp.example.com"] },
      port: { type: "integer", examples: [587] },
      ratio: { type: "number", examples: [true, 1.5] },
      hosts: { type: "array", items: { type: "string", examples: ["a.example.com"] } },
      token: { type: "string", format: "password", examples: ["hunter2"] },
      plain: { type: "string" },
      flag: { type: "boolean", examples: [true] },
    },
  });
  const byPath = new Map(fields.map((field) => [field.path, field]));
  expect(byPath.get("host")?.placeholder).toBe("smtp.example.com");
  expect(byPath.get("port")?.placeholder).toBe("587");
  // Non-string/number examples are skipped, not stringified into the field.
  expect(byPath.get("ratio")?.placeholder).toBe("1.5");
  expect(byPath.get("hosts")?.itemPlaceholder).toBe("a.example.com");
  // A secret never gets an example for a placeholder, and there is no
  // placeholder when the schema declares no usable example.
  expect(byPath.get("token")?.placeholder).toBeUndefined();
  expect(byPath.get("plain")?.placeholder).toBeUndefined();
  expect(byPath.get("flag")?.placeholder).toBeUndefined();
  // A placeholder is display-only: it must not seed a value (the boolean
  // and array defaults below come from their types, not their examples).
  const defaults = defaultValues(fields);
  expect(defaults).toEqual({ flag: false, hosts: [] });
  expect(defaults.host).toBeUndefined();
  expect(defaults.port).toBeUndefined();
});

test("derives a title when the schema omits one", () => {
  const fields = fieldsFromSchema({ type: "object", properties: { retryIntervalSec: { type: "integer" } } });
  expect(fields[0]?.title).toBe("Retry Interval Sec");
});

test("returns no fields for a missing or property-less schema", () => {
  expect(fieldsFromSchema(undefined)).toEqual([]);
  expect(fieldsFromSchema({ type: "object" })).toEqual([]);
});

test("seeds defaults and keeps stored values, leaving hidden secrets empty", () => {
  const fields = fieldsFromSchema(schema);
  const values = valuesFromConfig(fields, {
    url: "https://example.test",
    retries: 5,
    auth: { user: "ops" },
    extra: { a: 1 },
  });
  expect(values.url).toBe("https://example.test");
  expect(values.retries).toBe(5);
  expect(values.secure).toBe(true);
  expect(values.hosts).toEqual([]);
  expect(values["auth.user"]).toBe("ops");
  expect(values["auth.pass"]).toBe("");
  expect(values.token).toBe("");
  expect(values.extra).toEqual({ a: 1 });
});

test("defaults come from the schema when there is no config", () => {
  const values = defaultValues(fieldsFromSchema(schema));
  expect(values.retries).toBe(3);
  expect(values.secure).toBe(true);
  expect(values.url).toBeUndefined();
});

test("validates required, numeric, enum and JSON fields", () => {
  const fields = fieldsFromSchema(schema);
  const errors = validateFields(fields, {
    url: "",
    token: "",
    retries: "abc",
    ratio: "1.5",
    mode: "turbo",
    extra: "{oops",
    auth: { user: "" },
    "auth.user": "",
  });
  expect(errors).toEqual({
    url: "required",
    token: "required",
    retries: "integer",
    mode: "enum",
    extra: "json",
    "auth.user": "required",
  });
});

test("rejects a fractional value for an integer field", () => {
  const fields = fieldsFromSchema({ type: "object", properties: { count: { type: "integer" } } });
  expect(validateFields(fields, { count: "2.5" })).toEqual({ count: "integer" });
  expect(validateFields(fields, { count: "2" })).toEqual({});
});

test("builds a nested config, coercing numbers and dropping empty numerics", () => {
  const fields = fieldsFromSchema(schema);
  const config = buildConfig(fields, {
    url: "https://example.test",
    token: "",
    retries: "4",
    ratio: "",
    secure: false,
    mode: "fast",
    hosts: ["a.example", "b.example"],
    tags: '[{"key":"x"}]',
    "auth.user": "ops",
    "auth.pass": "",
    extra: '{"a":1}',
    mystery: "",
  });
  // A blank secret is left out so the API keeps what is stored.
  expect(config).toEqual({
    url: "https://example.test",
    retries: 4,
    secure: false,
    mode: "fast",
    hosts: ["a.example", "b.example"],
    tags: [{ key: "x" }],
    auth: { user: "ops" },
    extra: { a: 1 },
  });
  expect(config).not.toHaveProperty("ratio");
  expect(config).not.toHaveProperty("mystery");
  expect(config).not.toHaveProperty("token");
});

test("marks writeOnly fields as secret and reports the stored state", () => {
  const fields = fieldsFromSchema(schema, { token: "set", "auth.pass": "unreadable" });
  const byPath = new Map(fields.map((field) => [field.path, field]));
  expect(byPath.get("token")?.configured).toBe("set");
  const auth = byPath.get("auth");
  expect(auth?.fields?.find((field) => field.path === "auth.pass")?.configured).toBe("unreadable");

  const writeOnly = fieldsFromSchema({ type: "object", properties: { pass: { type: "string", writeOnly: true } } });
  expect(writeOnly[0]?.secret).toBe(true);
});

test("a stored secret satisfies a required field until it is cleared", () => {
  const fields = fieldsFromSchema(schema, { token: "set", "auth.pass": "set" });
  expect(
    validateFields(fields, { url: "https://example.test", token: "", "auth.user": "ops", "auth.pass": "" }),
  ).toEqual({});
  expect(
    validateFields(fields, { url: "https://example.test", token: null, "auth.user": "ops", "auth.pass": "" }),
  ).toEqual({
    token: "required",
  });
});

test("an unreadable secret has to be entered again", () => {
  const fields = fieldsFromSchema(schema, { token: "unreadable" });
  expect(validateFields(fields, { url: "https://example.test", token: "", "auth.user": "ops" })).toEqual({
    token: "required",
  });
});

test("builds a config that replaces, clears or keeps each secret", () => {
  const fields = fieldsFromSchema(schema, { token: "set", "auth.pass": "set" });
  const config = buildConfig(fields, {
    url: "https://example.test",
    token: "fresh",
    "auth.user": "ops",
    "auth.pass": null,
  });
  expect(config).toEqual({
    url: "https://example.test",
    token: "fresh",
    auth: { user: "ops", pass: null },
  });
});

test("does not let a schema property named __proto__ reach the prototype chain", () => {
  // JSON.parse keeps "__proto__" as an own property; an object literal would set the prototype instead.
  const fields = fieldsFromSchema(
    JSON.parse('{"type":"object","properties":{"__proto__":{"type":"string"}}}') as JsonSchema,
  );
  const config = buildConfig(fields, JSON.parse('{"__proto__":"polluted"}') as Record<string, unknown>);
  expect(Object.getPrototypeOf(config)).toBe(Object.prototype);
  expect(({} as Record<string, unknown>).polluted).toBeUndefined();
});

test("maps x-advanced and duration formats onto fields", () => {
  const fields = fieldsFromSchema({
    type: "object",
    properties: {
      method: { type: "string", default: "GET" },
      graceSec: { type: "integer", format: "duration", default: 300 },
      insecureSkipVerify: { type: "boolean", "x-advanced": true },
    },
  });
  expect(fields.find((field) => field.path === "method")?.advanced).toBeUndefined();
  expect(fields.find((field) => field.path === "graceSec")?.duration).toBe(true);
  expect(fields.find((field) => field.path === "insecureSkipVerify")?.advanced).toBe(true);
});

test("a headers field validates rows and builds back into an object", () => {
  const fields = fieldsFromSchema({
    type: "object",
    properties: {
      headers: { type: "object", format: "headers", title: "Headers" },
    },
  });
  expect(fields[0]?.type).toBe("headers");

  const values = valuesFromConfig(fields, { headers: { Accept: "application/json" } });
  expect(validateFields(fields, values)).toEqual({});
  expect(buildConfig(fields, values)).toEqual({ headers: { Accept: "application/json" } });

  // Duplicate names (case-insensitive) and half-filled rows are rejected.
  expect(validateFields(fields, { headers: { Accept: "a", accept: "b" } })).toEqual({ headers: "headers" });
  expect(validateFields(fields, { headers: { Accept: "" } })).toEqual({ headers: "headers" });

  // Blank keys drop out of the built config instead of being sent.
  expect(buildConfig(fields, { headers: { "": "orphan", Accept: "x" } })).toEqual({
    headers: { Accept: "x" },
  });
  expect(buildConfig(fields, { headers: {} })).toEqual({});
});

test("conditional fields: visibility, required-when, item pattern, and clearing on switch", () => {
  const conditional: JsonSchema = {
    type: "object",
    properties: {
      mentioning: { type: "string", enum: ["nobody", "specify-mobiles", "specify-users"] },
      atMobiles: {
        type: "array",
        items: { type: "string", pattern: "^1[3-9]\\d{9}$" },
        "x-show-when": { mentioning: "specify-mobiles" },
        "x-required-when": { mentioning: "specify-mobiles" },
      },
      atUserIds: {
        type: "array",
        items: { type: "string", pattern: "^[A-Za-z0-9_-]+$" },
        "x-show-when": { mentioning: "specify-users" },
        "x-required-when": { mentioning: "specify-users" },
      },
    },
  };
  const fields = fieldsFromSchema(conditional);
  const byName = (n: string) => fields.find((f) => f.name === n)!;
  // Hidden unless the controlling value matches.
  expect(isFieldVisible(byName("atMobiles"), { mentioning: "specify-mobiles" })).toBe(true);
  expect(isFieldVisible(byName("atMobiles"), { mentioning: "nobody" })).toBe(false);
  expect(isFieldVisible(byName("atMobiles"), {})).toBe(false);
  // Required only in its mode; hidden fields never error.
  expect(validateFields(fields, { mentioning: "specify-mobiles", atMobiles: [] }).atMobiles).toBe("required");
  expect(validateFields(fields, { mentioning: "nobody", atMobiles: [] }).atMobiles).toBeUndefined();
  expect(validateFields(fields, { mentioning: "specify-users", atUserIds: ["u_1"] }).atUserIds).toBeUndefined();
  // Per-entry pattern validation.
  expect(validateFields(fields, { mentioning: "specify-mobiles", atMobiles: ["12345"] }).atMobiles).toBe("pattern");
  expect(
    validateFields(fields, { mentioning: "specify-mobiles", atMobiles: ["13800000000"] }).atMobiles,
  ).toBeUndefined();
  // Switching the controller clears the now-hidden list; seeding does not.
  const switched = clearHiddenFields(
    fields,
    { mentioning: "specify-users", atMobiles: ["13800000000"], atUserIds: ["u1"] },
    "mentioning",
  );
  expect(switched.atMobiles).toEqual([]);
  expect(switched.atUserIds).toEqual(["u1"]);
});
