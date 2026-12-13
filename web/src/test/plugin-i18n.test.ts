import { expect, test } from "bun:test";
import { fieldsFromSchema, type JsonSchema } from "@/lib/schema-form";
import { localeChain, localizeDocument, localizeSchema, pickLocalized } from "@/lib/plugin-i18n";
import type { PluginI18n } from "@/lib/types";

const table: PluginI18n = {
  zh: { name: "钉钉", description: "推送告警", config: { token: { title: "令牌", description: "接口令牌" } } },
  "zh-TW": { name: "釘釘" },
};

test("a locale reads itself, then its language, then stops", () => {
  expect(localeChain("zh-CN")).toEqual(["zh-CN", "zh"]);
  expect(localeChain("zh-Hant-TW")).toEqual(["zh-Hant-TW", "zh-Hant", "zh"]);
  expect(localeChain("zh")).toEqual(["zh"]);
});

test("an exact tag beats its language prefix", () => {
  expect(pickLocalized(table, "zh-TW").name).toBe("釘釘");
  expect(pickLocalized(table, "zh-CN").name).toBe("钉钉");
});

test("a region-mismatched sibling is not a fallback", () => {
  // The chain drops whole subtags from the right, so zh-TW reaches zh but never
  // sideways into zh-CN: Simplified text is a wrong answer for that reader.
  expect(pickLocalized({ "zh-CN": { description: "简体" } }, "zh-TW").description).toBeNull();
  expect(pickLocalized({ zh: { description: "通用" } }, "zh-TW").description).toBe("通用");
  expect(pickLocalized({ "zh-Hant": { description: "繁體" } }, "zh-Hant-TW").description).toBe("繁體");
});

test("each field falls back on its own", () => {
  const partial: PluginI18n = { zh: { name: "钉钉" } };
  const picked = pickLocalized(partial, "zh-CN");
  expect(picked.name).toBe("钉钉");
  expect(picked.description).toBeNull();
});

test("the English locale resolves nothing, because the root fields are English", () => {
  expect(pickLocalized(table, "en-US").name).toBeNull();
  expect(pickLocalized(table, "en").description).toBeNull();
});

test("config labels fall back per property and per field", () => {
  const nested: PluginI18n = {
    zh: { config: { token: { title: "令牌" } } },
    "zh-CN": { config: { token: { description: "中国用" }, secret: { title: "密钥" } } },
  };
  const picked = pickLocalized(nested, "zh-CN");
  expect(picked.config.token).toEqual({ title: "令牌", description: "中国用" });
  expect(picked.config.secret).toEqual({ title: "密钥" });
});

test("enum labels merge per value along the chain over the English root labels", () => {
  const nested: PluginI18n = {
    zh: { config: { mode: { enumLabels: { a: "甲", b: "乙" } } } },
    "zh-CN": { config: { mode: { enumLabels: { a: "甲一" } } } },
  };
  const picked = pickLocalized(nested, "zh-CN");
  expect(picked.config.mode.enumLabels).toEqual({ a: "甲一", b: "乙" });
  const schema: JsonSchema = {
    type: "object",
    properties: { mode: { type: "string", enum: ["a", "b", "c"], enumLabels: { a: "A", b: "B", c: "C" } } },
  };
  const out = localizeSchema(schema, nested, "zh-CN")!;
  expect((out.properties as Record<string, { enumLabels?: Record<string, string> }>).mode.enumLabels).toEqual({
    a: "甲一",
    b: "乙",
    c: "C",
  });
  const fields = fieldsFromSchema(out, {});
  expect(fields[0].enumLabels).toEqual({ a: "甲一", b: "乙", c: "C" });
});

test("adversarial keys stay ordinary entries and overlong or blank labels drop", () => {
  const evil = JSON.parse(
    '{"zh":{"config":{"__proto__":{"title":"污染"},"mode":{"enumLabels":{"toString":"标签","constructor":"构造","long":"' +
      "x".repeat(81) +
      '","blank":"   "}}}}}',
  ) as PluginI18n;
  const picked = pickLocalized(evil, "zh");
  expect(({} as { title?: string }).title).toBeUndefined();
  const labels = picked.config.mode.enumLabels!;
  expect(labels["toString"]).toBe("标签");
  expect(labels["constructor"]).toBe("构造");
  expect(Object.hasOwn(labels, "long")).toBe(false);
  expect(Object.hasOwn(labels, "blank")).toBe(false);
  const fields = fieldsFromSchema(
    {
      type: "object",
      properties: { mode: { type: "string", enum: ["toString", "constructor"], enumLabels: { toString: "T" } } },
    },
    {},
  );
  expect(fields[0].enumLabels?.["toString"]).toBe("T");
});

test("localizeSchema swaps the labels a form shows without touching the schema", () => {
  const schema: JsonSchema = {
    type: "object",
    properties: {
      token: { type: "string", title: "Token", description: "The access token", maxLength: 64 },
      webhook: { type: "string", title: "Webhook" },
    },
  };
  const out = localizeSchema(schema, table, "zh-CN")!;
  const properties = out.properties as Record<string, JsonSchema>;
  expect(properties.token.title).toBe("令牌");
  expect(properties.token.description).toBe("接口令牌");
  expect(properties.token.maxLength).toBe(64);
  expect(properties.webhook.title).toBe("Webhook");
  // Untouched: the input and the property objects it held.
  expect((schema.properties as Record<string, JsonSchema>).token.title).toBe("Token");
  expect(out).not.toBe(schema);
});

test("localizeSchema leaves a schema alone when no locale applies", () => {
  const schema: JsonSchema = { type: "object", properties: { token: { type: "string" } } };
  expect(localizeSchema(schema, table, "de")).toBe(schema);
  expect(localizeSchema(schema, undefined, "zh")).toBe(schema);
  expect(localizeSchema(undefined, table, "zh")).toBeUndefined();
});

test("localized labels reach the rendered fields", () => {
  const schema: JsonSchema = { type: "object", properties: { token: { type: "string", title: "Token" } } };
  const fields = fieldsFromSchema(localizeSchema(schema, table, "zh"));
  expect(fields[0].title).toBe("令牌");
});

test("a document comes back with the reader's labels over its own", () => {
  const shown = localizeDocument({ name: "DingTalk", description: "Push alerts", i18n: table }, "zh-CN");
  expect(shown).toEqual({ name: "钉钉", description: "推送告警", configSchema: undefined });

  const untranslated = localizeDocument({ name: "DingTalk", description: "Push alerts" }, "zh-CN");
  expect(untranslated.name).toBe("DingTalk");
  expect(untranslated.description).toBe("Push alerts");
});

test("a malformed table falls back to English instead of throwing", () => {
  // The table is plugin author input that a strict host never validated.
  const junk = { zh: "钉钉", de: { name: 42 }, fr: { config: "no" } } as unknown as PluginI18n;
  expect(pickLocalized(junk, "zh").name).toBeNull();
  expect(pickLocalized(junk, "de").name).toBeNull();
  expect(pickLocalized(junk, "fr").config).toEqual({});
  expect(pickLocalized(null, "zh").name).toBeNull();
  expect(pickLocalized(undefined, "zh").description).toBeNull();
});
